package apis_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// refuseWrites makes the database refuse some writes until the test ends. The trigger says
// which, as in "insert on app.jobs for each row when (new.kind = 'task_completed')".
func refuseWrites(t *testing.T, ctx context.Context, db database.Dbx, trigger string) {
	t.Helper()
	_, err := db.Exec(ctx, `create or replace function public.refuse_write() returns trigger language plpgsql as
		$$ begin raise exception 'write refused by test'; end $$`)
	require.NoError(t, err)
	_, err = db.Exec(ctx, "create trigger refuse_write before "+trigger+" execute function public.refuse_write()")
	require.NoError(t, err)
}

// A project and its tasks are created together. If one task can't be saved, the request fails
// and nothing is left behind, so that sending it again doesn't create the project twice.
func TestApi_TaskProjectCreate_SavesNothingWhenATaskFails(t *testing.T) {
	t.Parallel()
	// Not WithTx: after a failed statement, its transaction couldn't be read any more.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		team := CreateTeamAndOwner(t, testApi.App)
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, team.User.Email)

		// The first task is fine. The second asks for a column that doesn't exist.
		unknownColumn := uuid.New()
		resp := testApi.TestApi.Post(fmt.Sprintf("/teams/%s/task-projects", team.Team.ID), header,
			apis.CreateTaskProjectWithoutTeamWithTasks{
				CreateTaskProjectWithoutTeamDTO: apis.CreateTaskProjectWithoutTeamDTO{Name: "Trip", Status: models.TaskProjectStatusTodo},
				Tasks: []apis.CreateTaskProjectTaskDTO{
					{Name: "first", Status: models.TaskStatusTodo},
					{Name: "second", Status: models.TaskStatusTodo, WorkflowStatusID: &unknownColumn},
				},
			})
		assert.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())

		// Neither the project nor the first task was saved.
		assert.Zero(t, repository.MustCountAllCtx(t, ctx, repository.TaskProject, db, nil))
		assert.Zero(t, repository.MustCountAllCtx(t, ctx, repository.Task, db, nil))
	})
}

// roundTripFunc answers HTTP requests in place of the network.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The same rule holds for a project planned by AI, which is created by another route.
func TestApi_TaskProjectCreateWithAi_SavesNothingWhenATaskFails(t *testing.T) {
	// Not parallel: it replaces http.DefaultTransport, so that no request reaches the AI service.
	transport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = transport })

	// The AI service answers with a project of two tasks.
	plan, err := json.Marshal(`{"project":{"name":"Trip"},"tasks":[{"name":"first"},{"name":"second"}]}`)
	require.NoError(t, err)
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		answer := fmt.Sprintf(`{"candidates":[{"content":{"parts":[{"text":%s}]}}]}`, plan)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(answer))}, nil
	})

	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		testApi.Cfg.GoogleGeminiApiKey = "test-key"
		team := CreateTeamAndOwner(t, testApi.App)
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, team.User.Email)
		create := func() int {
			return testApi.TestApi.Post(fmt.Sprintf("/teams/%s/task-projects/ai", team.Team.ID), header,
				apis.TaskProjectCreateWithAiDto{Input: "plan a trip"}).Code
		}

		// The second task can't be saved, so neither the project nor the first task is.
		refuseWrites(t, ctx, db, "insert on task.tasks for each row when (new.name = 'second')")
		assert.Equal(t, http.StatusInternalServerError, create())
		assert.Zero(t, repository.MustCountAllCtx(t, ctx, repository.TaskProject, db, nil))
		assert.Zero(t, repository.MustCountAllCtx(t, ctx, repository.Task, db, nil))

		// Without the refusal the same plan is saved, so the check above failed for that reason.
		_, err := db.Exec(ctx, "drop trigger refuse_write on task.tasks")
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, create())
		assert.Equal(t, int64(2), repository.MustCountAllCtx(t, ctx, repository.Task, db, nil))
	})
}

// A project's workflow decides which columns its tasks can be in. Both change together, because
// tasks in a column of another workflow would disappear from the board.
func TestApi_TaskProjectUpdate_SavesNothingWhenTasksCannotMove(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		team, task := setupTaskCommentFixture(t, ctx, testApi)
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, team.User.Email)
		before, err := testApi.App.Adapter().Task().FindTaskProjectByID(ctx, task.ProjectID)
		require.NoError(t, err)

		// Change the name and the workflow while the tasks can't be moved to its columns.
		otherWorkflow, _ := createAssignableTaskWorkflow(t, testApi.App, team.Team.ID, team.Member.ID)
		refuseWrites(t, ctx, db, "update on task.tasks for each row")
		resp := testApi.TestApi.Put(fmt.Sprintf("/task-projects/%s", task.ProjectID), header,
			stores.UpdateTaskProjectBaseDTO{Name: "renamed", WorkflowID: &otherWorkflow})
		assert.Equal(t, http.StatusInternalServerError, resp.Code)

		// The project still has its name and its workflow.
		after, err := testApi.App.Adapter().Task().FindTaskProjectByID(ctx, task.ProjectID)
		require.NoError(t, err)
		assert.Equal(t, before.Name, after.Name)
		assert.Equal(t, before.WorkflowID, after.WorkflowID)
	})
}
