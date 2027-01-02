package apis_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// caller is who sends a request in the access tests.
type caller string

const (
	asOwner      caller = "owner" // has billing access
	asOtherOwner caller = "owner without billing access"
	asMember     caller = "member"
	asGuest      caller = "guest"
	asOutsider   caller = "outsider" // owns a different team
	asRemoved    caller = "removed member"
	asSignedOut  caller = "signed out"

	// teammate is a member that the others act on. No test sends requests as them.
	asTeammate caller = "teammate"
)

var allCallers = []caller{asOwner, asOtherOwner, asMember, asGuest, asOutsider, asRemoved, asSignedOut}

type accessOperation struct {
	method string
	path   string
	*huma.Operation
}

// accessEnv is one app and database shared by the cases of an access test.
type accessEnv struct {
	ctx        context.Context
	db         database.Dbx
	api        *apis.TestApi
	operations map[string]accessOperation
	users      map[caller]*models.User
	tokens     map[caller]string
	// outsiderParams are the path parameters for the team that the outsider owns.
	outsiderParams map[string]string
	requests       int
}

func withAccessEnv(t *testing.T, fn func(t *testing.T, env *accessEnv)) {
	t.Helper()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		env := &accessEnv{
			ctx:        ctx,
			db:         db,
			api:        apis.SetupApi(t, ctx, db),
			operations: map[string]accessOperation{},
			users:      map[caller]*models.User{},
			tokens:     map[caller]string{},
		}
		for path, item := range env.api.TestApi.OpenAPI().Paths {
			for method, operation := range map[string]*huma.Operation{
				http.MethodGet:    item.Get,
				http.MethodPost:   item.Post,
				http.MethodPut:    item.Put,
				http.MethodPatch:  item.Patch,
				http.MethodDelete: item.Delete,
			} {
				if operation != nil {
					env.operations[operation.OperationID] = accessOperation{method: method, path: path, Operation: operation}
				}
			}
		}
		for _, c := range []caller{asOwner, asOtherOwner, asMember, asGuest, asOutsider, asRemoved, asTeammate} {
			user := core.CreateUserWithOptions(t, env.api.App, core.UserWithEmail(randomEmail()), core.UserWithVerifiedNow())
			tokens, err := env.api.App.Auth().GenerateAuthTokens(ctx, user.User.Email)
			require.NoError(t, err)
			env.users[c] = &user.User
			env.tokens[c] = tokens.Tokens.AccessToken
		}
		env.fakePayments(t)

		team := core.CreateTeamAndMemberWithOptions(t, env.api.App, env.users[asOutsider], core.TeamWithName("team-"+uuid.NewString()))
		_, taskID := env.createProject(t, &team.Member)
		env.outsiderParams = map[string]string{"team-id": team.Team.ID.String(), "task-id": taskID.String()}
		fn(t, env)
	})
}

// fakePayments lets billing requests succeed without calling the payment provider.
func (env *accessEnv) fakePayments(t testing.TB) {
	t.Helper()
	core.CreateProductsAndPrices(t, env.api.App)
	client := core.ExtractTestPaymentClient(t, env.api.App)
	client.ConfigFunc = func() *conf.StripeConfig {
		return &conf.StripeConfig{StripeAppUrl: "http://localhost"}
	}
	client.CreateCheckoutSessionFunc = func(context.Context, string, *models.Team, string, int64, *int64) (*stripe.CheckoutSession, error) {
		return &stripe.CheckoutSession{URL: "https://checkout.example/session"}, nil
	}
	client.CreatePortalConfigurationFunc = func(...*stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams) (string, error) {
		return "bpc_123", nil
	}
	client.CreateBillingPortalSessionFunc = func(string, string, string) (*stripe.BillingPortalSession, error) {
		return &stripe.BillingPortalSession{URL: "https://billing.example/session"}, nil
	}
}

func (env *accessEnv) operation(t testing.TB, id string) accessOperation {
	t.Helper()
	operation, ok := env.operations[id]
	require.True(t, ok, "operation %q is not registered", id)
	return operation
}

// send calls an operation. Path parameters without a value in params get a random UUID.
func (env *accessEnv) send(t testing.TB, as caller, operation accessOperation, params map[string]string, query string, body any) *httptest.ResponseRecorder {
	t.Helper()
	path := operation.path
	for _, name := range pathParams(path) {
		value, ok := params[name]
		if !ok {
			value = uuid.NewString()
		}
		path = strings.ReplaceAll(path, "{"+name+"}", url.PathEscape(value))
	}
	if query != "" {
		path += "?" + query
	}
	var payload bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&payload).Encode(body))
	}
	request := httptest.NewRequest(operation.method, path, &payload)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if as != asSignedOut {
		request.Header.Set("Authorization", "Bearer "+env.tokens[as])
	}
	// The app limits requests per address, so each request gets its own.
	env.requests++
	request.RemoteAddr = fmt.Sprintf("10.%d.%d.%d:1234", env.requests>>16&255, env.requests>>8&255, env.requests&255)

	response := httptest.NewRecorder()
	env.api.Router.ServeHTTP(response, request)
	return response
}

func pathParams(path string) []string {
	var names []string
	for _, segment := range strings.Split(path, "/") {
		if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
			names = append(names, strings.Trim(segment, "{}"))
		}
	}
	return names
}

// accessTeam is a team with every role, one project with a task, and something for each
// team route to act on.
type accessTeam struct {
	team     *models.TeamInfoModel
	members  map[caller]*models.TeamMember
	project  *models.TaskProject
	statuses []*models.WorkflowStatus // the columns of a workflow that no project uses
	params   map[string]string
}

func (env *accessEnv) createTeam(t testing.TB) *accessTeam {
	t.Helper()
	app := env.api.App
	team := core.CreateTeamAndMemberWithOptions(t, app, env.users[asOwner], core.TeamWithName("team-"+uuid.NewString()))
	f := &accessTeam{
		team:    team,
		members: map[caller]*models.TeamMember{asOwner: &team.Member},
	}
	for c, role := range map[caller]models.TeamMemberRole{
		asOtherOwner: models.TeamMemberRoleOwner,
		asMember:     models.TeamMemberRoleMember,
		asGuest:      models.TeamMemberRoleGuest,
		asRemoved:    models.TeamMemberRoleMember,
		asTeammate:   models.TeamMemberRoleMember,
	} {
		f.members[c] = core.CreateTeamMemberWithOptions(t, app, team.Team.ID, env.users[c].ID, core.TeamWithRole(role), core.TeamWithBilling(false))
	}

	project, taskID := env.createProject(t, f.members[asTeammate])
	f.project = project

	workflow, err := app.Adapter().Task().CreateWorkflow(env.ctx, &stores.CreateWorkflowDTO{TeamID: team.Team.ID, AppliesTo: "task", Name: "Unused"})
	require.NoError(t, err)
	for _, category := range []string{"todo", "in_progress", "done", "done"} {
		status, err := app.Adapter().Task().CreateWorkflowStatus(env.ctx, workflow.ID, &stores.CreateWorkflowStatusDTO{
			Name:     fmt.Sprintf("%s %d", category, len(f.statuses)),
			Category: category,
		})
		require.NoError(t, err)
		f.statuses = append(f.statuses, status)
	}

	email := randomEmail()
	require.NoError(t, app.TeamInvitation().CreateInvitation(env.ctx, team.Team.ID, env.users[asOwner].ID, email, models.TeamMemberRoleMember, false))
	invitation, err := app.Adapter().TeamInvitation().FindPendingInvitation(env.ctx, team.Team.ID, email)
	require.NoError(t, err)

	f.params = map[string]string{
		"team-id":            team.Team.ID.String(),
		"team-slug":          team.Team.Slug,
		"team-member-id":     f.members[asTeammate].ID.String(),
		"task-project-id":    f.project.ID.String(),
		"task-id":            taskID.String(),
		"comment-id":         env.createComment(t, taskID, f.members[asTeammate]).String(),
		"workflow-id":        workflow.ID.String(),
		"workflow-status-id": f.statuses[3].ID.String(),
		"invitation-id":      invitation.ID.String(),
		"type":               "task_completed",
	}

	remove := env.operation(t, "delete-team-member")
	response := env.send(t, asOwner, remove, map[string]string{"team-member-id": f.members[asRemoved].ID.String()}, "", nil)
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	return f
}

// createProject creates a project with one task.
func (env *accessEnv) createProject(t testing.TB, creator *models.TeamMember) (*models.TaskProject, uuid.UUID) {
	t.Helper()
	project := core.CreateProjectAndTasks(t, env.api.App, creator, core.WithTaskByCountAndStatus(1, models.TaskStatusTodo))
	tasks, err := env.api.App.Adapter().Task().LoadTaskProjectsTasks(env.ctx, project.ID)
	require.NoError(t, err)
	require.Len(t, tasks[0], 1)
	return project, tasks[0][0].ID
}

func (env *accessEnv) createComment(t testing.TB, taskID uuid.UUID, author *models.TeamMember) uuid.UUID {
	t.Helper()
	comment, err := env.api.App.Adapter().TaskComment().CreateTaskComment(env.ctx, &models.TaskComment{
		TaskID: taskID, CreatedByMemberID: author.ID, Content: "first version",
	})
	require.NoError(t, err)
	return comment.ID
}

func (env *accessEnv) createNotification(t testing.TB, recipient *models.TeamMember) uuid.UUID {
	t.Helper()
	notification, err := env.api.App.Adapter().Notification().CreateNotification(env.ctx, &models.Notification{
		Channel:      apis.TeamChannel(recipient.ID.String()),
		Payload:      []byte(`{}`),
		TeamMemberID: &recipient.ID,
		Type:         "task_completed",
		Metadata:     map[string]any{},
	})
	require.NoError(t, err)
	return notification.ID
}

// data returns everything stored for the team, to check that a request changed nothing.
func (env *accessEnv) data(t testing.TB, f *accessTeam) string {
	t.Helper()
	data, err := database.QueryOneSingleColumn[string](env.ctx, env.db, `
		with members as (select * from org.team_members where team_id = $1),
		workflows as (select * from task.workflows where team_id = $1),
		tasks as (select * from task.tasks where team_id = $1),
		rows (value) as (
			select to_jsonb(r) from org.teams r where id = $1
			union all select to_jsonb(r) from members r
			union all select to_jsonb(r) from org.team_invitations r where team_id = $1
			union all select to_jsonb(r) from task.task_projects r where team_id = $1
			union all select to_jsonb(r) from tasks r
			union all select to_jsonb(r) from task.task_comments r where task_id in (select id from tasks)
			union all select to_jsonb(r) from workflows r
			union all select to_jsonb(r) from task.workflow_statuses r where workflow_id in (select id from workflows)
			union all select to_jsonb(r) from messaging.notifications r where team_member_id in (select id from members)
			union all select to_jsonb(r) from messaging.team_notification_preferences r where team_member_id in (select id from members)
		)
		select coalesce(string_agg(value::text, E'\n' order by value::text), '') from rows`, f.team.Team.ID)
	require.NoError(t, err)
	return data
}
