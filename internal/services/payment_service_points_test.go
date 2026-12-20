package services_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

func TestStripeService_FulfillPointsCheckout(t *testing.T) {
	t.Parallel()
	userID := uuid.New()
	paid := stripe.CheckoutSessionPaymentStatusPaid
	tests := []struct {
		name        string
		status      stripe.CheckoutSessionPaymentStatus
		metadata    map[string]string
		wantBalance int64
		wantErr     bool
	}{
		{"paid points purchase", paid, map[string]string{"purchase_type": "points", "user_id": userID.String(), "points_amount": "500"}, 500, false},
		{"unpaid", stripe.CheckoutSessionPaymentStatusUnpaid, map[string]string{"purchase_type": "points", "user_id": userID.String(), "points_amount": "500"}, 0, false},
		{"not a points purchase", paid, nil, 0, false},
		{"missing user", paid, map[string]string{"purchase_type": "points", "points_amount": "500"}, 0, true},
		{"invalid user", paid, map[string]string{"purchase_type": "points", "user_id": "nope", "points_amount": "500"}, 0, true},
		{"missing points", paid, map[string]string{"purchase_type": "points", "user_id": userID.String()}, 0, true},
		{"negative points", paid, map[string]string{"purchase_type": "points", "user_id": userID.String(), "points_amount": "-5"}, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				adapter := stores.NewDbAdapterDecorators(db)
				ledger := services.NewDbLedgerService(adapter)
				service := services.NewPaymentService(services.NewMockPaymentClient(), adapter, ledger)

				err := service.FulfillPointsCheckout(ctx, &stripe.CheckoutSession{
					ID:            "cs_test_points",
					Mode:          stripe.CheckoutSessionModePayment,
					PaymentStatus: tt.status,
					Metadata:      tt.metadata,
				})

				if tt.wantErr {
					var appErr *apierrors.AppError
					if assert.ErrorAs(t, err, &appErr) {
						assert.Equal(t, http.StatusBadRequest, appErr.GetStatus())
					}
				} else {
					assert.NoError(t, err)
				}
				balance, err := ledger.GetUserBalance(ctx, userID)
				assert.NoError(t, err)
				assert.Equal(t, tt.wantBalance, balance)
			})
		})
	}
}
