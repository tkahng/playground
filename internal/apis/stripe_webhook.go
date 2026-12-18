package apis

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/stripe/stripe-go/v82"
	"github.com/stripe/stripe-go/v82/webhook"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/tools/utils"
)

func (a *Api) bindStripeWebhook(api huma.API) {
	huma.Register(
		api,
		huma.Operation{
			OperationID: "stripe-webhook",
			Method:      http.MethodPost,
			Path:        "/stripe/webhook",
			Summary:     "webhook",
			Description: "Webhook for stripe",
			Tags:        []string{"Stripe", "Webhook"},
			Errors:      []int{http.StatusInternalServerError, http.StatusBadRequest},
		},
		a.StripeWebhook,
	)
}

type StripeWebhookInput struct {
	Signature string `header:"Stripe-Signature"`
	RawBody   []byte
}

func (api *Api) StripeWebhook(ctx context.Context, input *StripeWebhookInput) (*struct{}, error) {
	if input == nil {
		return nil, huma.Error400BadRequest("Missing input")
	}
	if input.Signature == "" {
		return nil, huma.Error400BadRequest("Missing signature header")
	}
	payload := input.RawBody

	cfg := api.App().Config()
	if cfg == nil {
		return nil, huma.Error400BadRequest("Missing config")
	}
	event, err := webhook.ConstructEvent(payload, input.Signature, cfg.Webhook)
	if err != nil {
		slog.ErrorContext(ctx, "⚠️  Webhook error while parsing basic request", slog.Any("error", err), slog.Int("payload_bytes", len(payload)))
		return nil, huma.Error400BadRequest(err.Error())
	}
	payment := api.App().Payment()
	switch event.Type {
	case stripe.EventTypeProductCreated, stripe.EventTypeProductUpdated:
		product, err := utils.UnmarshalJSON[stripe.Product](event.Data.Raw)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to unmarshal product", err)
		}
		err = payment.UpsertProductFromStripe(ctx, &product)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to upsert product", err)
		}
		return nil, nil
	case stripe.EventTypePriceCreated, stripe.EventTypePriceUpdated:
		price, err := utils.UnmarshalJSON[stripe.Price](event.Data.Raw)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to unmarshal price", err)
		}
		err = payment.UpsertPriceFromStripe(ctx, &price)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to upsert price", err)
		}
		return nil, nil
	// Deleted products/prices: keep the row (subscriptions may reference it)
	// but mark it inactive so it disappears from storefront queries.
	case stripe.EventTypeProductDeleted:
		product, err := utils.UnmarshalJSON[stripe.Product](event.Data.Raw)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to unmarshal product", err)
		}
		if err := payment.DeactivateProductFromStripe(ctx, &product); err != nil {
			return nil, huma.Error400BadRequest("failed to deactivate product", err)
		}
		return nil, nil
	case stripe.EventTypePriceDeleted:
		price, err := utils.UnmarshalJSON[stripe.Price](event.Data.Raw)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to unmarshal price", err)
		}
		if err := payment.DeactivatePriceFromStripe(ctx, &price); err != nil {
			return nil, huma.Error400BadRequest("failed to deactivate price", err)
		}
		return nil, nil
	case stripe.EventTypeCheckoutSessionCompleted:
		cs, err := utils.UnmarshalJSON[stripe.CheckoutSession](event.Data.Raw)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to unmarshal session", err)
		}
		switch cs.Mode {
		case stripe.CheckoutSessionModePayment:
			return nil, api.fulfillPointsCheckout(ctx, &cs)
		case stripe.CheckoutSessionModeSubscription:
			if cs.Subscription == nil {
				return nil, huma.Error400BadRequest("subscription checkout session missing subscription")
			}
			err = payment.UpsertSubscriptionByIds(ctx, cs.Customer.ID, cs.Subscription.ID)
			if err != nil {
				return nil, huma.Error400BadRequest("failed to upsert checkout session complete", err)
			}
			return nil, nil
		default:
			slog.WarnContext(ctx, "unhandled checkout session mode", slog.String("session_id", cs.ID), slog.String("mode", string(cs.Mode)))
			return nil, nil
		}
	// Delayed payment methods settle after the session completes.
	case stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded:
		cs, err := utils.UnmarshalJSON[stripe.CheckoutSession](event.Data.Raw)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to unmarshal session", err)
		}
		if cs.Mode != stripe.CheckoutSessionModePayment {
			slog.InfoContext(ctx, "stripe webhook: ignoring async payment for non-payment session", slog.String("session_id", cs.ID), slog.String("mode", string(cs.Mode)))
			return nil, nil
		}
		return nil, api.fulfillPointsCheckout(ctx, &cs)
	case stripe.EventTypeCheckoutSessionAsyncPaymentFailed:
		cs, err := utils.UnmarshalJSON[stripe.CheckoutSession](event.Data.Raw)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to unmarshal session", err)
		}
		slog.WarnContext(ctx, "checkout session async payment failed", slog.String("session_id", cs.ID), slog.String("mode", string(cs.Mode)))
		return nil, nil
	case stripe.EventTypeCustomerSubscriptionCreated, stripe.EventTypeCustomerSubscriptionUpdated, stripe.EventTypeCustomerSubscriptionDeleted:
		subscription, err := utils.UnmarshalJSON[stripe.Subscription](event.Data.Raw)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to unmarshal subscription", err)
		}
		err = payment.UpsertSubscriptionByIds(ctx, subscription.Customer.ID, subscription.ID)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to upsert subscription", err)
		}
		return nil, nil
	default:
		slog.InfoContext(ctx, "stripe webhook: ignoring unhandled event type", slog.String("type", string(event.Type)))
		return nil, nil
	}
}

// fulfillPointsCheckout grants the points bought in a payment-mode checkout session.
// Sessions that are not points purchases, or not paid yet, are accepted without granting.
func (api *Api) fulfillPointsCheckout(ctx context.Context, cs *stripe.CheckoutSession) error {
	purchaseType, ok := cs.Metadata["purchase_type"]
	if !ok || purchaseType != "points" {
		slog.WarnContext(ctx, "unhandled payment-mode checkout session", slog.String("session_id", cs.ID), slog.String("purchase_type", purchaseType))
		return nil
	}
	switch cs.PaymentStatus {
	// No payment is required when the total is zero, e.g. a 100% discount. No later
	// event follows, so the points must be granted now.
	case stripe.CheckoutSessionPaymentStatusPaid, stripe.CheckoutSessionPaymentStatusNoPaymentRequired:
	default:
		slog.InfoContext(ctx, "points checkout session not paid, skipping", slog.String("session_id", cs.ID), slog.String("payment_status", string(cs.PaymentStatus)))
		return nil
	}
	userIDStr, ok := cs.Metadata["user_id"]
	if !ok {
		return huma.Error400BadRequest("points purchase session missing user_id metadata")
	}
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		return huma.Error400BadRequest(fmt.Sprintf("invalid user_id in session metadata: %s", userIDStr))
	}
	pointsStr, ok := cs.Metadata["points_amount"]
	if !ok {
		return huma.Error400BadRequest("points purchase session missing points_amount metadata")
	}
	pointsAmount, err := strconv.ParseInt(pointsStr, 10, 64)
	if err != nil || pointsAmount <= 0 {
		return huma.Error400BadRequest(fmt.Sprintf("invalid points_amount in session metadata: %s", pointsStr))
	}
	// A concurrent delivery can win the race to create the transfer or the user's
	// wallet. The unique violation rolls this transaction back, so run it again: the
	// existing-transfer check then decides whether the session was already fulfilled.
	const maxAttempts = 3
	var txErr error
	for range maxAttempts {
		txErr = api.App().Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
			return services.FulfillPointsPurchase(txCtx, api.App().Adapter(), api.App().Ledger(), services.PointsPurchaseFulfillInput{
				UserID:          userID,
				PointsAmount:    pointsAmount,
				StripeSessionID: cs.ID,
			})
		})
		if txErr == nil || !database.IsUniqConstraintErr(txErr) {
			break
		}
	}
	if txErr != nil {
		return huma.Error400BadRequest("failed to fulfill points purchase", txErr)
	}
	return nil
}
