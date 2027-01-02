package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/tools/types"
)

// planSyncPageSize is the number of teams checked at once. Each one needs a call to Stripe, and
// other jobs wait in the meantime.
const planSyncPageSize = 20

// SyncTeamPlans implements PaymentService. Webhooks keep our copy current, but one can get lost.
// If one team fails, the others are still checked.
func (srv *StripeService) SyncTeamPlans(ctx context.Context, page int64) (bool, error) {
	customers, err := srv.adapter.Customer().ListCustomers(ctx, &stores.StripeCustomerFilter{
		PaginatedInput: stores.PaginatedInput{Page: page, PerPage: planSyncPageSize},
		SortParams:     stores.SortParams{SortBy: models.StripeCustomerTable.ID, SortOrder: "asc"},
		CustomerType:   types.OptionalParam[models.StripeCustomerType]{IsSet: true, Value: models.StripeCustomerTypeTeam},
	})
	if err != nil {
		return false, err
	}
	var errs []error
	for _, customer := range customers {
		if err := srv.syncCustomerPlans(ctx, customer.ID); err != nil {
			errs = append(errs, fmt.Errorf("sync plans of customer %s: %w", customer.ID, err))
		}
	}
	return len(customers) == planSyncPageSize, errors.Join(errs...)
}

// syncCustomerPlans saves every plan that differs from Stripe, including ones we don't have.
func (srv *StripeService) syncCustomerPlans(ctx context.Context, customerID string) error {
	return srv.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// The same lock as for webhooks, so that neither saves an older answer over a newer one.
		customer, err := srv.adapter.Customer().FindCustomerForUpdate(txCtx, &stores.StripeCustomerFilter{
			Ids: []string{customerID},
		})
		if err != nil || customer == nil {
			return err
		}
		subscriptions, err := srv.client.ListSubscriptions(txCtx, customerID)
		if err != nil {
			return err
		}
		log := srv.logger.With(slog.String("customer_id", customerID))

		for _, sub := range subscriptions {
			current, err := subscriptionFromStripe(sub)
			if err != nil {
				return err
			}
			saved, err := srv.adapter.Subscription().FindSubscriptionsWithPriceProductByIds(txCtx, sub.ID)
			if err != nil {
				return err
			}
			before := "missing"
			if len(saved) > 0 && saved[0] != nil {
				if samePlan(saved[0], current) {
					continue
				}
				before = saved[0].Status.String()
			}
			if err := srv.saveSubscription(txCtx, current); err != nil {
				return err
			}
			log.WarnContext(txCtx, "plan differed from Stripe and was corrected",
				slog.String("subscription_id", sub.ID), slog.String("before", before), slog.String("now", current.Status.String()))
		}

		// These two need a person. Ending a plan could be wrong: an empty list can also mean
		// that the API key belongs to another Stripe account.
		unended, err := srv.adapter.Subscription().FindUnendedSubscriptionByCustomerId(txCtx, customerID)
		if err != nil {
			return err
		}
		if unended != nil && !slices.ContainsFunc(subscriptions, func(sub *stripe.Subscription) bool { return sub.ID == unended.ID }) {
			log.ErrorContext(txCtx, "saved plan doesn't exist in Stripe", slog.String("subscription_id", unended.ID))
		}
		running := 0
		for _, sub := range subscriptions {
			if isUnended(sub) {
				running++
			}
		}
		if running > 1 {
			log.ErrorContext(txCtx, "customer pays for more than one plan", slog.Int("plans", running))
		}
		return nil
	})
}

// isUnended reports whether the plan blocks a second one.
func isUnended(sub *stripe.Subscription) bool {
	return slices.Contains(models.StripeSubscriptionUnendedStatuses, models.StripeSubscriptionStatus(sub.Status))
}

// samePlan compares what decides access, price, seats and the dates we show.
func samePlan(a, b *models.StripeSubscription) bool {
	return a.Status == b.Status &&
		a.PriceID == b.PriceID &&
		a.ItemID == b.ItemID &&
		a.Quantity == b.Quantity &&
		a.CancelAtPeriodEnd == b.CancelAtPeriodEnd &&
		a.CurrentPeriodEnd.Equal(b.CurrentPeriodEnd) &&
		sameTime(a.CancelAt, b.CancelAt) &&
		sameTime(a.EndedAt, b.EndedAt) &&
		sameTime(a.TrialEnd, b.TrialEnd)
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
