package apis_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/tools/gemini"
	"github.com/tkahng/playground/internal/tools/types"
)

var (
	everyRole    = []caller{asOwner, asOtherOwner, asMember, asGuest}
	contributors = []caller{asOwner, asOtherOwner, asMember}
	owners       = []caller{asOwner, asOtherOwner}
	billingOwner = []caller{asOwner}
)

// teamAccessRule says who may use a team operation. Everyone else must be refused.
type teamAccessRule struct {
	operation string
	name      string // set when an operation has several rules
	allow     []caller
	body      func(f *accessTeam) any
	// own is for operations on the caller's own membership. Callers who were never in
	// the team use the owner's.
	own bool
	// prepare adds what the request needs. It can change f.params.
	prepare func(t testing.TB, env *accessEnv, f *accessTeam, as caller)
	// allowedStatus is the status when access is allowed. The default is any success.
	allowedStatus int
	// otherStatus has callers that get past the access check but can't do this now.
	otherStatus map[caller]int
}

func ownComment(t testing.TB, env *accessEnv, f *accessTeam, as caller) {
	author, ok := f.members[as]
	if !ok {
		author = f.members[asTeammate]
	}
	f.params["comment-id"] = env.createComment(t, uuid.MustParse(f.params["task-id"]), author).String()
}

func ownNotification(t testing.TB, env *accessEnv, f *accessTeam, as caller) {
	f.params["notification-id"] = env.createNotification(t, f.membershipOf(as)).String()
}

func subscribe(t testing.TB, env *accessEnv, f *accessTeam, _ caller) {
	CreateTeamSubscription(t, env.api.App, f.team, core.SubscriptionWithID("sub_"+uuid.NewString()), core.SubscriptionWithItemID("item_"+uuid.NewString()))
}

// useUpAiQuota stops AI requests after the access check, so that none is sent.
func useUpAiQuota(t testing.TB, env *accessEnv, f *accessTeam, _ caller) {
	env.api.Cfg.GoogleGeminiApiKey = "test-key"
	require.NoError(t, env.api.App.AiUsage().RecordUsage(env.ctx, env.users[asOwner].ID, f.members[asOwner].ID, f.team.Team.ID,
		gemini.Usage{TotalTokens: services.FreeTierDailyTokenLimit}))
}

func (f *accessTeam) membershipOf(c caller) *models.TeamMember {
	if m, ok := f.members[c]; ok {
		return m
	}
	return f.members[asOwner]
}

func fixedBody(body any) func(*accessTeam) any {
	return func(*accessTeam) any { return body }
}

var teamAccessRules = []teamAccessRule{
	// projects and tasks
	{operation: "task-project-list", allow: everyRole},
	{operation: "task-project-get", allow: everyRole},
	{operation: "task-list", allow: everyRole},
	{operation: "task-get", allow: everyRole},
	{operation: "task-project-create", allow: contributors, body: fixedBody(map[string]any{"name": "New project"})},
	{operation: "task-project-create-with-ai", allow: contributors, body: fixedBody(map[string]any{"input": "Plan a trip"}),
		prepare: useUpAiQuota, allowedStatus: http.StatusTooManyRequests},
	{operation: "task-project-update", allow: contributors, body: fixedBody(stores.UpdateTaskProjectBaseDTO{Name: "Renamed"})},
	{operation: "task-project-delete", allow: contributors},
	{operation: "task-project-tasks-create", allow: contributors, body: fixedBody(services.TaskFields{Name: "New task", Status: models.TaskStatusTodo})},
	{operation: "task-update", allow: contributors, body: fixedBody(stores.UpdateTaskDto{Name: "Renamed", Status: models.TaskStatusTodo})},
	{operation: "update-task-position-status", allow: contributors, body: fixedBody(apis.TaskPositionStatusDTO{Status: models.TaskStatusDone})},
	{operation: "task-delete", allow: owners},
	{operation: "team-ai-usage-status", allow: everyRole},

	// comments
	{operation: "task-comment-list", allow: everyRole},
	{operation: "task-comment-create", allow: everyRole, body: fixedBody(apis.CreateTaskCommentBody{Content: "Hello"})},
	{operation: "task-comment-update", name: "own comment", allow: everyRole, prepare: ownComment,
		body: fixedBody(apis.UpdateTaskCommentBody{Content: "second version"})},
	{operation: "task-comment-update", name: "comment of someone else", allow: nil,
		body: fixedBody(apis.UpdateTaskCommentBody{Content: "second version"})},
	{operation: "task-comment-delete", name: "own comment", allow: everyRole, prepare: ownComment},
	{operation: "task-comment-delete", name: "comment of someone else", allow: owners},

	// workflows
	{operation: "workflow-list", allow: everyRole},
	{operation: "workflow-create", allow: owners, body: fixedBody(apis.WorkflowCreateRequestDTO{AppliesTo: "task", Name: "New workflow"})},
	{operation: "workflow-update", allow: owners, body: fixedBody(stores.UpdateWorkflowDTO{Name: types.Pointer("Renamed")})},
	{operation: "workflow-delete", allow: owners},
	{operation: "workflow-set-default", allow: owners},
	{operation: "workflow-archive", allow: owners},
	{operation: "workflow-status-create", allow: owners, body: fixedBody(stores.CreateWorkflowStatusDTO{Name: "Review", Category: "in_progress"})},
	{operation: "workflow-status-update", allow: owners, body: fixedBody(stores.UpdateWorkflowStatusDTO{Name: types.Pointer("Renamed")})},
	{operation: "workflow-status-delete", allow: owners},
	{operation: "workflow-status-reorder", allow: owners, body: func(f *accessTeam) any {
		ids := []uuid.UUID{}
		for _, status := range slices.Backward(f.statuses) {
			ids = append(ids, status.ID)
		}
		return stores.ReorderWorkflowStatusesDTO{StatusIds: ids}
	}},

	// team and members
	{operation: "get-team-by-slug", allow: everyRole},
	{operation: "update-select-team", allow: everyRole},
	{operation: "update-team", allow: owners, body: fixedBody(apis.UpdateTeamDto{Name: "Renamed team", Slug: "renamed-team"})},
	{operation: "delete-team", allow: owners},
	{operation: "get-team-team-members", allow: everyRole},
	{operation: "find-team-team-member-by-id", allow: everyRole},
	{operation: "update-team-member", allow: owners, body: fixedBody(apis.UpdateTeamMemberDto{Role: apis.TeamMemberRoleGuest})},
	{operation: "update-team-member", name: "own role", allow: owners, own: true, body: fixedBody(apis.UpdateTeamMemberDto{Role: apis.TeamMemberRoleOwner})},
	{operation: "delete-team-member", allow: owners},
	{operation: "create-team-invitation", allow: owners, body: fixedBody(apis.InviteTeamMemberDto{Email: "invitee@example.com", Role: "member"})},
	{operation: "cancel-invitation", allow: owners},
	{operation: "leave-team", allow: []caller{asOtherOwner, asMember, asGuest}, otherStatus: map[caller]int{asOwner: http.StatusBadRequest}},

	// billing
	{operation: "team-subscriptions-active", allow: everyRole},
	{operation: "create-team-checkout-session", allow: billingOwner, body: fixedBody(apis.StripePaymentPayload{PriceID: services.ProMonthlyPrice.ID})},
	{operation: "stripe-billing-portal-team", allow: billingOwner, prepare: subscribe},
	{operation: "reassign-billing-access", allow: billingOwner,
		prepare: func(_ testing.TB, _ *accessEnv, f *accessTeam, _ caller) {
			f.params["team-member-id"] = f.members[asOtherOwner].ID.String()
		}},

	// notifications
	{operation: "issue-sse-ticket", allow: everyRole, own: true},
	{operation: "find-team-members-notifications", allow: everyRole, own: true},
	{operation: "find-team-members-notifications", name: "of someone else", allow: nil},
	{operation: "unread-team-members-notifications-count", allow: everyRole, own: true},
	{operation: "read-team-members-notifications", allow: everyRole, own: true, prepare: ownNotification},
	{operation: "delete-team-members-notifications", allow: everyRole, own: true, prepare: ownNotification},
	{operation: "mark-all-team-members-notifications-read", allow: everyRole, own: true},
	{operation: "get-notification-preferences", allow: everyRole, own: true},
	{operation: "upsert-notification-preference", allow: everyRole, own: true, body: fixedBody(map[string]any{"enabled": false})},
}

func (rule teamAccessRule) title() string {
	if rule.name == "" {
		return rule.operation
	}
	return rule.operation + ", " + rule.name
}

func (rule teamAccessRule) requestBody(f *accessTeam) any {
	if rule.body == nil {
		return nil
	}
	return rule.body(f)
}

// TestTeamAccess_ByRole sends the same valid request as each kind of caller. The allowed
// callers prove that the request is valid, so a refusal can only come from the rule.
func TestTeamAccess_ByRole(t *testing.T) {
	withAccessEnv(t, func(t *testing.T, env *accessEnv) {
		var f *accessTeam
		for _, rule := range teamAccessRules {
			t.Run(rule.title(), func(t *testing.T) {
				operation := env.operation(t, rule.operation)
				for _, as := range allCallers {
					t.Run(string(as), func(t *testing.T) {
						// Keep the team until something changes it.
						if f == nil {
							f = env.createTeam(t)
						}
						params := f.params
						f.params = maps.Clone(params)
						if rule.own {
							f.params["team-member-id"] = f.membershipOf(as).ID.String()
						}
						if rule.prepare != nil {
							rule.prepare(t, env, f, as)
						}
						before := env.data(t, f)
						response := env.send(t, as, operation, f.params, "", rule.requestBody(f))
						changed := env.data(t, f) != before
						f.params = params
						if changed || rule.prepare != nil {
							f = nil
						}
						got := fmt.Sprintf("%s %s: %d %s", operation.method, operation.path, response.Code, response.Body.String())

						if slices.Contains(rule.allow, as) {
							if rule.allowedStatus != 0 {
								assert.Equal(t, rule.allowedStatus, response.Code, got)
							} else {
								assert.Less(t, response.Code, http.StatusMultipleChoices, got)
							}
							return
						}
						switch status, ok := rule.otherStatus[as]; {
						case ok:
							assert.Equal(t, status, response.Code, got)
						case as == asSignedOut:
							assert.Equal(t, http.StatusUnauthorized, response.Code, got)
						case as == asOutsider || as == asRemoved:
							// Some routes answer as if the team didn't exist. A signed-in user
							// never gets 401, which the UI could take as being signed out.
							assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, response.Code, got)
						default:
							assert.Equal(t, http.StatusForbidden, response.Code, got)
						}
						assert.False(t, changed, "a refused request must not change anything")
					})
				}
			})
		}
	})
}

// TestTeamAccess_IdsOfDifferentTeams checks routes with several IDs. The caller owns the
// first one, and the others belong to a team they are not in.
func TestTeamAccess_IdsOfDifferentTeams(t *testing.T) {
	withAccessEnv(t, func(t *testing.T, env *accessEnv) {
		f := env.createTeam(t)
		checked := map[string]bool{}
		for _, rule := range teamAccessRules {
			operation := env.operation(t, rule.operation)
			names := pathParams(operation.path)
			if len(names) < 2 || rule.own || checked[rule.operation] {
				continue
			}
			checked[rule.operation] = true
			t.Run(rule.operation, func(t *testing.T) {
				params := maps.Clone(f.params)
				params[names[0]] = env.outsiderParams[names[0]]
				before := env.data(t, f)
				response := env.send(t, asOutsider, operation, params, "", rule.requestBody(f))
				// A validation error would hide whether the IDs are checked against each other.
				assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, response.Code, response.Body.String())
				assert.Equal(t, before, env.data(t, f), "a refused request must not change anything")
			})
		}
	})
}

// TestTeamAccess_OpenPages sends the requests that the UI sends to open each page, with
// the IDs from the earlier responses. Every role must be able to open them.
func TestTeamAccess_OpenPages(t *testing.T) {
	withAccessEnv(t, func(t *testing.T, env *accessEnv) {
		for _, as := range []caller{asOwner, asMember, asGuest} {
			t.Run(string(as), func(t *testing.T) {
				f := env.createTeam(t)
				get := func(t *testing.T, operation string, params map[string]string, query string, out any) {
					t.Helper()
					response := env.send(t, as, env.operation(t, operation), params, query, nil)
					if assert.Equal(t, http.StatusOK, response.Code, "%s: %s", operation, response.Body.String()) {
						require.NoError(t, json.Unmarshal(response.Body.Bytes(), out))
					}
				}
				// A page that fails must not hide problems in the next one.
				projectID, workflowID := f.project.ID, f.project.WorkflowID
				taskID := f.params["task-id"]

				t.Run("dashboard", func(t *testing.T) {
					var teams apis.ApiPaginatedResponse[*apis.TeamMember]
					get(t, "get-user-team-members", nil, "page=0&per_page=10&sort_by=team.name&sort_order=asc", &teams)
					assert.NotEmpty(t, teams.Data)

					var info apis.TeamInfo
					get(t, "get-team-by-slug", map[string]string{"team-slug": f.team.Team.Slug}, "", &info)
					assert.Equal(t, f.members[as].ID, info.Member.ID)

					own := map[string]string{"team-member-id": info.Member.ID.String()}
					response := env.send(t, as, env.operation(t, "issue-sse-ticket"), own, "", nil)
					assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
					var notifications apis.ApiPaginatedResponse[*apis.Notification]
					get(t, "find-team-members-notifications", own, "page=0&per_page=10", &notifications)
					var unread map[string]any
					get(t, "unread-team-members-notifications-count", own, "", &unread)

					var projects apis.ApiPaginatedResponse[*apis.TaskProject]
					get(t, "task-project-list", map[string]string{"team-id": info.Team.ID.String()}, "page=0&per_page=6&sort_by=updated_at&sort_order=desc", &projects)
					if assert.Len(t, projects.Data, 1) {
						assert.Equal(t, projectID, projects.Data[0].ID)
					}
				})

				t.Run("project board", func(t *testing.T) {
					var project apis.TaskProject
					get(t, "task-project-get", map[string]string{"task-project-id": projectID.String()}, "", &project)
					require.Equal(t, workflowID, project.WorkflowID)
					require.NotNil(t, project.WorkflowID)

					var workflows []*apis.Workflow
					get(t, "workflow-list", map[string]string{"team-id": project.TeamID.String()}, "applies_to=task&ids="+project.WorkflowID.String(), &workflows)
					columns := map[uuid.UUID]bool{}
					if assert.Len(t, workflows, 1) {
						for _, status := range workflows[0].Statuses {
							columns[status.ID] = true
						}
					}
					assert.Len(t, columns, 3)

					var tasks apis.ApiPaginatedResponse[*apis.Task]
					get(t, "task-list", map[string]string{"task-project-id": project.ID.String()}, "sort_by=rank&sort_order=asc&per_page=100&q=", &tasks)
					if assert.Len(t, tasks.Data, 1) && assert.NotNil(t, tasks.Data[0].WorkflowStatusID) {
						assert.True(t, columns[*tasks.Data[0].WorkflowStatusID], "the task must be in a column of the board")
					}
				})

				t.Run("task with comments", func(t *testing.T) {
					var task apis.Task
					get(t, "task-get", map[string]string{"task-id": taskID}, "", &task)
					assert.Equal(t, taskID, task.ID.String())

					var members apis.ApiPaginatedResponse[*apis.TeamMember]
					get(t, "get-team-team-members", map[string]string{"team-id": f.team.Team.ID.String()}, "page=0&per_page=100&active=true", &members)
					assert.NotEmpty(t, members.Data)

					response := env.send(t, as, env.operation(t, "task-comment-create"), map[string]string{"task-id": taskID}, "", apis.CreateTaskCommentBody{Content: "Looks good"})
					assert.Equal(t, http.StatusOK, response.Code, response.Body.String())

					var comments []*apis.TaskComment
					get(t, "task-comment-list", map[string]string{"task-id": taskID}, "", &comments)
					assert.Len(t, comments, 2)
				})
			})
		}
	})
}
