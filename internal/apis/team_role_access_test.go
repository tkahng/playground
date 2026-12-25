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
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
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
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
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
		f.api.Cfg.GoogleGeminiApiKey = "test-key"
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

func (f *teamRoleFixture) createComment(t testing.TB, ctx context.Context, author *models.TeamInfoModel) *models.TaskComment {
	t.Helper()
	comment, err := f.api.App.Adapter().TaskComment().CreateTaskComment(ctx, &models.TaskComment{
		TaskID:            f.task.ID,
		CreatedByMemberID: author.Member.ID,
		Content:           "original",
	})
	require.NoError(t, err)
	return comment
}

func TestApi_TeamRoles_Comments(t *testing.T) {
	withTeamRoles(t, func(ctx context.Context, db database.Dbx, f *teamRoleFixture) {
		comments := f.api.App.Adapter().TaskComment()
		commentsPath := fmt.Sprintf("/tasks/%s/comments", f.task.ID)
		body := apis.UpdateTaskCommentBody{Content: "edited"}

		for role, user := range map[string]*models.TeamInfoModel{"owner": f.owner, "member": f.member, "guest": f.guest} {
			t.Run(role+" adds, reads, edits and deletes their own comment", func(t *testing.T) {
				res := f.do(t, user, http.MethodPost, commentsPath, apis.CreateTaskCommentBody{Content: "hello"})
				require.Equal(t, http.StatusOK, res.Code, res.Body.String())
				created := test.MustUnMarshal[apis.TaskComment](t, res.Body.Bytes())
				assert.Equal(t, "hello", created.Content)
				assert.Equal(t, user.Member.ID, created.CreatedByMemberID)

				res = f.do(t, user, http.MethodGet, commentsPath, nil)
				require.Equal(t, http.StatusOK, res.Code, res.Body.String())
				listed := test.MustUnMarshal[[]*apis.TaskComment](t, res.Body.Bytes())
				require.Len(t, listed, 1)
				assert.Equal(t, created.ID, listed[0].ID)

				path := fmt.Sprintf("%s/%s", commentsPath, created.ID)
				res = f.do(t, user, http.MethodPut, path, body)
				require.Equal(t, http.StatusOK, res.Code, res.Body.String())
				assert.Equal(t, "edited", test.MustUnMarshal[apis.TaskComment](t, res.Body.Bytes()).Content)

				res = f.do(t, user, http.MethodDelete, path, nil)
				require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
				found, err := comments.FindTaskCommentByID(ctx, created.ID)
				require.NoError(t, err)
				assert.Nil(t, found)
			})
		}

		others := []struct {
			name      string
			user      *models.TeamInfoModel
			author    *models.TeamInfoModel
			canDelete bool
		}{
			{"guest with a comment of a member", f.guest, f.member, false},
			{"member with a comment of a guest", f.member, f.guest, false},
			{"owner with a comment of a guest", f.owner, f.guest, true},
		}
		for _, tt := range others {
			t.Run(tt.name, func(t *testing.T) {
				comment := f.createComment(t, ctx, tt.author)
				path := fmt.Sprintf("%s/%s", commentsPath, comment.ID)

				res := f.do(t, tt.user, http.MethodPut, path, body)
				assert.Equal(t, http.StatusForbidden, res.Code)
				assert.Contains(t, res.Body.String(), "only the author can edit this comment")
				found, err := comments.FindTaskCommentByID(ctx, comment.ID)
				require.NoError(t, err)
				require.NotNil(t, found)
				assert.Equal(t, "original", found.Content)

				res = f.do(t, tt.user, http.MethodDelete, path, nil)
				found, err = comments.FindTaskCommentByID(ctx, comment.ID)
				require.NoError(t, err)
				if tt.canDelete {
					assert.Equal(t, http.StatusNoContent, res.Code)
					assert.Nil(t, found)
				} else {
					assert.Equal(t, http.StatusForbidden, res.Code)
					assert.Contains(t, res.Body.String(), "not authorized to delete this comment")
					assert.NotNil(t, found)
				}
			})
		}

		for name, user := range map[string]*models.TeamInfoModel{"outsider": f.outsider, "former member": f.formerMember} {
			t.Run(name+" is refused", func(t *testing.T) {
				// A former member is refused even for a comment they wrote.
				comment := f.createComment(t, ctx, f.formerMember)
				path := fmt.Sprintf("%s/%s", commentsPath, comment.ID)
				before, err := comments.ListTaskComments(ctx, f.task.ID)
				require.NoError(t, err)

				assert.Equal(t, http.StatusForbidden, f.do(t, user, http.MethodGet, commentsPath, nil).Code)
				assert.Equal(t, http.StatusForbidden, f.do(t, user, http.MethodPost, commentsPath, body).Code)
				assert.Equal(t, http.StatusForbidden, f.do(t, user, http.MethodPut, path, body).Code)
				assert.Equal(t, http.StatusForbidden, f.do(t, user, http.MethodDelete, path, nil).Code)

				after, err := comments.ListTaskComments(ctx, f.task.ID)
				require.NoError(t, err)
				assert.Len(t, after, len(before))
				found, err := comments.FindTaskCommentByID(ctx, comment.ID)
				require.NoError(t, err)
				require.NotNil(t, found)
				assert.Equal(t, "original", found.Content)
			})
		}

		t.Run("signed out is unauthorized", func(t *testing.T) {
			comment := f.createComment(t, ctx, f.member)
			path := fmt.Sprintf("%s/%s", commentsPath, comment.ID)

			api := f.api.TestApi
			assert.Equal(t, http.StatusUnauthorized, api.Do(http.MethodGet, commentsPath).Code)
			assert.Equal(t, http.StatusUnauthorized, api.Do(http.MethodPost, commentsPath, apis.JsonToReader(t, body)).Code)
			assert.Equal(t, http.StatusUnauthorized, api.Do(http.MethodPut, path, apis.JsonToReader(t, body)).Code)
			assert.Equal(t, http.StatusUnauthorized, api.Do(http.MethodDelete, path).Code)
		})
	})
}

func TestApi_TeamRoles_GuestCannotChangeTasks(t *testing.T) {
	withTeamRoles(t, func(ctx context.Context, db database.Dbx, f *teamRoleFixture) {
		taskPath := fmt.Sprintf("/tasks/%s", f.task.ID)
		requests := []struct {
			name   string
			method string
			path   string
			body   any
		}{
			{"create", http.MethodPost, fmt.Sprintf("/task-projects/%s", f.project.ID), services.TaskFields{Name: "new", Status: models.TaskStatusTodo}},
			{"edit", http.MethodPut, taskPath, stores.UpdateTaskDto{Name: "renamed", Status: models.TaskStatusDone}},
			{"move", http.MethodPut, taskPath + "/position-status", apis.TaskPositionStatusDTO{Status: models.TaskStatusDone}},
			{"delete", http.MethodDelete, taskPath, nil},
		}
		for _, tt := range requests {
			t.Run(tt.name, func(t *testing.T) {
				res := f.do(t, f.guest, tt.method, tt.path, tt.body)
				assert.Equal(t, http.StatusForbidden, res.Code, res.Body.String())

				tasks, err := f.api.App.Adapter().Task().LoadTaskProjectsTasks(ctx, f.project.ID)
				require.NoError(t, err)
				require.Len(t, tasks, 1)
				require.Len(t, tasks[0], 1)
				assert.Equal(t, f.task.Name, tasks[0][0].Name)
				assert.Equal(t, f.task.Status, tasks[0][0].Status)
			})
		}
	})
}

// A comment by a guest notifies the assignee and the mentioned member, and a mentioned guest
// can read the notification.
func TestApi_TeamRoles_GuestCommentNotifications(t *testing.T) {
	withTeamRoles(t, func(ctx context.Context, db database.Dbx, f *teamRoleFixture) {
		f.task.AssigneeID = &f.member.Member.ID
		require.NoError(t, f.api.App.Adapter().Task().UpdateTask(ctx, f.task))

		commentsPath := fmt.Sprintf("/tasks/%s/comments", f.task.ID)
		comment := func(author, mentioned *models.TeamInfoModel) apis.TaskComment {
			res := f.do(t, author, http.MethodPost, commentsPath, apis.CreateTaskCommentBody{
				Content: fmt.Sprintf("@[Name](%s) please check", mentioned.Member.ID),
			})
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			return test.MustUnMarshal[apis.TaskComment](t, res.Body.Bytes())
		}
		runJobs := func() {
			_, err := db.Exec(ctx, `UPDATE app.jobs SET run_after = clock_timestamp() WHERE status = 'pending'`)
			require.NoError(t, err)
			// Each poll runs one job. A comment adds one job for itself and one per mention.
			for range 2 {
				require.NoError(t, f.api.App.JobManager().PollOnce(ctx))
			}
			assert.Equal(t, int64(0), repository.MustCountAllCtx(t, ctx, repository.Job, db, &map[string]any{
				"status": map[string]any{"_eq": "pending"},
			}))
		}
		notifications := func(user *models.TeamInfoModel, kind string) []*models.Notification {
			found, err := f.api.App.Adapter().Notification().FindNotifications(ctx, &stores.NotificationFilter{
				TeamMemberIds: []uuid.UUID{user.Member.ID},
				Types:         []string{kind},
			})
			require.NoError(t, err)
			return found
		}

		created := comment(f.guest, f.owner)
		runJobs()
		mentions := notifications(f.owner, "task_comment_mention")
		require.Len(t, mentions, 1)
		assert.Contains(t, string(mentions[0].Payload), created.ID.String())
		assert.Contains(t, string(mentions[0].Payload), f.guest.Member.ID.String())
		assert.Len(t, notifications(f.member, "task_comment_created"), 1)
		assert.Empty(t, notifications(f.guest, "task_comment_created"))
		assert.Empty(t, notifications(f.guest, "task_comment_mention"))

		comment(f.member, f.guest)
		runJobs()
		res := f.do(t, f.guest, http.MethodGet, fmt.Sprintf("/team-members/%s/notifications", f.guest.Member.ID), nil)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		assert.Contains(t, res.Body.String(), "task_comment_mention")
	})
}
