package workers

import (
	"context"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/jobs"
)

// CustomerJobArgs says whose Stripe customer to create or update: a user's or a team's. Set one
// of them.
type CustomerJobArgs struct {
	UserID *uuid.UUID
	TeamID *uuid.UUID
}

func (j CustomerJobArgs) Kind() string {
	return "customer_job"
}

type CustomerService interface {
	EnsureUserCustomer(ctx context.Context, userID uuid.UUID) error
	EnsureTeamCustomer(ctx context.Context, teamID uuid.UUID) error
}

// CustomerWorker creates the Stripe customer of a user or team, or gives it their current email
// and name. It reads them when it runs, so repeated and late jobs do no harm.
type CustomerWorker struct {
	service CustomerService
}

func (w *CustomerWorker) Work(ctx context.Context, job *jobs.Job[CustomerJobArgs]) error {
	if job.Args.TeamID != nil {
		return w.service.EnsureTeamCustomer(ctx, *job.Args.TeamID)
	}
	if job.Args.UserID != nil {
		return w.service.EnsureUserCustomer(ctx, *job.Args.UserID)
	}
	return nil
}

func NewCustomerWorker(service CustomerService) *CustomerWorker {
	return &CustomerWorker{
		service: service,
	}
}
