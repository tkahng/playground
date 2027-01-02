package services_test

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

func TestStripeService_FulfillPointsCheckout(t *testing.T) {
	t.Parallel()
	// Stands for the ID of the user that each case creates.
	const buyer = "buyer"
	paid := stripe.CheckoutSessionPaymentStatusPaid
	tests := []struct {
		name        string
		status      stripe.CheckoutSessionPaymentStatus
		metadata    map[string]string
		wantBalance int64
		wantErr     bool
	}{
		{"paid points purchase", paid, map[string]string{"purchase_type": "points", "user_id": buyer, "points_amount": "500"}, 500, false},
		{"unpaid", stripe.CheckoutSessionPaymentStatusUnpaid, map[string]string{"purchase_type": "points", "user_id": buyer, "points_amount": "500"}, 0, false},
		{"not a points purchase", paid, nil, 0, false},
		{"missing user", paid, map[string]string{"purchase_type": "points", "points_amount": "500"}, 0, true},
		{"invalid user", paid, map[string]string{"purchase_type": "points", "user_id": "nope", "points_amount": "500"}, 0, true},
		{"missing points", paid, map[string]string{"purchase_type": "points", "user_id": buyer}, 0, true},
		{"negative points", paid, map[string]string{"purchase_type": "points", "user_id": buyer, "points_amount": "-5"}, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				adapter := stores.NewDbAdapterDecorators(db)
				user := stores.CreateUser(adapter, ctx, "points@example.com")
				metadata := maps.Clone(tt.metadata)
				if metadata["user_id"] == buyer {
					metadata["user_id"] = user.ID.String()
				}
				ledger := services.NewDbLedgerService(adapter)
				service := services.NewPaymentService(services.NewMockPaymentClient(), adapter, ledger)

				err := service.FulfillPointsCheckout(ctx, &stripe.CheckoutSession{
					ID:            "cs_test_points",
					Mode:          stripe.CheckoutSessionModePayment,
					PaymentStatus: tt.status,
					Metadata:      metadata,
				})

				if tt.wantErr {
					var appErr *apierrors.AppError
					if assert.ErrorAs(t, err, &appErr) {
						assert.Equal(t, http.StatusBadRequest, appErr.GetStatus())
					}
				} else {
					assert.NoError(t, err)
				}
				balance, err := ledger.GetUserBalance(ctx, user.ID)
				assert.NoError(t, err)
				assert.Equal(t, tt.wantBalance, balance)
			})
		})
	}
}

// A payment can arrive after its user was deleted. It must not create a wallet that belongs to
// nobody, Stripe must not send it again, and the log must name the payment so that a person
// can refund it. Not parallel, because it replaces the default log.
func TestStripeService_FulfillPointsCheckout_DeletedUser(t *testing.T) {
	tests := []struct {
		name string
		// Whether the payment already arrived once, while the user still existed.
		creditedBefore bool
		wantRefundLog  bool
	}{
		{"first delivery asks for a refund", false, true},
		{"repeated delivery of a credited payment doesn't", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				// The service keeps the default log of the moment it is created. Preparing the
				// database can replace that, so this comes after it.
				var logs bytes.Buffer
				previous := slog.Default()
				slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
				t.Cleanup(func() { slog.SetDefault(previous) })

				adapter := stores.NewDbAdapterDecorators(db)
				ledger := services.NewDbLedgerService(adapter)
				service := services.NewPaymentService(services.NewMockPaymentClient(), adapter, ledger)
				user := stores.CreateUser(adapter, ctx, "deleted@example.com")
				session := &stripe.CheckoutSession{
					ID:            "cs_test_deleted_user",
					Mode:          stripe.CheckoutSessionModePayment,
					PaymentStatus: stripe.CheckoutSessionPaymentStatusPaid,
					PaymentIntent: &stripe.PaymentIntent{ID: "pi_test_deleted_user"},
					Metadata:      map[string]string{"purchase_type": "points", "user_id": user.ID.String(), "points_amount": "500"},
				}

				if tt.creditedBefore {
					require.NoError(t, service.FulfillPointsCheckout(ctx, session))
				}
				require.NoError(t, adapter.User().DeleteUser(ctx, user.ID))

				// An error would make Stripe send the event again.
				require.NoError(t, service.FulfillPointsCheckout(ctx, session))

				// Only the earlier delivery may have made a wallet.
				wallet, err := ledger.GetUserWallet(ctx, user.ID)
				require.NoError(t, err)
				assert.Equal(t, tt.creditedBefore, wallet != nil, "wallet exists")

				// The log names the session and the payment, which is what a person refunds.
				const message = "points were paid for by a user who no longer exists"
				if tt.wantRefundLog {
					assert.Contains(t, logs.String(), message)
					assert.Contains(t, logs.String(), "cs_test_deleted_user")
					assert.Contains(t, logs.String(), "pi_test_deleted_user")
				} else {
					assert.NotContains(t, logs.String(), message)
				}
			})
		})
	}
}
