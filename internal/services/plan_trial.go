package services

import (
	"context"

	"github.com/tkahng/playground/internal/models"
)

// claimTrial reports whether the team can have a free trial, and if so keeps it for this team.
// Everyone gets one trial for all teams they create. The team has had no plan yet. Call it in the
// transaction that creates the checkout.
func (srv *StripeService) claimTrial(ctx context.Context, customer *models.StripeCustomer) (bool, error) {
	creatorID, err := srv.adapter.TeamMember().FindTeamCreatorID(ctx, *customer.TeamID)
	if err != nil || creatorID == nil {
		return false, err
	}
	// Checkouts for two teams of one person wait for each other, or both could get the trial.
	if err := srv.adapter.Customer().LockCustomerOwner(ctx, *creatorID); err != nil {
		return false, err
	}
	holder, err := srv.adapter.Subscription().FindPlanTrialCustomerID(ctx, *creatorID)
	if err != nil {
		return false, err
	}
	if holder == customer.ID {
		return true, nil
	}
	if holder != "" {
		// Another team has the trial. Only a plan uses it up, so without one it can move here. Ask
		// Stripe, which also knows teams that were deleted here. Close the other checkout first,
		// so that it can't be paid afterwards.
		stripeCtx, cancel := context.WithTimeout(ctx, stripeCheckTimeout)
		defer cancel()
		if err := srv.client.ExpireOpenCheckoutSessions(stripeCtx, holder); err != nil {
			return false, errPlanNotChecked.WithCause(err)
		}
		subscriptions, err := srv.client.ListSubscriptions(stripeCtx, holder)
		if err != nil {
			return false, errPlanNotChecked.WithCause(err)
		}
		if len(subscriptions) > 0 {
			return false, nil
		}
	}
	return true, srv.adapter.Subscription().SavePlanTrial(ctx, *creatorID, customer.ID)
}
