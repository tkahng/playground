package workers

import (
	"context"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/jobs"
)

type TeamSeatsJobArgs struct {
	TeamID uuid.UUID
}

func (j TeamSeatsJobArgs) Kind() string {
	return "team_seats_job"
}

type TeamSeatsService interface {
	VerifyAndUpdateTeamSubscriptionQuantity(ctx context.Context, teamId uuid.UUID) error
}

// TeamSeatsWorker sends a team's member count to Stripe. It counts when it runs, so late or
// repeated jobs still send the right number.
type TeamSeatsWorker struct {
	service TeamSeatsService
}

func (w *TeamSeatsWorker) Work(ctx context.Context, job *jobs.Job[TeamSeatsJobArgs]) error {
	return w.service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, job.Args.TeamID)
}

func NewTeamSeatsWorker(service TeamSeatsService) *TeamSeatsWorker {
	return &TeamSeatsWorker{
		service: service,
	}
}
