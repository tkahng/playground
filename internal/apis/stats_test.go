package apis_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// The admin overview is about the whole app, so its numbers include every team, also those
// the admin isn't in. TestOperationAccess checks that only admins can load them.
func TestApi_Stats_CountsAllTeams(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		admin := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("admin@example.com"), core.UserWithPermission(shared.PermissionNameAdmin))
		header := core.CreateTokenHeader(t, testApi.App, admin.User.Email)

		getStats := func() models.TaskStats {
			response := testApi.TestApi.Get("/stats", header)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var body apis.UserStats
			require.NoError(t, json.NewDecoder(response.Body).Decode(&body))
			return body.Task
		}

		// Without any project, the answer is zeros and not an error.
		assert.Equal(t, models.TaskStats{}, getStats())

		// Two teams without the admin: one finished project with two finished tasks, and one
		// open project with three open tasks.
		first := CreateTeamAndOwner(t, testApi.App)
		core.CreateProjectAndTasks(t, testApi.App, &first.Member,
			core.WithProjectStatus(models.TaskProjectStatusDone),
			core.WithTaskByCountAndStatus(2, models.TaskStatusDone))
		second := CreateTeamAndOwner(t, testApi.App)
		core.CreateProjectAndTasks(t, testApi.App, &second.Member,
			core.WithProjectStatus(models.TaskProjectStatusTodo),
			core.WithTaskByCountAndStatus(3, models.TaskStatusTodo))

		assert.Equal(t, models.TaskStats{
			TotalProjects:     2,
			CompletedProjects: 1,
			TotalTasks:        5,
			CompletedTasks:    2,
		}, getStats())
	})
}
