package apis_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// runTaskJobs runs the waiting task and project jobs now, also those planned for later. It
// returns who has a notification of the given type, once for each notification.
func runTaskJobs(t *testing.T, ctx context.Context, testApi *apis.TestApi, db database.Dbx, notificationType string) []uuid.UUID {
	t.Helper()
	for {
		waiting, err := database.Exec(ctx, db, `update app.jobs set run_after = clock_timestamp()
			where status = 'pending' and kind ~ 'task|project'`)
		require.NoError(t, err)
		if waiting == 0 {
			break
		}
		require.NoError(t, testApi.App.JobManager().PollOnce(ctx))
	}
	notified, err := database.QueryManySingleColumn[uuid.UUID](ctx, db,
		"select team_member_id from messaging.notifications where type = $1", notificationType)
	require.NoError(t, err)
	return notified
}

// Someone who gets a new task hears about it, as they do when an existing task is assigned to
// them. Nobody is told about a task they created for themselves.
func TestApi_TaskCreate_NotifiesAssignee(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		team, task := setupTaskCommentFixture(t, ctx, testApi)
		other := CreateTeamMember(t, testApi.App, &team.Team)
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, team.User.Email)

		// The owner creates one task for the other member and one for themselves.
		for _, assignee := range []uuid.UUID{other.Member.ID, team.Member.ID} {
			resp := testApi.TestApi.Post("/task-projects/"+task.ProjectID.String(), header,
				services.TaskFields{Name: "new", Status: models.TaskStatusTodo, AssigneeID: &assignee})
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		}

		// Only the other member is told, once.
		assert.Equal(t, []uuid.UUID{other.Member.ID}, runTaskJobs(t, ctx, testApi, db, "assigned_to_task"))
	})
}

// Assigning a task to yourself is not news, so it sends nothing.
func TestApi_TaskUpdate_AssigningYourselfNotifiesNobody(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		team, task := setupTaskCommentFixture(t, ctx, testApi)
		other := CreateTeamMember(t, testApi.App, &team.Team)
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, team.User.Email)
		assign := func(assignee uuid.UUID) {
			resp := testApi.TestApi.Put("/tasks/"+task.ID.String(), header, stores.UpdateTaskDto{Name: "task", AssigneeID: &assignee})
			require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		}

		assign(team.Member.ID)
		assert.Empty(t, runTaskJobs(t, ctx, testApi, db, "assigned_to_task"))

		// Giving it to someone else does notify them, so the jobs above did run.
		assign(other.Member.ID)
		assert.Equal(t, []uuid.UUID{other.Member.ID}, runTaskJobs(t, ctx, testApi, db, "assigned_to_task"))
	})
}

// A project's status change is news for everyone involved except the person who changed it.
func TestApi_TaskProjectUpdate_DoesNotNotifyWhoChangedTheStatus(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		team, task := setupTaskCommentFixture(t, ctx, testApi)
		other := CreateTeamMember(t, testApi.App, &team.Team)
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, team.User.Email)

		// The owner created the project, and the other member is its assignee.
		_, err := db.Exec(ctx, "update task.task_projects set assignee_id = $1 where id = $2", other.Member.ID, task.ProjectID)
		require.NoError(t, err)

		resp := testApi.TestApi.Put("/task-projects/"+task.ProjectID.String(), header,
			stores.UpdateTaskProjectBaseDTO{Name: "project", Status: models.TaskProjectStatusInProgress})
		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())

		assert.Equal(t, []uuid.UUID{other.Member.ID}, runTaskJobs(t, ctx, testApi, db, "project_status_changed"))
	})
}
