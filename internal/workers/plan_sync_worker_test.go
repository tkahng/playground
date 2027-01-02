package workers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/jobs"
)

// fakePlanSync answers without Stripe or a database, and remembers the page it was asked for.
type fakePlanSync struct {
	more bool
	err  error
	page int64
}

func (f *fakePlanSync) SyncTeamPlans(_ context.Context, page int64) (bool, error) {
	f.page = page
	return f.more, f.err
}

// The check always plans its next run, also after an error. Otherwise it would stop until the
// app restarts. It goes through all pages, and then starts again at the first one.
func TestPlanSyncWorker_PlansTheNextRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		service  *fakePlanSync
		wantPage int64
		wantGap  time.Duration
	}{
		{"last page", &fakePlanSync{}, 0, PlanSyncSweepInterval},
		{"more pages", &fakePlanSync{more: true}, 3, planSyncNextPageGap},
		{"an error on the last page", &fakePlanSync{err: errors.New("stripe down")}, 0, PlanSyncSweepInterval},
		{"an error with more pages", &fakePlanSync{more: true, err: errors.New("stripe down")}, 3, planSyncNextPageGap},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			enqueuer := &mockEnqueuer{}

			err := NewPlanSyncWorker(tt.service, enqueuer).Work(context.Background(), &jobs.Job[PlanSyncJobArgs]{Args: PlanSyncJobArgs{Page: 2}})

			// The error is passed on, so that it is logged.
			assert.ErrorIs(t, err, tt.service.err)
			assert.Equal(t, int64(2), tt.service.page)
			require.Len(t, enqueuer.enqueued, 1)
			assert.Equal(t, &PlanSyncJobArgs{Page: tt.wantPage}, enqueuer.enqueued[0].Args)
			assert.WithinDuration(t, time.Now().Add(tt.wantGap), enqueuer.enqueued[0].RunAfter, 10*time.Second)
		})
	}
}
