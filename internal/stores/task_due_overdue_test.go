package stores_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// taskNames returns the names of tasks, to compare them with what a test expects.
func taskNames(tasks []*models.Task) []string {
	names := make([]string, 0, len(tasks))
	for _, task := range tasks {
		names = append(names, task.Name)
	}
	return names
}

// The due-soon check must find each task in its period once, so the start counts and the end
// doesn't. Completed tasks are left out, and the column decides which ones those are.
func TestFindUncompletedTasksDueBetween(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)
		user := stores.CreateUser(adapter, ctx, "due-between@example.com")
		team := stores.CreateTeam(adapter, ctx, "due-between-team")
		member := stores.CreateTeamMember(adapter, ctx, team, user, models.TeamMemberRoleOwner, true)
		project := stores.CreateTeamProject(adapter, ctx, member, "proj", "proj")
		column := func(name string, category models.TaskStatus, completed bool) *uuid.UUID {
			status, err := adapter.Task().CreateWorkflowStatus(ctx, *project.WorkflowID, &stores.CreateWorkflowStatusDTO{
				Name: name, Category: string(category), IsCompleted: &completed,
			})
			require.NoError(t, err)
			return &status.ID
		}
		createTask := func(name string, status models.TaskStatus, columnID *uuid.UUID, dueDate *time.Time) {
			stores.CreateTask(adapter, ctx, &models.Task{
				Name: name, Status: status, WorkflowStatusID: columnID, TeamID: team.ID, ProjectID: project.ID, EndAt: dueDate,
			})
		}
		from := time.Now().Truncate(time.Microsecond) // as precise as Postgres
		to := from.Add(time.Hour)
		before := from.Add(-time.Second)
		middle := from.Add(time.Minute)

		// Tasks at the edges of the period, and one without a due date.
		createTask("before", models.TaskStatusTodo, nil, &before)
		createTask("at the start", models.TaskStatusTodo, nil, &from)
		createTask("at the end", models.TaskStatusTodo, nil, &to)
		createTask("no due date", models.TaskStatusTodo, nil, nil)

		// Tasks in the period whose column and status agree or differ.
		createTask("done", models.TaskStatusDone, nil, &middle)
		createTask("completed in progress", models.TaskStatusInProgress, column("Released", models.TaskStatusInProgress, true), &middle)
		createTask("done but not completed", models.TaskStatusDone, column("To verify", models.TaskStatusDone, false), &middle)

		tasks, err := adapter.Task().FindUncompletedTasksDueBetween(ctx, from, to)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"at the start", "done but not completed"}, taskNames(tasks))
	})
}

// The hourly check queues a job for every task found here. So a task is only found while someone
// still has to be told. Otherwise it would get a job that does nothing each hour, for ever.
func TestFindTasksOverdue_OnlyWhileSomeoneMustBeTold(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)
		team := stores.CreateTeam(adapter, ctx, "told-team")
		addMember := func(email string) *models.TeamMember {
			return stores.CreateTeamMember(adapter, ctx, team, stores.CreateUser(adapter, ctx, email), models.TeamMemberRoleMember, false)
		}
		member := addMember("told@example.com")
		other := addMember("other@example.com")

		// Someone who left the team, and someone who turned this notification off.
		former := addMember("former@example.com")
		former.Active = false
		former.UserID = nil
		_, err := adapter.TeamMember().UpdateTeamMember(ctx, former)
		require.NoError(t, err)
		muted := addMember("muted@example.com")
		require.NoError(t, adapter.Notification().UpsertNotificationPreference(ctx, muted.ID, "task_overdue", false))

		// Each task is overdue, with this assignee and reporter.
		project := stores.CreateTeamProject(adapter, ctx, member, "proj", "proj")
		dueDate := time.Now().Add(-48 * time.Hour)
		createTask := func(name string, assignee, reporter *models.TeamMember) *models.Task {
			return stores.CreateTask(adapter, ctx, &models.Task{
				Name: name, Status: models.TaskStatusTodo, TeamID: team.ID, ProjectID: project.ID,
				EndAt: &dueDate, AssigneeID: &assignee.ID, ReporterID: &reporter.ID,
			})
		}
		tell := func(task *models.Task, dueDate time.Time, notificationType string) {
			_, err := adapter.Notification().CreateTaskReminders(ctx, task.ID, dueDate, notificationType, []uuid.UUID{member.ID})
			require.NoError(t, err)
		}

		// Nobody is left to tell: told already, gone, or not interested.
		tell(createTask("told", member, member), dueDate, "task_overdue")
		createTask("former", former, former)
		createTask("muted", muted, muted)

		// Nobody has to hear about a task in a completed column, whatever its status is.
		completed := true
		column, err := adapter.Task().CreateWorkflowStatus(ctx, *project.WorkflowID, &stores.CreateWorkflowStatusDTO{
			Name: "Released", Category: string(models.TaskStatusTodo), IsCompleted: &completed,
		})
		require.NoError(t, err)
		released := createTask("completed column", member, member)
		released.WorkflowStatusID = &column.ID
		require.NoError(t, adapter.Task().UpdateTask(ctx, released))

		// Someone is: nobody was told, one of two was, or it was about something else.
		createTask("new", member, member)
		tell(createTask("one of two", member, other), dueDate, "task_overdue")
		tell(createTask("other due date", member, member), dueDate.Add(-time.Hour), "task_overdue")
		tell(createTask("other type", member, member), dueDate, "task_due_today")

		tasks, err := adapter.Task().FindTasksOverdue(ctx)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"new", "one of two", "other due date", "other type"}, taskNames(tasks))
	})
}

func TestFindTasksOverdue(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)
		user := stores.CreateUser(adapter, ctx, "overdue@example.com")
		team := stores.CreateTeam(adapter, ctx, "overdue-team")
		member := stores.CreateTeamMember(adapter, ctx, team, user, models.TeamMemberRoleOwner, true)
		project := stores.CreateTeamProject(adapter, ctx, member, "proj", "proj")

		now := time.Now().UTC()
		startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		yesterday := startOfDay.Add(-2 * time.Hour)
		midDay := startOfDay.Add(12 * time.Hour)

		overdue := stores.CreateTask(adapter, ctx, &models.Task{
			Name:      "overdue",
			Status:    models.TaskStatusInProgress,
			TeamID:    team.ID,
			ProjectID: project.ID,
			EndAt:     &yesterday,

			CreatedByMemberID: &member.ID, // someone to tell
		})
		doneOverdue := stores.CreateTask(adapter, ctx, &models.Task{
			Name:      "done but overdue",
			Status:    models.TaskStatusDone,
			TeamID:    team.ID,
			ProjectID: project.ID,
			EndAt:     &yesterday,

			CreatedByMemberID: &member.ID, // someone to tell
		})
		dueToday := stores.CreateTask(adapter, ctx, &models.Task{
			Name:      "due today not overdue",
			Status:    models.TaskStatusTodo,
			TeamID:    team.ID,
			ProjectID: project.ID,
			EndAt:     &midDay,

			CreatedByMemberID: &member.ID, // someone to tell
		})
		_ = stores.CreateTask(adapter, ctx, &models.Task{
			Name:      "no due date",
			Status:    models.TaskStatusTodo,
			TeamID:    team.ID,
			ProjectID: project.ID,
		})

		tasks, err := adapter.Task().FindTasksOverdue(ctx)
		require.NoError(t, err)

		ids := make(map[string]bool)
		for _, tk := range tasks {
			ids[tk.ID.String()] = true
		}

		assert.True(t, ids[overdue.ID.String()], "overdue task should be included")
		assert.False(t, ids[doneOverdue.ID.String()], "done task should not be included even if past due")
		assert.False(t, ids[dueToday.ID.String()], "due-today task should not be in overdue list")
	})
}
