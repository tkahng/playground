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
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// addColumn adds a second "in progress" column to a workflow, after the default one.
func addColumn(t *testing.T, ctx context.Context, app *core.BaseApp, workflowID uuid.UUID) uuid.UUID {
	t.Helper()
	column, err := app.Adapter().Task().CreateWorkflowStatus(ctx, workflowID, &stores.CreateWorkflowStatusDTO{
		Name:     "In review",
		Category: string(models.TaskStatusInProgress),
	})
	require.NoError(t, err)
	return column.ID
}

// The edit forms send the task's status but not its column. A task must stay in its column
// unless its status changes, or renaming a task would move it on the board.
func TestApi_TaskUpdate_KeepsColumnUnlessStatusChanges(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		// A board with two "in progress" columns, and a task in the second one.
		testApi := apis.SetupApi(t, ctx, db)
		team := CreateTeamAndOwner(t, testApi.App)
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, team.User.Email)
		project := core.CreateProjectAndTasks(t, testApi.App, &team.Member)
		require.NotNil(t, project.WorkflowID)
		inReview := addColumn(t, ctx, testApi.App, *project.WorkflowID)
		task, err := testApi.App.Adapter().Task().CreateTask(ctx, &models.Task{
			Name:             "Write docs",
			TeamID:           team.Team.ID,
			ProjectID:        project.ID,
			WorkflowStatusID: &inReview,
		})
		require.NoError(t, err)
		require.Equal(t, models.TaskStatusInProgress, task.Status)

		// Renaming the task with its status unchanged keeps it in the second column.
		res := testApi.TestApi.Put("/tasks/"+task.ID.String(), header, stores.UpdateTaskDto{
			Name:   "Write better docs",
			Status: models.TaskStatusInProgress,
		})
		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
		saved, err := testApi.App.Adapter().Task().FindTaskByID(ctx, task.ID)
		require.NoError(t, err)
		assert.Equal(t, "Write better docs", saved.Name)
		assert.Equal(t, inReview, *saved.WorkflowStatusID)

		// Changing the status still moves it to a column of the new status.
		res = testApi.TestApi.Put("/tasks/"+task.ID.String(), header, stores.UpdateTaskDto{
			Name:   "Write better docs",
			Status: models.TaskStatusDone,
		})
		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
		saved, err = testApi.App.Adapter().Task().FindTaskByID(ctx, task.ID)
		require.NoError(t, err)
		assert.Equal(t, models.TaskStatusDone, saved.Status)
		column, err := testApi.App.Adapter().Task().FindWorkflowStatusByID(ctx, *saved.WorkflowStatusID)
		require.NoError(t, err)
		assert.Equal(t, string(models.TaskStatusDone), column.Category)
	})
}

// Projects have the same kind of status, and their edit form sends it the same way.
func TestApi_TaskProjectUpdate_KeepsWorkflowStatusUnlessStatusChanges(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		// A project in the second "in progress" status of the team's project workflow.
		testApi := apis.SetupApi(t, ctx, db)
		team := CreateTeamAndOwner(t, testApi.App)
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, team.User.Email)
		project := core.CreateProjectAndTasks(t, testApi.App, &team.Member)
		require.NotNil(t, project.WorkflowStatusID)
		first, err := testApi.App.Adapter().Task().FindWorkflowStatusByID(ctx, *project.WorkflowStatusID)
		require.NoError(t, err)
		inReview := addColumn(t, ctx, testApi.App, first.WorkflowID)
		require.NoError(t, testApi.App.Adapter().Task().UpdateTaskProject(ctx, project.ID, &stores.UpdateTaskProjectBaseDTO{
			Name:             project.Name,
			WorkflowStatusID: &inReview,
		}))

		// Renaming it with its status unchanged keeps the second one.
		res := testApi.TestApi.Put("/task-projects/"+project.ID.String(), header, stores.UpdateTaskProjectBaseDTO{
			Name:   "Launch",
			Status: models.TaskProjectStatusInProgress,
		})
		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
		saved, err := testApi.App.Adapter().Task().FindTaskProjectByID(ctx, project.ID)
		require.NoError(t, err)
		assert.Equal(t, "Launch", saved.Name)
		assert.Equal(t, inReview, *saved.WorkflowStatusID)

		// Changing the status still changes it.
		res = testApi.TestApi.Put("/task-projects/"+project.ID.String(), header, stores.UpdateTaskProjectBaseDTO{
			Name:   "Launch",
			Status: models.TaskProjectStatusDone,
		})
		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
		saved, err = testApi.App.Adapter().Task().FindTaskProjectByID(ctx, project.ID)
		require.NoError(t, err)
		assert.Equal(t, models.TaskProjectStatusDone, saved.Status)
		assert.NotEqual(t, inReview, *saved.WorkflowStatusID)
	})
}
