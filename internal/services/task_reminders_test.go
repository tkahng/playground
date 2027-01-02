package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// notificationTypesOf returns the type of each notification saved for a member.
func notificationTypesOf(t *testing.T, ctx context.Context, adapter stores.StorageAdapterInterface, memberID uuid.UUID) []string {
	t.Helper()
	saved := notificationsOf(t, ctx, adapter, memberID)
	types := make([]string, 0, len(saved))
	for _, n := range saved {
		types = append(types, n.Type)
	}
	return types
}

// People are told only once for each due date, also if they delete the notification. When everyone
// was told that a task is overdue, the hourly check queues nothing for it any more, so that the
// queue doesn't fill up with jobs that do nothing.
func TestTaskNotificationScheduler_RemindsOncePerDueDate(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter, _, assignee, task := setupAssignNotifyFixture(t, ctx, db)

		// The check queues jobs, and the workers send the notifications.
		manager := jobs.NewDbJobManager(db)
		notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter, nil), adapter)
		jobs.RegisterWorker(manager, services.NewTaskDueTodayWorker(notifier))
		jobs.RegisterWorker(manager, services.NewTaskOverdueWorker(notifier))
		scheduler := services.NewTaskNotificationScheduler(adapter.Task(), services.NewJobService(manager))

		// checkAndRunJobs is one hourly check, followed by the jobs it queued. It returns how many.
		checkAndRunJobs := func() int64 {
			scheduler.RunOnce(ctx)
			waiting, err := database.Exec(ctx, db, "update app.jobs set run_after = clock_timestamp() where status = 'pending'")
			require.NoError(t, err)
			for range waiting {
				require.NoError(t, manager.PollOnce(ctx))
			}
			return waiting
		}
		setDueDate := func(dueDate time.Time) {
			task.AssigneeID = &assignee.ID
			task.EndAt = &dueDate
			require.NoError(t, adapter.Task().UpdateTask(ctx, task))
		}
		today := time.Now().UTC().Truncate(24 * time.Hour)

		// A task that is due soon is announced by the first job and not by the second.
		setDueDate(time.Now().Add(30 * time.Hour))
		assert.EqualValues(t, 1, checkAndRunJobs())
		assert.EqualValues(t, 1, checkAndRunJobs())
		assert.Equal(t, []string{"task_due_today"}, notificationTypesOf(t, ctx, adapter, assignee.ID))

		// With an earlier due date the task is overdue, which is announced once as well.
		setDueDate(today.Add(-30 * time.Hour))
		assert.EqualValues(t, 1, checkAndRunJobs())
		assert.Zero(t, checkAndRunJobs())
		assert.ElementsMatch(t, []string{"task_due_today", "task_overdue"}, notificationTypesOf(t, ctx, adapter, assignee.ID))

		// Deleting the notifications doesn't bring them back.
		_, err := adapter.Notification().DeleteNotifications(ctx, &stores.NotificationFilter{TeamMemberIds: []uuid.UUID{assignee.ID}})
		require.NoError(t, err)
		assert.Zero(t, checkAndRunJobs())
		assert.Empty(t, notificationTypesOf(t, ctx, adapter, assignee.ID))

		// Another due date that has passed is announced again.
		setDueDate(today.Add(-60 * time.Hour))
		assert.EqualValues(t, 1, checkAndRunJobs())
		assert.Zero(t, checkAndRunJobs())
		assert.Equal(t, []string{"task_overdue"}, notificationTypesOf(t, ctx, adapter, assignee.ID))
	})
}

// Each person is told once, so someone who gets an overdue task later still hears about it, and
// the people who already know don't hear it again. The same holds for a job that runs twice.
func TestNotifyTaskOverdue_TellsOnlyNewPeople(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter, reporter, assignee, task := setupAssignNotifyFixture(t, ctx, db)
		notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter, nil), adapter)

		// Only the reporter is involved when the task becomes overdue.
		dueDate := time.Now().Add(-48 * time.Hour)
		task.EndAt = &dueDate
		task.ReporterID = &reporter.ID
		require.NoError(t, adapter.Task().UpdateTask(ctx, task))
		require.NoError(t, notifier.NotifyTaskOverdue(ctx, task.ID))

		// Then it is assigned to someone, and the job runs twice more.
		task.AssigneeID = &assignee.ID
		require.NoError(t, adapter.Task().UpdateTask(ctx, task))
		require.NoError(t, notifier.NotifyTaskOverdue(ctx, task.ID))
		require.NoError(t, notifier.NotifyTaskOverdue(ctx, task.ID))

		assert.Len(t, notificationsOf(t, ctx, adapter, reporter.ID), 1)
		assert.Len(t, notificationsOf(t, ctx, adapter, assignee.ID), 1)
	})
}

// A reminder that wasn't sent must not count as sent. Otherwise the person would never hear
// that the task is overdue.
func TestNotifyTaskOverdue_TriesAgainWhenNothingWasSent(t *testing.T) {
	t.Parallel()
	// Not WithTx: it has one connection, so a record saved outside the notification's
	// transaction would be rolled back with it and go unnoticed.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		adapter, _, assignee, task := setupAssignNotifyFixture(t, ctx, db)
		notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter, nil), adapter)
		dueDate := time.Now().Add(-48 * time.Hour)
		task.EndAt = &dueDate
		task.AssigneeID = &assignee.ID
		require.NoError(t, adapter.Task().UpdateTask(ctx, task))

		// The assignee just got the most notifications of this type that a minute allows, so
		// this one is skipped.
		_, err := db.Exec(ctx, `insert into messaging.notifications (channel, team_member_id, type)
			select 'test', $1, 'task_overdue' from generate_series(1, 5)`, assignee.ID)
		require.NoError(t, err)
		require.NoError(t, notifier.NotifyTaskOverdue(ctx, task.ID))
		require.Len(t, notificationsOf(t, ctx, adapter, assignee.ID), 5)
		_, err = db.Exec(ctx, "delete from messaging.notifications")
		require.NoError(t, err)

		// The next time the notification can't be saved, so the job fails.
		testdb.FailInserts(t, db, "messaging.notifications")
		require.Error(t, notifier.NotifyTaskOverdue(ctx, task.ID))
		_, err = db.Exec(ctx, "drop trigger fail_insert on messaging.notifications")
		require.NoError(t, err)

		// Neither counts, so the assignee is told now.
		require.NoError(t, notifier.NotifyTaskOverdue(ctx, task.ID))
		assert.Len(t, notificationsOf(t, ctx, adapter, assignee.ID), 1)
	})
}
