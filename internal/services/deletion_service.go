package services

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/workers"
)

// ErrPlanNotEnded is returned instead of deleting a team or user that Stripe could still bill.
var ErrPlanNotEnded = apierrors.Conflict("The plan hasn't ended yet. Cancel it and wait until it ends. If its first payment failed, it ends by itself within about a day.")

// errBillingNotChecked is returned when Stripe can't confirm that nothing is left to bill.
var errBillingNotChecked = apierrors.ServiceUnavailable("We couldn't check for open payments, so nothing was deleted. Try again in a few minutes.")

// stripeCheckTimeout limits the calls to Stripe for one deletion or one new customer, because
// they hold locks and a database connection.
const stripeCheckTimeout = 15 * time.Second

// DeletionService deletes teams and users together with their billing data. Stripe keeps its
// customer as the billing history, and the customer's metadata says whose it was.
type DeletionService interface {
	// DeleteTeam fails with ErrPlanNotEnded if the team has a plan that hasn't ended.
	DeleteTeam(ctx context.Context, teamID uuid.UUID) error
	// DeleteUser takes the user out of their teams, updates what those teams pay for, and
	// deletes the user. It fails if the user is the billing owner of a team, or with
	// ErrPlanNotEnded if they have a plan that hasn't ended.
	DeleteUser(ctx context.Context, userID uuid.UUID) error
	// MarkCustomerDeleted sets deleted_at on the customer in Stripe.
	MarkCustomerDeleted(ctx context.Context, customerID string, deletedAt time.Time) error
}

type StripeDeletionService struct {
	adapter     stores.StorageAdapterInterface
	client      PaymentClient
	teamService TeamService
	jobService  JobService
}

var _ DeletionService = (*StripeDeletionService)(nil)

func NewDeletionService(adapter stores.StorageAdapterInterface, client PaymentClient, teamService TeamService, jobService JobService) DeletionService {
	return &StripeDeletionService{
		adapter:     adapter,
		client:      client,
		teamService: teamService,
		jobService:  jobService,
	}
}

// DeleteTeam implements DeletionService.
func (s *StripeDeletionService) DeleteTeam(ctx context.Context, teamID uuid.UUID) error {
	return s.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// Without the lock, a team that has no customer yet could get one after the check.
		team, err := s.adapter.TeamGroup().FindTeamByIDForUpdate(txCtx, teamID)
		if err != nil {
			return err
		}
		if team == nil {
			return apierrors.NotFound("team not found")
		}
		if err := s.closeBilling(txCtx, &stores.StripeCustomerFilter{TeamIds: []uuid.UUID{teamID}}); err != nil {
			return err
		}
		return s.adapter.TeamGroup().DeleteTeam(txCtx, teamID)
	})
}

// DeleteUser implements DeletionService.
func (s *StripeDeletionService) DeleteUser(ctx context.Context, userID uuid.UUID) error {
	return s.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// Without the lock, the user could join a team or become a billing owner after the check.
		if err := s.adapter.User().LockUserAndTeamMembers(txCtx, userID); err != nil {
			return err
		}
		if err := s.teamService.EnsureUserIsNotBillingOwner(txCtx, userID); err != nil {
			return err
		}
		if err := s.closeBilling(txCtx, &stores.StripeCustomerFilter{UserIds: []uuid.UUID{userID}}); err != nil {
			return err
		}
		teamIDs, err := s.adapter.TeamMember().DeactivateTeamMembersByUserID(txCtx, userID)
		if err != nil {
			return err
		}
		if err := s.adapter.User().DeleteUser(txCtx, userID); err != nil {
			return err
		}
		for _, teamID := range teamIDs {
			if err := s.jobService.EnqueueTeamSeatsJob(txCtx, &workers.TeamSeatsJobArgs{TeamID: teamID}); err != nil {
				return err
			}
		}
		return nil
	})
}

// closeBilling makes sure that Stripe can't bill the customer any more, and deletes their
// subscriptions here. The customer row goes with its team or user. Call it in the
// transaction that deletes them.
func (s *StripeDeletionService) closeBilling(txCtx context.Context, filter *stores.StripeCustomerFilter) error {
	// Starting a checkout takes the same lock, so no new one can appear after the check.
	customer, err := s.adapter.Customer().FindCustomerForUpdate(txCtx, filter)
	if err != nil {
		return err
	}
	if customer == nil {
		return nil
	}

	stripeCtx, cancel := context.WithTimeout(txCtx, stripeCheckTimeout)
	defer cancel()
	// Close the checkouts first. One that was paid just before shows up as a subscription.
	if err := s.client.ExpireOpenCheckoutSessions(stripeCtx, customer.ID); err != nil {
		return errBillingNotChecked.WithCause(err)
	}
	subscriptions, err := s.client.ListSubscriptions(stripeCtx, customer.ID)
	if err != nil {
		return errBillingNotChecked.WithCause(err)
	}
	for _, sub := range subscriptions {
		if !subscriptionHasEnded(sub) {
			return ErrPlanNotEnded
		}
	}

	if err := s.adapter.Subscription().DeleteSubscriptionsByCustomerId(txCtx, customer.ID); err != nil {
		return err
	}
	return s.jobService.EnqueueCustomerDeletedJob(txCtx, &workers.CustomerDeletedJobArgs{
		CustomerID: customer.ID,
		DeletedAt:  time.Now(),
	})
}

// subscriptionHasEnded reports whether Stripe will never bill the subscription again.
func subscriptionHasEnded(sub *stripe.Subscription) bool {
	return sub.Status == stripe.SubscriptionStatusCanceled || sub.Status == stripe.SubscriptionStatusIncompleteExpired
}

// MarkCustomerDeleted implements DeletionService.
func (s *StripeDeletionService) MarkCustomerDeleted(ctx context.Context, customerID string, deletedAt time.Time) error {
	params := &stripe.CustomerParams{}
	params.Context = ctx
	params.AddMetadata(models.StripeMetadataDeletedAt, deletedAt.UTC().Format(time.RFC3339))
	_, err := s.client.UpdateCustomer(customerID, params)
	if isMissingInStripe(err) {
		slog.WarnContext(ctx, "customer to mark as deleted is not in Stripe", slog.String("customer_id", customerID))
		return nil
	}
	return err
}
