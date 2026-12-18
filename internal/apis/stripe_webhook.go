package apis

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stripe/stripe-go/v82"
	"github.com/stripe/stripe-go/v82/webhook"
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
			if err := payment.FulfillPointsCheckout(ctx, &cs); err != nil {
				return nil, huma.Error400BadRequest("failed to fulfill points purchase", err)
			}
			return nil, nil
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
		if err := payment.FulfillPointsCheckout(ctx, &cs); err != nil {
			return nil, huma.Error400BadRequest("failed to fulfill points purchase", err)
		}
		return nil, nil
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
