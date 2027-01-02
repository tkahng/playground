package apis_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

// Stripe sends its emails to the address of the customer, and after a deletion the customer is
// found by its email or name. So a change here must reach Stripe and our own customer rows.

// assertCustomer checks the email and name of a customer, in Stripe and in our copy.
func assertCustomer(t *testing.T, app *core.BaseApp, customer *models.StripeCustomer, email, name string) {
	t.Helper()
	require.NotNil(t, customer)
	inStripe := core.ExtractTestPaymentClient(t, app).GetCustomerByFunc(func(c *stripe.Customer) bool { return c.ID == customer.ID })
	require.NotNil(t, inStripe)
	assert.Equal(t, email, inStripe.Email, "email in Stripe")
	assert.Equal(t, name, inStripe.Name, "name in Stripe")
	assert.Equal(t, email, customer.Email, "our email")
	assert.Equal(t, name, stripe.StringValue(customer.Name), "our name")
}

func assertUserCustomer(t *testing.T, ctx context.Context, app *core.BaseApp, user *models.User, email, name string) {
	t.Helper()
	customer, err := app.Payment().FindCustomerByUserId(ctx, user.ID)
	require.NoError(t, err)
	assertCustomer(t, app, customer, email, name)
}

func assertTeamCustomer(t *testing.T, ctx context.Context, app *core.BaseApp, team *models.Team, email, name string) {
	t.Helper()
	customer, err := app.Payment().FindCustomerByTeamId(ctx, team.ID)
	require.NoError(t, err)
	assertCustomer(t, app, customer, email, name)
}

// countJobs returns the number of jobs that were ever queued in this test.
func countJobs(t *testing.T, ctx context.Context, db database.Dbx) int {
	t.Helper()
	var count int
	require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM app.jobs").Scan(&count))
	return count
}

// An admin gives a user a new email and name. Their own customer gets both, and so does the email
// of the team they pay for. A team whose billing someone else manages keeps its email. All of it
// works while Stripe is down, and reaches Stripe later.
func TestApi_AdminChangesUser_UpdatesCustomers(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		api := apis.SetupApi(t, ctx, db)
		app := api.App
		admin := core.CreateUserWithOptions(t, app, core.UserWithEmail("admin@example.com"), core.UserWithPermission(shared.PermissionNameAdmin))

		// The user pays for one team, and is an owner without billing access in the other.
		paid := CreateTeamAndOwner(t, app)
		user := &paid.User
		other := CreateTeamAndOwner(t, app)
		core.CreateTeamMemberWithOptions(t, app, other.Team.ID, user.ID, core.TeamWithRole(models.TeamMemberRoleOwner), core.TeamWithBilling(false))

		// The change is saved while Stripe is down, and the first attempts of the jobs fail.
		restoreStripe := stripeIsDown(t, app)
		resp := api.TestApi.Put("/admin/users/"+user.ID.String(), core.CreateTokenHeader(t, app, admin.User.Email), &apis.UserMutationInput{
			Email:           "new@example.com",
			Name:            types.Pointer("New name"),
			EmailVerifiedAt: types.Pointer(time.Now()),
		})
		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		assert.Equal(t, 2, countJobs(t, ctx, db), "one for the user and one for the team they pay for")
		runJobs(t, ctx, app)

		// Stripe is back, so the next attempts update it.
		restoreStripe()
		runJobs(t, ctx, app)
		assertUserCustomer(t, ctx, app, user, "new@example.com", "New name")
		assertTeamCustomer(t, ctx, app, &paid.Team, "new@example.com", paid.Team.Name)
		assertTeamCustomer(t, ctx, app, &other.Team, other.User.Email, other.Team.Name)
	})
}

// A user changes their own name, and later removes it. Stripe must not keep the removed name.
func TestApi_UserChangesOwnName_UpdatesCustomer(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		api := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, api.App, core.UserWithEmail("user@example.com"), core.UserWithVerifiedNow()).User
		header := core.CreateTokenHeader(t, api.App, user.Email)

		for _, name := range []*string{types.Pointer("New name"), nil} {
			resp := api.TestApi.Put("/auth/me", header, apis.UpdateMeInput{Name: name})
			require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
			runJobs(t, ctx, api.App)
			assertUserCustomer(t, ctx, api.App, &user, user.Email, stripe.StringValue(name))
		}

		// A new picture is nothing for Stripe.
		before := countJobs(t, ctx, db)
		resp := api.TestApi.Put("/auth/me", header, apis.UpdateMeInput{Image: types.Pointer("https://example.com/new.png")})
		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		assert.Equal(t, before, countJobs(t, ctx, db))
	})
}

// Someone changes their name again and again while Stripe is down. Only one job waits, so the jobs
// of other people aren't held up, and Stripe gets the last name.
func TestApi_RepeatedNameChanges_QueueOneJob(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		api := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, api.App, core.UserWithEmail("user@example.com"), core.UserWithVerifiedNow()).User
		other := core.CreateUserWithOptions(t, api.App, core.UserWithEmail("other@example.com"), core.UserWithVerifiedNow()).User
		header := core.CreateTokenHeader(t, api.App, user.Email)

		// The first job fails and waits for its next attempt. The later changes replace it.
		restoreStripe := stripeIsDown(t, api.App)
		for _, name := range []string{"First", "Second", "Third"} {
			resp := api.TestApi.Put("/auth/me", header, apis.UpdateMeInput{Name: &name})
			require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
			runJobs(t, ctx, api.App)
		}
		assert.Equal(t, 1, countJobs(t, ctx, db))

		// Another person's job is a separate one.
		resp := api.TestApi.Put("/auth/me", core.CreateTokenHeader(t, api.App, other.Email), apis.UpdateMeInput{Name: types.Pointer("Other")})
		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		assert.Equal(t, 2, countJobs(t, ctx, db))

		restoreStripe()
		runJobs(t, ctx, api.App)
		assertUserCustomer(t, ctx, api.App, &user, user.Email, "Third")
		assertUserCustomer(t, ctx, api.App, &other, other.Email, "Other")
	})
}

// Stripe refuses names over 256 characters, so a job with one would fail on every attempt. People
// get an error at once instead. Characters count, not bytes.
func TestApi_UserNameFitsInStripe(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		api := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, api.App, core.UserWithEmail("user@example.com"), core.UserWithVerifiedNow()).User
		header := core.CreateTokenHeader(t, api.App, user.Email)
		longest, tooLong := strings.Repeat("é", 256), strings.Repeat("é", 257)

		// Changing the name.
		assert.Equal(t, http.StatusNoContent, api.TestApi.Put("/auth/me", header, apis.UpdateMeInput{Name: &longest}).Code)
		assert.Equal(t, http.StatusUnprocessableEntity, api.TestApi.Put("/auth/me", header, apis.UpdateMeInput{Name: &tooLong}).Code)

		// Signing up.
		resp := api.TestApi.Post("/auth/signup", apis.SignupInput{Email: "new@example.com", Password: "Password123!", Name: &tooLong})
		assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
	})
}

// A renamed team keeps its billing email. Renaming works while Stripe is down, and the name
// reaches Stripe later.
func TestApi_RenamedTeam_UpdatesCustomer(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		api := apis.SetupApi(t, ctx, db)
		team := CreateTeamAndOwner(t, api.App)
		rename := func() {
			resp := api.TestApi.Put("/teams/"+team.Team.ID.String(), core.CreateTokenHeader(t, api.App, team.User.Email), map[string]any{"name": "New team name"})
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		}

		// The first attempt fails, and the next one works.
		restoreStripe := stripeIsDown(t, api.App)
		rename()
		runJobs(t, ctx, api.App)
		restoreStripe()
		runJobs(t, ctx, api.App)
		assertTeamCustomer(t, ctx, api.App, &team.Team, team.User.Email, "New team name")

		// Saving the same name again is nothing for Stripe.
		rename()
		assert.Equal(t, 1, countJobs(t, ctx, db))
	})
}

// Someone takes over a team's billing while their email is changed. The handover reads the old
// email, because the new one isn't saved yet. The change waits for the handover, sees that they
// now pay for the team, and corrects it.
func TestApi_EmailChangedDuringBillingHandover(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		api := apis.SetupApi(t, ctx, db)
		app := api.App
		from := CreateTeamAndOwner(t, app)
		to := CreateTeamMember(t, app, &from.Team, core.TeamWithRole(models.TeamMemberRoleOwner), core.TeamWithBilling(false))
		header := core.CreateTokenHeader(t, app, from.User.Email)

		// The email is changed near the end of the handover, before it commits.
		client := core.ExtractTestPaymentClient(t, app)
		changed := make(chan error, 1)
		client.UpdateCustomerFunc = func(_ string, params *stripe.CustomerUpdateParams) (*stripe.Customer, error) {
			assert.Equal(t, to.User.Email, *params.Email)
			go func() {
				user := to.User
				user.Email = "new@example.com"
				changed <- app.User().UpdateUser(ctx, &user)
			}()
			assert.True(t, testdb.WaitUntilBlocked(t, db, 1), "the change waits for the handover")
			return nil, nil
		}
		resp := api.TestApi.Put(fmt.Sprintf("/team-members/%s/reassign-billing-access", to.Member.ID), header)
		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		require.NoError(t, <-changed)

		// The jobs of the change send the new email.
		client.UpdateCustomerFunc = nil
		runJobs(t, ctx, app)
		assertTeamCustomer(t, ctx, app, &from.Team, "new@example.com", from.Team.Name)
	})
}
