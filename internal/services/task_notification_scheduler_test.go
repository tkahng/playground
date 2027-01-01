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
)

// The hourly check queues the due-soon message before its moment has come. A task that is due
// sooner is left alone, because it may have got its due date too late for a message.
func TestTaskNotificationScheduler_QueuesTasksBeforeTheirMoment(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter, creator, _, fixtureTask := setupAssignNotifyFixture(t, ctx, db)
		createTask := func(name string, status models.TaskStatus, dueIn time.Duration) *models.Task {
			dueDate := time.Now().Add(dueIn)
			task, err := adapter.Task().CreateTask(ctx, &models.Task{
				Name: name, Status: status, TeamID: fixtureTask.TeamID, ProjectID: fixtureTask.ProjectID,
				CreatedByMemberID: &creator.ID, EndAt: &dueDate,
			})
			require.NoError(t, err)
			return task
		}

		// Only the first one gets a message: its moment comes in six hours.
		upcoming := createTask("due in 30 hours", models.TaskStatusTodo, 30*time.Hour)
		createTask("due in 20 hours", models.TaskStatusTodo, 20*time.Hour)
		createTask("due in 60 hours", models.TaskStatusTodo, 60*time.Hour)
		createTask("done", models.TaskStatusDone, 30*time.Hour)

		// An earlier version of the app queued its job for just after the due date.
		_, err := db.Exec(ctx, `insert into app.jobs (kind, unique_key, payload, run_after)
			values ('task_due_today', 'task_due_today:' || $1::text, '{}', $2)`, upcoming.ID, upcoming.EndAt.Add(10*time.Second))
		require.NoError(t, err)

		// Two checks in a row must not leave two jobs.
		scheduler := services.NewTaskNotificationScheduler(adapter.Task(), services.NewJobService(jobs.NewDbJobManager(db)))
		scheduler.RunOnce(ctx)
		scheduler.RunOnce(ctx)

		// The job from the earlier version was replaced, and runs 24 hours before the due date.
		queued, err := repository.Job.Get(ctx, db, &map[string]any{"kind": map[string]any{"_eq": "task_due_today"}}, nil, nil, nil)
		require.NoError(t, err)
		require.Len(t, queued, 1)
		assert.Equal(t, "task_due_today:"+upcoming.ID.String(), *queued[0].UniqueKey)
		assert.True(t, queued[0].RunAfter.Equal(upcoming.EndAt.Add(-24*time.Hour)), "runs at %s", queued[0].RunAfter)
	})
}

func TestTaskNotificationScheduler_EnqueuesOverdueJobs(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)

		user, err := adapter.User().CreateUser(ctx, &models.User{Email: "sched-overdue@example.com"})
		require.NoError(t, err)
		member, err := adapter.TeamMember().CreateTeamMemberFromUserAndSlug(ctx, user, "sched-overdue-team", models.TeamMemberRoleOwner)
		require.NoError(t, err)
		project, err := adapter.Task().CreateTaskProject(ctx, &stores.CreateTaskProjectDTO{
			Name:     "proj",
			Status:   models.TaskProjectStatusTodo,
			TeamID:   member.TeamID,
			MemberID: member.ID,
		})
		require.NoError(t, err)

		yesterday := time.Now().UTC().Truncate(24 * time.Hour).Add(-2 * time.Hour)
		future := time.Now().UTC().Add(48 * time.Hour)

		_, err = adapter.Task().CreateTask(ctx, &models.Task{
			Name:      "overdue task",
			Status:    models.TaskStatusInProgress,
			TeamID:    member.TeamID,
			ProjectID: project.ID,
			EndAt:     &yesterday,

			CreatedByMemberID: &member.ID, // someone to tell
		})
		require.NoError(t, err)

		_, err = adapter.Task().CreateTask(ctx, &models.Task{
			Name:      "done overdue, should be skipped",
			Status:    models.TaskStatusDone,
			TeamID:    member.TeamID,
			ProjectID: project.ID,
			EndAt:     &yesterday,

			CreatedByMemberID: &member.ID, // someone to tell
		})
		require.NoError(t, err)

		_, err = adapter.Task().CreateTask(ctx, &models.Task{
			Name:      "future task, should be skipped",
			Status:    models.TaskStatusTodo,
			TeamID:    member.TeamID,
			ProjectID: project.ID,
			EndAt:     &future,
		})
		require.NoError(t, err)

		jobSvc := services.NewJobService(jobs.NewDbJobManager(db))
		scheduler := services.NewTaskNotificationScheduler(adapter.Task(), jobSvc)
		scheduler.RunOnce(ctx)

		count := repository.MustCountAllCtx(t, ctx, repository.Job, db, &map[string]any{
			"kind": map[string]any{"_eq": "task_overdue"},
		})
		assert.Equal(t, int64(1), count, "only the non-done overdue task should enqueue a job")
	})
}

func TestTaskNotificationScheduler_DeduplicatesJobs(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)

		user, err := adapter.User().CreateUser(ctx, &models.User{Email: "sched-dedup@example.com"})
		require.NoError(t, err)
		member, err := adapter.TeamMember().CreateTeamMemberFromUserAndSlug(ctx, user, "sched-dedup-team", models.TeamMemberRoleOwner)
		require.NoError(t, err)
		project, err := adapter.Task().CreateTaskProject(ctx, &stores.CreateTaskProjectDTO{
			Name:     "proj",
			Status:   models.TaskProjectStatusTodo,
			TeamID:   member.TeamID,
			MemberID: member.ID,
		})
		require.NoError(t, err)

		yesterday := time.Now().UTC().Truncate(24 * time.Hour).Add(-2 * time.Hour)

		_, err = adapter.Task().CreateTask(ctx, &models.Task{
			Name:      "overdue task",
			Status:    models.TaskStatusTodo,
			TeamID:    member.TeamID,
			ProjectID: project.ID,
			EndAt:     &yesterday,

			CreatedByMemberID: &member.ID, // someone to tell
		})
		require.NoError(t, err)

		jobSvc := services.NewJobService(jobs.NewDbJobManager(db))
		scheduler := services.NewTaskNotificationScheduler(adapter.Task(), jobSvc)

		// Run twice — unique key should prevent duplicates
		scheduler.RunOnce(ctx)
		scheduler.RunOnce(ctx)

		count := repository.MustCountAllCtx(t, ctx, repository.Job, db, &map[string]any{
			"kind": map[string]any{"_eq": "task_overdue"},
		})
		assert.Equal(t, int64(1), count, "second run should not create duplicate jobs")
	})
}
