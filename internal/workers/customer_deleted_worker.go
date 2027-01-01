package workers

import (
	"context"
	"time"

	"github.com/tkahng/playground/internal/jobs"
)

// CustomerDeletedJobArgs carries everything the job needs, because our customer row is gone
// when it runs.
type CustomerDeletedJobArgs struct {
	CustomerID string
	DeletedAt  time.Time
}

func (j CustomerDeletedJobArgs) Kind() string {
	return "customer_deleted_job"
}

type CustomerDeletedService interface {
	MarkCustomerDeleted(ctx context.Context, customerID string, deletedAt time.Time) error
}

// CustomerDeletedWorker marks the Stripe customer of a deleted team or user. Repeated jobs
// write the same value.
type CustomerDeletedWorker struct {
	service CustomerDeletedService
}

func (w *CustomerDeletedWorker) Work(ctx context.Context, job *jobs.Job[CustomerDeletedJobArgs]) error {
	return w.service.MarkCustomerDeleted(ctx, job.Args.CustomerID, job.Args.DeletedAt)
}

func NewCustomerDeletedWorker(service CustomerDeletedService) *CustomerDeletedWorker {
	return &CustomerDeletedWorker{
		service: service,
	}
}
