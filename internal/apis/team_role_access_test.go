package apis_test

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
)

// teamRoleFixture is a team with one user per role, and a project with one task created by the owner.
// The outsider owns another team. The former member is no longer active in the team.
type teamRoleFixture struct {
	api     *apis.TestApi
	owner   *models.TeamInfoModel
	member  *models.TeamInfoModel
	guest   *models.TeamInfoModel
	project *models.TaskProject
	task    *models.Task

	outsider     *models.TeamInfoModel
	formerMember *models.TeamInfoModel
}

func withTeamRoles(t *testing.T, fn func(ctx context.Context, db database.Dbx, f *teamRoleFixture)) {
	t.Helper()
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
		api := apis.SetupApi(t, ctx, db)
		owner := CreateTeamAndOwner(t, api.App)
		f := &teamRoleFixture{
			api:          api,
			owner:        owner,
			member:       CreateTeamMember(t, api.App, &owner.Team),
			guest:        CreateTeamMember(t, api.App, &owner.Team, core.TeamWithRole(models.TeamMemberRoleGuest)),
			outsider:     CreateTeamAndOwner(t, api.App),
			formerMember: CreateTeamMember(t, api.App, &owner.Team),
		}
		f.formerMember.Member.Active = false
		_, err := api.App.Adapter().TeamMember().UpdateTeamMember(ctx, &f.formerMember.Member)
		require.NoError(t, err)
		f.project, f.task = f.createProject(t, ctx, owner)
		fn(ctx, db, f)
	})
}

func (f *teamRoleFixture) createProject(t testing.TB, ctx context.Context, creator *models.TeamInfoModel) (*models.TaskProject, *models.Task) {
	t.Helper()
	project := core.CreateProjectAndTasks(t, f.api.App, &creator.Member, core.WithTaskByCountAndStatus(1, models.TaskStatusTodo))
	tasks, err := f.api.App.Adapter().Task().LoadTaskProjectsTasks(ctx, project.ID)
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	require.Len(t, tasks[0], 1)
	return project, tasks[0][0]
}

func (f *teamRoleFixture) do(t testing.TB, as *models.TeamInfoModel, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	header, _ := core.CreateAccessHeaderAndRefreshToken(t, f.api.App, as.User.Email)
	args := []any{header}
	if body != nil {
		args = append(args, apis.JsonToReader(t, body))
	}
	return f.api.TestApi.Do(method, path, args...)
}

func TestApi_TeamRoles_ViewProjects(t *testing.T) {
	withTeamRoles(t, func(ctx context.Context, db database.Dbx, f *teamRoleFixture) {
		projectsPath := fmt.Sprintf("/teams/%s/task-projects", f.owner.Team.ID)
		workflowsPath := fmt.Sprintf("/teams/%s/workflows", f.owner.Team.ID)
		projectPath := fmt.Sprintf("/task-projects/%s", f.project.ID)
		tasksPath := projectPath + "/tasks"
		taskPath := fmt.Sprintf("/tasks/%s", f.task.ID)

		for role, user := range map[string]*models.TeamInfoModel{"owner": f.owner, "member": f.member, "guest": f.guest} {
			t.Run(role+" sees projects, workflows and tasks", func(t *testing.T) {
				res := f.do(t, user, http.MethodGet, projectsPath, nil)
				require.Equal(t, http.StatusOK, res.Code, res.Body.String())
				projects := test.MustUnMarshal[apis.ApiPaginatedResponse[*apis.TaskProject]](t, res.Body.Bytes())
				require.Len(t, projects.Data, 1)
				assert.Equal(t, f.project.ID, projects.Data[0].ID)

				res = f.do(t, user, http.MethodGet, tasksPath, nil)
				require.Equal(t, http.StatusOK, res.Code, res.Body.String())
				tasks := test.MustUnMarshal[apis.ApiPaginatedResponse[*apis.Task]](t, res.Body.Bytes())
				require.Len(t, tasks.Data, 1)
				assert.Equal(t, f.task.ID, tasks.Data[0].ID)

				for _, path := range []string{workflowsPath, projectPath, taskPath} {
					res = f.do(t, user, http.MethodGet, path, nil)
					assert.Equal(t, http.StatusOK, res.Code, "%s: %s", path, res.Body.String())
				}
			})
		}

		for name, user := range map[string]*models.TeamInfoModel{"outsider": f.outsider, "former member": f.formerMember} {
			t.Run(name+" sees nothing", func(t *testing.T) {
				for _, path := range []string{projectsPath, workflowsPath, tasksPath, projectPath, taskPath} {
					res := f.do(t, user, http.MethodGet, path, nil)
					assert.Equal(t, http.StatusForbidden, res.Code, path)
				}
			})
		}
	})
}

func TestApi_TeamRoles_EditAndDeleteProjects(t *testing.T) {
	withTeamRoles(t, func(ctx context.Context, db database.Dbx, f *teamRoleFixture) {
		tasks := f.api.App.Adapter().Task()
		update := stores.UpdateTaskProjectBaseDTO{Name: "Renamed", Status: models.TaskProjectStatusInProgress}

		allowed := []struct {
			name    string
			user    *models.TeamInfoModel
			creator *models.TeamInfoModel
		}{
			{"owner with a project of a member", f.owner, f.member},
			{"member with a project of the owner", f.member, f.owner},
			{"member with their own project", f.member, f.member},
		}
		for _, tt := range allowed {
			t.Run(tt.name, func(t *testing.T) {
				project, _ := f.createProject(t, ctx, tt.creator)
				path := fmt.Sprintf("/task-projects/%s", project.ID)

				res := f.do(t, tt.user, http.MethodPut, path, update)
				require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
				found, err := tasks.FindTaskProjectByID(ctx, project.ID)
				require.NoError(t, err)
				require.NotNil(t, found)
				assert.Equal(t, "Renamed", found.Name)
				assert.Equal(t, models.TaskProjectStatusInProgress, found.Status)

				res = f.do(t, tt.user, http.MethodDelete, path, nil)
				require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
				found, err = tasks.FindTaskProjectByID(ctx, project.ID)
				require.NoError(t, err)
				assert.Nil(t, found)
			})
		}

		refused := map[string]*models.TeamInfoModel{"guest": f.guest, "outsider": f.outsider, "former member": f.formerMember}
		for name, user := range refused {
			t.Run(name+" is refused", func(t *testing.T) {
				path := fmt.Sprintf("/task-projects/%s", f.project.ID)
				assert.Equal(t, http.StatusForbidden, f.do(t, user, http.MethodPut, path, update).Code)
				assert.Equal(t, http.StatusForbidden, f.do(t, user, http.MethodDelete, path, nil).Code)

				found, err := tasks.FindTaskProjectByID(ctx, f.project.ID)
				require.NoError(t, err)
				require.NotNil(t, found)
				assert.Equal(t, f.project.Name, found.Name)
			})
		}
	})
}

// The daily token count is stubbed to be used up, so no request gets as far as the AI service.
func TestApi_TeamRoles_CreateProjectWithAi(t *testing.T) {
	withTeamRoles(t, func(ctx context.Context, db database.Dbx, f *teamRoleFixture) {
		adapter, ok := f.api.App.Adapter().(*stores.StorageAdapterDecorator)
		require.True(t, ok)
		quotaChecks := 0
		adapter.AiUsageFunc.GetDailyTokensByTeamFunc = func(context.Context, uuid.UUID, time.Time) (int64, error) {
			quotaChecks++
			return math.MaxInt64, nil
		}

		tests := []struct {
			name        string
			user        *models.TeamInfoModel
			status      int
			quotaChecks int
		}{
			{"owner reaches the quota check", f.owner, http.StatusTooManyRequests, 1},
			{"member reaches the quota check", f.member, http.StatusTooManyRequests, 1},
			{"guest is refused before the quota check", f.guest, http.StatusForbidden, 0},
			{"outsider is refused before the quota check", f.outsider, http.StatusForbidden, 0},
			{"former member is refused before the quota check", f.formerMember, http.StatusForbidden, 0},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				quotaChecks = 0
				res := f.do(t, tt.user, http.MethodPost, fmt.Sprintf("/teams/%s/task-projects/ai", f.owner.Team.ID), apis.TaskProjectCreateWithAiDto{Input: "plan a trip"})
				assert.Equal(t, tt.status, res.Code, res.Body.String())
				assert.Equal(t, tt.quotaChecks, quotaChecks)
			})
		}
	})
}
