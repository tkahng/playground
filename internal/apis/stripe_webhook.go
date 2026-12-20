package apis

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/tools/utils"
	"github.com/tkahng/playground/internal/workers"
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

// webhookError logs a failed event. It passes on a bad request from a service, and
// returns anything else as a 500 without the cause, because huma would include the
// text of a plain error in the response.
func webhookError(ctx context.Context, event *stripe.Event, message string, err error) error {
	slog.ErrorContext(ctx, "stripe webhook: "+message, slog.String("event_id", event.ID), slog.String("type", string(event.Type)), slog.Any("error", err))
	var appErr *apierrors.AppError
	if errors.As(err, &appErr) && appErr.GetStatus() == http.StatusBadRequest {
		return appErr
	}
	return huma.Error500InternalServerError(message)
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
		return nil, huma.Error500InternalServerError("Missing config")
	}
	event, err := webhook.ConstructEvent(payload, input.Signature, cfg.Webhook)
	if err != nil {
		slog.ErrorContext(ctx, "⚠️  Webhook error while parsing basic request", slog.Any("error", err), slog.Int("payload_bytes", len(payload)))
		return nil, huma.Error400BadRequest(err.Error())
	}
	payment := api.App().Payment()
	switch event.Type {
	// Stripe doesn't deliver events in order, so a product or price payload may be
	// stale. Only its ID is used; the service saves the current state from Stripe.
	case stripe.EventTypeProductCreated, stripe.EventTypeProductUpdated, stripe.EventTypeProductDeleted:
		product, err := utils.UnmarshalJSON[stripe.Product](event.Data.Raw)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to unmarshal product", err)
		}
		if err := payment.UpsertProductById(ctx, product.ID); err != nil {
			return nil, webhookError(ctx, &event, "failed to upsert product", err)
		}
		return nil, nil
	case stripe.EventTypePriceCreated, stripe.EventTypePriceUpdated, stripe.EventTypePriceDeleted:
		price, err := utils.UnmarshalJSON[stripe.Price](event.Data.Raw)
		if err != nil {
			return nil, huma.Error400BadRequest("failed to unmarshal price", err)
		}
		if err := payment.UpsertPriceById(ctx, price.ID); err != nil {
			return nil, webhookError(ctx, &event, "failed to upsert price", err)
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
				return nil, webhookError(ctx, &event, "failed to fulfill points purchase", err)
			}
			return nil, nil
		case stripe.CheckoutSessionModeSubscription:
			if cs.Subscription == nil {
				return nil, huma.Error400BadRequest("subscription checkout session missing subscription")
			}
			err = payment.UpsertSubscriptionByIds(ctx, cs.Customer.ID, cs.Subscription.ID)
			if err != nil {
				return nil, webhookError(ctx, &event, "failed to upsert checkout session complete", err)
			}
			// Members can change while the checkout is open.
			team, err := api.App().Adapter().TeamGroup().FindTeamByStripeCustomerId(ctx, cs.Customer.ID)
			if err != nil {
				return nil, webhookError(ctx, &event, "failed to find team of checkout session", err)
			}
			if team == nil {
				return nil, nil
			}
			if err := api.App().JobService().EnqueueTeamSeatsJob(ctx, &workers.TeamSeatsJobArgs{TeamID: team.ID}); err != nil {
				return nil, webhookError(ctx, &event, "failed to queue seat update", err)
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
			return nil, webhookError(ctx, &event, "failed to fulfill points purchase", err)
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
			return nil, webhookError(ctx, &event, "failed to upsert subscription", err)
		}
		return nil, nil
	default:
		slog.InfoContext(ctx, "stripe webhook: ignoring unhandled event type", slog.String("type", string(event.Type)))
		return nil, nil
	}
}
