package apis_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/auth"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

// stripeIsDown makes creating and updating a Stripe customer fail until the returned function is
// called.
func stripeIsDown(t *testing.T, app *core.BaseApp) (restore func()) {
	t.Helper()
	client := core.ExtractTestPaymentClient(t, app)
	client.CreateCustomerFunc = func(string, *string, *map[string]string) (*stripe.Customer, error) {
		return nil, errors.New("stripe is down")
	}
	client.UpdateCustomerFunc = func(string, *stripe.CustomerUpdateParams) (*stripe.Customer, error) {
		return nil, errors.New("stripe is down")
	}
	return func() { client.CreateCustomerFunc, client.UpdateCustomerFunc = nil, nil }
}

// runJobs runs every waiting job once, also those that wait for their next attempt.
func runJobs(t *testing.T, ctx context.Context, app *core.BaseApp) {
	t.Helper()
	waiting, err := database.Exec(ctx, app.Db(), "UPDATE app.jobs SET run_after = now() - interval '1 second' WHERE status = 'pending'")
	require.NoError(t, err)
	// One poll runs one job. A job that fails waits again, so it isn't picked twice.
	for range waiting {
		require.NoError(t, app.JobManager().PollOnce(ctx))
	}
}

// Someone who becomes verified gets a customer from a job. So becoming verified works while
// Stripe is down, and the customer follows once Stripe is back.
func TestApi_VerifiedUserGetsCustomerFromJob(t *testing.T) {
	t.Parallel()
	const email = "new@example.com"
	signup := func(t *testing.T, ctx context.Context, app *core.BaseApp, verified bool) {
		t.Helper()
		_, err := app.Auth().Signup(ctx, &auth.SignupInput{Email: email, Password: "Password123!", Verified: verified})
		require.NoError(t, err)
	}
	oauthSignin := func(t *testing.T, ctx context.Context, app *core.BaseApp) {
		t.Helper()
		_, err := apis.OAuth2Signin(ctx, app, &auth.OAuth2SigninInput{
			Email:             email,
			EmailVerifiedAt:   types.Pointer(time.Now()),
			Provider:          models.ProvidersGoogle,
			ProviderAccountID: "google-id",
		})
		require.NoError(t, err)
	}
	adminHeader := func(t *testing.T, app *core.BaseApp) string {
		t.Helper()
		// Not verified, so that the admin has no customer of their own.
		admin := core.CreateUserWithOptions(t, app, core.UserWithEmail("admin@example.com"), core.UserWithPermission(shared.PermissionNameAdmin))
		return core.CreateTokenHeader(t, app, admin.User.Email)
	}
	tests := []struct {
		name   string
		verify func(t *testing.T, ctx context.Context, api *apis.TestApi)
	}{
		{"link in the email", func(t *testing.T, ctx context.Context, api *apis.TestApi) {
			signup(t, ctx, api.App, false)
			runJobs(t, ctx, api.App)
			token, err := test.GetLinkParam(core.ExtractTestMailer(t, api.App).Messages[0].Body, "token")
			require.NoError(t, err)
			resp := api.TestApi.Post("/auth/confirm-verification", apis.EmailVerificationPostInput{Token: token})
			require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		}},
		{"code in the email", func(t *testing.T, ctx context.Context, api *apis.TestApi) {
			signup(t, ctx, api.App, false)
			runJobs(t, ctx, api.App)
			code, err := test.GetCodeParam(core.ExtractTestMailer(t, api.App).Messages[0].Body)
			require.NoError(t, err)
			resp := api.TestApi.Post("/auth/confirm-verification/otp", core.CreateTokenHeader(t, api.App, email), apis.OtpDto{Otp: code})
			require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		}},
		{"first sign-in with Google", func(t *testing.T, ctx context.Context, api *apis.TestApi) {
			oauthSignin(t, ctx, api.App)
		}},
		{"sign-in with Google on an unverified account", func(t *testing.T, ctx context.Context, api *apis.TestApi) {
			signup(t, ctx, api.App, false)
			oauthSignin(t, ctx, api.App)
		}},
		{"admin marks the user as verified", func(t *testing.T, ctx context.Context, api *apis.TestApi) {
			signup(t, ctx, api.App, false)
			user, err := api.App.Adapter().User().GetUserInfo(ctx, email)
			require.NoError(t, err)
			resp := api.TestApi.Put("/admin/users/"+user.User.ID.String(), adminHeader(t, api.App), &apis.UserMutationInput{
				Email:           email,
				EmailVerifiedAt: types.Pointer(time.Now()),
			})
			require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		}},
		{"created as verified, by an admin or a command", func(t *testing.T, ctx context.Context, api *apis.TestApi) {
			signup(t, ctx, api.App, true)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				api := apis.SetupApi(t, ctx, db)
				restoreStripe := stripeIsDown(t, api.App)

				// Becoming verified works, and the first attempts of the job fail.
				tt.verify(t, ctx, api)
				runJobs(t, ctx, api.App)
				user, err := api.App.Adapter().User().GetUserInfo(ctx, email)
				require.NoError(t, err)
				assert.NotNil(t, user.User.EmailVerifiedAt)
				assert.Zero(t, repository.MustCountAllCtx(t, ctx, repository.StripeCustomer, db, nil))

				// Stripe is back, so the next attempt creates the customer.
				restoreStripe()
				runJobs(t, ctx, api.App)
				customer, err := api.App.Payment().FindCustomerByUserId(ctx, user.User.ID)
				require.NoError(t, err)
				require.NotNil(t, customer)
				assert.Equal(t, email, customer.Email)
			})
		})
	}
}

// Stripe is only told about a new email or name. A user who was verified before needs no job when
// an admin saves them with the same ones.
func TestApi_SavingVerifiedUserQueuesNoCustomer(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		api := apis.SetupApi(t, ctx, db)
		admin := core.CreateUserWithOptions(t, api.App, core.UserWithEmail("admin@example.com"), core.UserWithPermission(shared.PermissionNameAdmin))
		user := core.CreateUserWithOptions(t, api.App, core.UserWithEmail("user@example.com"), core.UserWithVerifiedNow())

		resp := api.TestApi.Put("/admin/users/"+user.User.ID.String(), core.CreateTokenHeader(t, api.App, admin.User.Email), &apis.UserMutationInput{
			Email:           user.User.Email,
			Name:            user.User.Name,
			Image:           types.Pointer("https://example.com/new.png"),
			EmailVerifiedAt: types.Pointer(time.Now()),
		})

		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		var jobs int
		require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM app.jobs").Scan(&jobs))
		assert.Zero(t, jobs)
	})
}

// A team can be created while Stripe is down. Its customer comes from a job, one for the team
// that was saved and none for the attempts that lost the race for the slug.
func TestApi_NewTeamGetsOneCustomerFromJob(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		api := apis.SetupApi(t, ctx, db)
		owner := core.CreateUserWithOptions(t, api.App, core.UserWithEmail("owner@example.com"), core.UserWithVerifiedNow())
		client := core.ExtractTestPaymentClient(t, api.App)
		client.Customers = nil
		restoreStripe := stripeIsDown(t, api.App)
		raceTeamInserts(t, ctx, db, "teams_slug_key", 2)

		// The first two attempts lose the race, the third saves the team.
		resp := api.TestApi.Post("/teams", core.CreateTokenHeader(t, api.App, owner.User.Email), &apis.CreateTeamInput{Name: "My team"})
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		team := repository.MustFindOneCtx(t, ctx, repository.Team, db, nil)
		runJobs(t, ctx, api.App)
		assert.Empty(t, client.Customers)

		// Stripe is back.
		restoreStripe()
		runJobs(t, ctx, api.App)
		require.Len(t, client.Customers, 1)
		customer, err := api.App.Payment().FindCustomerByTeamId(ctx, team.ID)
		require.NoError(t, err)
		require.NotNil(t, customer)
		assert.Equal(t, client.Customers[0].ID, customer.ID)
		assert.Equal(t, owner.User.Email, customer.Email)
	})
}

// teamWithoutCustomer is a new team whose job hasn't run yet.
func teamWithoutCustomer(t *testing.T, ctx context.Context, app *core.BaseApp) (teamID uuid.UUID, header string) {
	t.Helper()
	owner := core.CreateUserWithOptions(t, app, core.UserWithEmail("owner@example.com"), core.UserWithVerifiedNow())
	team, err := app.Team().CreateTeamWithOwner(ctx, "My team", owner.User.ID)
	require.NoError(t, err)
	return team.Team.ID, core.CreateTokenHeader(t, app, owner.User.Email)
}

// The plan page works before the team has a customer: there is no plan, and choosing one
// creates the customer.
func TestApi_TeamBillingBeforeTheCustomerExists(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		api := apis.SetupApi(t, ctx, db)
		core.CreateProductsAndPrices(t, api.App)
		teamID, header := teamWithoutCustomer(t, ctx, api.App)
		client := core.ExtractTestPaymentClient(t, api.App)
		var checkoutCustomer string
		client.CreateCheckoutSessionFunc = func(_ context.Context, customerID string, _ *models.Team, _ string, _ int64, _ *int64) (*stripe.CheckoutSession, error) {
			checkoutCustomer = customerID
			return &stripe.CheckoutSession{URL: "https://checkout.example/session"}, nil
		}

		// No plan, and looking creates nothing.
		resp := api.TestApi.Get(fmt.Sprintf("/teams/%s/subscriptions/active", teamID), header)
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		assert.Equal(t, "null", string(resp.Body.Bytes()[:4]))
		customer, err := api.App.Payment().FindCustomerByTeamId(ctx, teamID)
		require.NoError(t, err)
		assert.Nil(t, customer)

		// Choosing a plan opens the checkout for the customer it just created.
		resp = api.TestApi.Post(fmt.Sprintf("/teams/%s/subscriptions/checkout-session", teamID), header, apis.StripePaymentPayload{PriceID: services.ProMonthlyPrice.ID})
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		customer, err = api.App.Payment().FindCustomerByTeamId(ctx, teamID)
		require.NoError(t, err)
		require.NotNil(t, customer)
		assert.Equal(t, customer.ID, checkoutCustomer)
	})
}

// People have to verify their email before they can buy points.
func TestApi_PointsCheckoutNeedsVerifiedEmail(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		api := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, api.App, core.UserWithEmail("user@example.com"))

		resp := api.TestApi.Post("/ledger/points/checkout", core.CreateTokenHeader(t, api.App, user.User.Email), apis.PointsCheckoutInput{PriceID: services.PointsPrice100.ID})

		assert.Equal(t, http.StatusUnauthorized, resp.Code)
		assert.Contains(t, resp.Body.String(), "email not verified")
		assert.Zero(t, repository.MustCountAllCtx(t, ctx, repository.StripeCustomer, db, nil))
	})
}

// Two calls at the same moment, such as a checkout and the job, share one customer. The
// second one waits instead of creating another or failing.
func TestPayment_TwoCallsAtOnceShareOneCustomer(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		api := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, api.App, core.UserWithEmail("user@example.com"))

		// Stripe answers slowly, so both calls look for a customer before either has one.
		var created atomic.Int32
		core.ExtractTestPaymentClient(t, api.App).CreateCustomerFunc = func(email string, _ *string, _ *map[string]string) (*stripe.Customer, error) {
			time.Sleep(200 * time.Millisecond)
			return &stripe.Customer{ID: fmt.Sprintf("cus_%d", created.Add(1)), Email: email}, nil
		}

		var wg sync.WaitGroup
		customers := make([]*models.StripeCustomer, 2)
		errs := make([]error, 2)
		for i := range 2 {
			wg.Go(func() {
				customers[i], errs[i] = api.App.Payment().FindOrCreateUserCustomer(ctx, &user.User)
			})
		}
		wg.Wait()

		require.NoError(t, errors.Join(errs...))
		assert.Equal(t, customers[0].ID, customers[1].ID)
		assert.Equal(t, int32(1), created.Load(), "customers created in Stripe")
	})
}
