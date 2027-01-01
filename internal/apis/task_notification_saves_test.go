package apis_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

// tasksProjectsAndJobs returns every task, project and notification job as text, to check that
// nothing changed.
func tasksProjectsAndJobs(t *testing.T, ctx context.Context, db database.Dbx) []string {
	t.Helper()
	rows, err := database.QueryManySingleColumn[string](ctx, db, `
		select to_jsonb(p)::text from task.task_projects p
		union all select to_jsonb(t)::text from task.tasks t
		union all select to_jsonb(j)::text from app.jobs j where j.kind ~ 'task|project'
		order by 1`)
	require.NoError(t, err)
	return rows
}

// A change to a task or project and the jobs that notify people about it are saved together. If
// a job can't be queued, the request fails and nothing is saved. Otherwise nobody would hear of
// the change, and sending a new task again would create it twice.
func TestApi_TaskChanges_SaveNothingWhenNotificationsCannotBeQueued(t *testing.T) {
	t.Parallel()
	// Not WithTx: after a failed statement, its transaction couldn't be read any more.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		team, task := setupTaskCommentFixture(t, ctx, testApi)
		other := CreateTeamMember(t, testApi.App, &team.Team)
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, team.User.Email)

		taskURL := "/tasks/" + task.ID.String()
		projectURL := "/task-projects/" + task.ProjectID.String()
		dueDate := types.Pointer(time.Now().Add(48 * time.Hour)) // far enough for a due-soon job

		// Every route that notifies someone, with each kind of job it queues. A due date queues
		// two jobs. The second is refused, so the first must not stay either.
		tests := []struct {
			name       string
			method     string
			url        string
			body       any
			refusedJob string
		}{
			{"new task with a due date", http.MethodPost, projectURL, services.TaskFields{Name: "new", Status: models.TaskStatusTodo, EndAt: dueDate}, "task_overdue"},
			{"new task with an assignee", http.MethodPost, projectURL, services.TaskFields{Name: "new", Status: models.TaskStatusTodo, AssigneeID: &other.Member.ID}, "assigned_to_task"},
			{"assign a task", http.MethodPut, taskURL, stores.UpdateTaskDto{Name: "changed", AssigneeID: &other.Member.ID}, "assigned_to_task"},
			{"change a due date", http.MethodPut, taskURL, stores.UpdateTaskDto{Name: "changed", EndAt: dueDate}, "task_overdue"},
			{"complete a task", http.MethodPut, taskURL, stores.UpdateTaskDto{Name: "changed", Status: models.TaskStatusDone}, "task_completed"},
			{"change a task's status", http.MethodPut, taskURL, stores.UpdateTaskDto{Name: "changed", Status: models.TaskStatusInProgress}, "task_status_changed"},
			{"complete a task on the board", http.MethodPut, taskURL + "/position-status", apis.TaskPositionStatusDTO{Status: models.TaskStatusDone}, "task_completed"},
			{"move a task on the board", http.MethodPut, taskURL + "/position-status", apis.TaskPositionStatusDTO{Status: models.TaskStatusInProgress}, "task_status_changed"},
			{"change a project's status", http.MethodPut, projectURL, stores.UpdateTaskProjectBaseDTO{Name: "changed", Status: models.TaskProjectStatusInProgress}, "project_status_changed"},
		}
		for _, tt := range tests {
			// The cases share a database and run in order. Each one must leave it as it was.
			before := tasksProjectsAndJobs(t, ctx, db)
			refuseWrites(t, ctx, db, "insert on app.jobs for each row when (new.kind = '"+tt.refusedJob+"')")

			resp := testApi.TestApi.Do(tt.method, tt.url, header, tt.body)

			assert.Equal(t, http.StatusInternalServerError, resp.Code, tt.name)
			assert.Equal(t, before, tasksProjectsAndJobs(t, ctx, db), tt.name)
			_, err := db.Exec(ctx, "drop trigger refuse_write on app.jobs")
			require.NoError(t, err)
		}
	})
}
