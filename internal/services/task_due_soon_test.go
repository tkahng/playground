package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/workers"
)

// The due-soon message is planned for 24 hours before the due date, and a new due date replaces
// the plan. Nothing is planned if that moment has passed, because the message would be wrong.
func TestEnqueTaskDueJob_RunsOneDayBefore(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		_, _, _, task := setupAssignNotifyFixture(t, ctx, db)
		jobService := services.NewJobService(jobs.NewDbJobManager(db))

		// queue plans the message, and returns when each waiting job runs.
		queue := func(dueDate time.Time) []time.Time {
			require.NoError(t, jobService.EnqueTaskDueJob(ctx, &workers.TaskDueTodayJobArgs{TaskID: task.ID, DueDate: dueDate}))
			runAfter, err := database.QueryManySingleColumn[time.Time](ctx, db, "select run_after from app.jobs where kind = 'task_due_today'")
			require.NoError(t, err)
			return runAfter
		}
		now := time.Now().Truncate(time.Microsecond) // as precise as Postgres

		// Less than a day ahead: no job.
		assert.Empty(t, queue(now.Add(23*time.Hour)))

		// More than a day ahead: one job, a day before.
		planned := queue(now.Add(30 * time.Hour))
		require.Len(t, planned, 1)
		assert.WithinDuration(t, now.Add(6*time.Hour), planned[0], 0)

		// A later due date moves that job.
		planned = queue(now.Add(50 * time.Hour))
		require.Len(t, planned, 1)
		assert.WithinDuration(t, now.Add(26*time.Hour), planned[0], 0)
	})
}

// A completed task needs no reminder. The column decides whether it is completed, also when its
// status says something else. This holds for the due-soon and the overdue notification.
func TestTaskReminders_SkipCompletedTasks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		category  models.TaskStatus // the status of every task in the column
		completed bool
		want      []string
	}{
		{"done and completed", models.TaskStatusDone, true, []string{}},
		{"in progress, in a completed column", models.TaskStatusInProgress, true, []string{}},
		{"done, in a column that isn't completed", models.TaskStatusDone, false, []string{"task_due_today", "task_overdue"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				adapter, _, assignee, task := setupAssignNotifyFixture(t, ctx, db)
				notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter, nil), adapter)

				// Move the task to a column of this kind.
				project, err := adapter.Task().FindTaskProjectByID(ctx, task.ProjectID)
				require.NoError(t, err)
				column, err := adapter.Task().CreateWorkflowStatus(ctx, *project.WorkflowID, &stores.CreateWorkflowStatusDTO{
					Name: "Special", Category: string(tt.category), IsCompleted: &tt.completed,
				})
				require.NoError(t, err)
				task.AssigneeID = &assignee.ID
				task.Status = tt.category
				task.WorkflowStatusID = &column.ID

				// Run the due-soon job while the task is due soon.
				dueSoon := time.Now().Add(20 * time.Hour)
				task.EndAt = &dueSoon
				require.NoError(t, adapter.Task().UpdateTask(ctx, task))
				require.NoError(t, notifier.NotifyTaskDueSoon(ctx, task.ID, dueSoon))

				// Run the overdue job when it is overdue.
				overdue := time.Now().Add(-48 * time.Hour)
				task.EndAt = &overdue
				require.NoError(t, adapter.Task().UpdateTask(ctx, task))
				require.NoError(t, notifier.NotifyTaskOverdue(ctx, task.ID))

				assert.ElementsMatch(t, tt.want, notificationTypesOf(t, ctx, adapter, assignee.ID))
			})
		})
	}
}

// A job can run after the due date was moved or removed, or long after its time if the app was
// down. It may only send what is still true: the task is due on this date, and that is to come.
func TestNotifyTaskDueSoon_OnlyForTheCurrentDueDate(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter, _, assignee, task := setupAssignNotifyFixture(t, ctx, db)
		notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter, nil), adapter)
		setDueDate := func(dueDate *time.Time) {
			task.AssigneeID = &assignee.ID
			task.EndAt = dueDate
			require.NoError(t, adapter.Task().UpdateTask(ctx, task))
		}
		passed := time.Now().Add(-time.Minute)
		oldDate := time.Now().Add(20 * time.Hour)
		newDate := oldDate.Add(time.Hour)

		// The due date was removed.
		setDueDate(nil)
		require.NoError(t, notifier.NotifyTaskDueSoon(ctx, task.ID, oldDate))

		// The job runs too late.
		setDueDate(&passed)
		require.NoError(t, notifier.NotifyTaskDueSoon(ctx, task.ID, passed))

		// The due date was moved.
		setDueDate(&newDate)
		require.NoError(t, notifier.NotifyTaskDueSoon(ctx, task.ID, oldDate))
		assert.Empty(t, notificationsOf(t, ctx, adapter, assignee.ID))

		// The job for the new date sends the message, once. It names no day, because the day
		// depends on the reader's time zone.
		require.NoError(t, notifier.NotifyTaskDueSoon(ctx, task.ID, newDate))
		require.NoError(t, notifier.NotifyTaskDueSoon(ctx, task.ID, newDate))
		saved := notificationsOf(t, ctx, adapter, assignee.ID)
		require.Len(t, saved, 1)
		assert.Contains(t, string(saved[0].Payload), "test-task is due within 24 hours.")
	})
}

// Many tasks can be due at the same time. Nothing queues a due-soon message again after its job
// ran, so the limit of five a minute must not drop any.
func TestNotifyTaskDueSoon_IsNotDroppedByTheRateLimit(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter, _, assignee, task := setupAssignNotifyFixture(t, ctx, db)
		notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter, nil), adapter)
		dueDate := time.Now().Add(20 * time.Hour)
		task.AssigneeID = &assignee.ID
		task.EndAt = &dueDate
		require.NoError(t, adapter.Task().UpdateTask(ctx, task))

		// The assignee just got five of them.
		_, err := db.Exec(ctx, `insert into messaging.notifications (channel, team_member_id, type)
			select 'test', $1, 'task_due_today' from generate_series(1, 5)`, assignee.ID)
		require.NoError(t, err)

		require.NoError(t, notifier.NotifyTaskDueSoon(ctx, task.ID, dueDate))
		assert.EqualValues(t, 6, repository.MustCountAllCtx(t, ctx, repository.Notification, db, nil))
	})
}
