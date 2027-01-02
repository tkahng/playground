package apis_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/auth"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/mailer"
)

func TestApi_SignUp(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		testMailer := core.ExtractTestMailer(t, testApi.App)

		tests := []apis.ApiScenario{
			{
				Name:           "Test signup success",
				Method:         http.MethodPost,
				URL:            "/auth/signup",
				ExpectedStatus: http.StatusNoContent,
				TestAppFactory: func(t testing.TB) *apis.TestApi {
					return testApi
				},
				BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
					dto := apis.SignupInput{
						Email:    "test@example.com",
						Password: "Password123!",
					}
					data, err := json.Marshal(dto)
					if err != nil {
						t.Errorf("Error marshalling input: %v", err)
					}
					scenario.Body = strings.NewReader(string(data))
				},
				AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
					if err := app.JobManager().PollOnce(context.Background()); err != nil {
						t.Fatalf("Error polling job manager: %v", err)
					}
					// testMailer.Wg.Wait()
					var message *mailer.Message
					if len(testMailer.Messages) > 0 {
						message = testMailer.Messages[0]
					} else {
						t.Fatalf("No message found for user")
					}
					token, err := test.GetLinkParam(message.Body, "token")
					if err != nil {
						t.Fatalf("Error getting token from email: %v", err)
					}
					if token == "" {
						t.Fatalf("No token found in email. Body: %s", message.Body)
					}
				},
			},
		}
		for _, tt := range tests {
			tt.Test(t)
		}
	})
}

// signUp sends the sign-up form with a password that no other user in these tests has.
func signUp(testApi *apis.TestApi, email string) *httptest.ResponseRecorder {
	name := "Someone else"
	return testApi.TestApi.Post("/auth/signup",
		apis.SignupInput{Email: email, Name: &name, Password: "Another123!"})
}

// createKnownUsers creates a user for each kind of account that can exist before a sign-up with the
// same email, and returns their emails.
func createKnownUsers(t *testing.T, app core.App) []string {
	t.Helper()
	core.CreateUserWithOptions(t, app, core.UserWithEmail("verified@example.com"),
		core.UserWithPassword("Password123!"), core.UserWithVerifiedNow())
	core.CreateUserWithOptions(t, app,
		core.UserWithEmail("unverified@example.com"), core.UserWithPassword("Password123!"))
	core.CreateUserWithOptions(t, app,
		core.UserWithEmail("google@example.com"), core.UserWithProvider(models.ProvidersGoogle))
	return []string{"verified@example.com", "unverified@example.com", "google@example.com"}
}

// runMailJobs runs all queued mail jobs and returns the emails that they sent.
func runMailJobs(t *testing.T, app *core.BaseApp) []*mailer.Message {
	t.Helper()
	for {
		var waiting int
		require.NoError(t, app.Db().QueryRow(t.Context(),
			"SELECT count(*) FROM app.jobs WHERE kind = 'otp_email' AND status = 'pending'").Scan(&waiting))
		if waiting == 0 {
			break
		}
		require.NoError(t, app.JobManager().PollOnce(t.Context()))
	}
	return core.ExtractTestMailer(t, app).GetMessages()
}

// Sign-up gives one answer: the same status, headers and body for every valid email.
func TestSignUp_GivesOneAnswer(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		emails := createKnownUsers(t, testApi.App)

		// The answer for a new email is the one to compare with. The counters of the request limit
		// change with every request, so they are left out.
		answer := func(email string) (int, http.Header, string) {
			res := signUp(testApi, email)
			header := res.Header().Clone()
			header.Del("X-RateLimit-Remaining")
			header.Del("X-RateLimit-Reset")
			return res.Code, header, res.Body.String()
		}
		newCode, newHeader, newBody := answer("new@example.com")
		require.Equal(t, http.StatusNoContent, newCode, newBody)

		// Also an email that differs from a known one only in upper and lower case.
		for _, email := range append(emails, "VERIFIED@example.com") {
			code, header, body := answer(email)
			assert.Equal(t, newCode, code, email)
			assert.Equal(t, newHeader, header, email)
			assert.Equal(t, newBody, body, email)
		}
	})
}

// A sign-up with the email of an account changes nothing about that account, because anyone can
// send one.
func TestSignUp_KnownAccountStaysTheSame(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		emails := createKnownUsers(t, testApi.App)

		// Each user is signed in on a device.
		for _, email := range emails {
			core.CreateAccessHeaderAndRefreshToken(t, testApi.App, email)
		}

		// Everything that is saved about the users, as text: name, verification, password, sessions.
		saved := func() (rows string) {
			require.NoError(t, db.QueryRow(ctx, `
				SELECT concat(
					(SELECT json_agg(u ORDER BY u.id) FROM auth.users u),
					(SELECT json_agg(a ORDER BY a.id) FROM auth.user_accounts a),
					(SELECT json_agg(t ORDER BY t.id) FROM auth.tokens t))`).Scan(&rows))
			return rows
		}
		before := saved()
		require.Contains(t, before, "refresh_token")

		for _, email := range emails {
			signUp(testApi, email)
		}
		// The email to the owner changes nothing either.
		require.Len(t, runMailJobs(t, testApi.App), len(emails))

		assert.Equal(t, before, saved())
	})
}

// A new user gets the code that verifies the email. The owner of a known email hears that they
// already have an account, with links to sign in and to reset the password.
func TestSignUp_SendsTheRightEmail(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		emails := createKnownUsers(t, testApi.App)

		signUp(testApi, "new@example.com")
		messages := runMailJobs(t, testApi.App)
		require.Len(t, messages, 1)
		assert.Equal(t, "new@example.com", messages[0].To)
		assert.Contains(t, messages[0].Subject, "Verify your email address")

		for _, email := range emails {
			signUp(testApi, email)
			messages := runMailJobs(t, testApi.App)
			require.Len(t, messages, 1, email)
			assert.Equal(t, email, messages[0].To)
			assert.Contains(t, messages[0].Subject, "You already have an account", email)
			assert.Contains(t, messages[0].Body, testApi.Cfg.AppUrl+"/signin", email)
			assert.Contains(t, messages[0].Body, testApi.Cfg.AppUrl+"/forgot-password", email)

			// Only someone who never verified the email reads how to do that.
			assert.Equal(t, email == "unverified@example.com",
				strings.Contains(messages[0].Body, "isn't verified yet"), email)
		}
	})
}

// However often someone signs up with a known email, its owner gets one email an hour. Another
// user still gets theirs.
func TestSignUp_KnownEmailGetsOneEmailAnHour(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		createKnownUsers(t, testApi.App)

		for range 3 {
			assert.Equal(t, http.StatusNoContent, signUp(testApi, "verified@example.com").Code)
		}
		assert.Len(t, runMailJobs(t, testApi.App), 1)

		signUp(testApi, "google@example.com")
		assert.Len(t, runMailJobs(t, testApi.App), 1)
	})
}

// Two people can sign up with the same email at the same moment. Both get the same answer, and
// there is one account, with the password of the first.
func TestSignUp_AtTheSameTime(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	// A clone, because the two sign-ups need their own connections.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)

		// The first sign-up is saved only once the second is waiting for it. By then the second
		// has already looked for the email and not found it.
		second := make(chan *httptest.ResponseRecorder, 1)
		err := db.RunInTxCtx(ctx, func(txCtx context.Context) error {
			err := testApi.App.Auth().RequestSignup(txCtx,
				&auth.SignupInput{Email: "new@example.com", Password: "Password123!"})
			go func() { second <- signUp(testApi, "new@example.com") }()
			assert.True(t, testdb.WaitUntilBlocked(t, db, 1), "the second sign-up waits")
			return err
		})
		require.NoError(t, err)
		res := <-second
		assert.Equal(t, http.StatusNoContent, res.Code, res.Body.String())

		// The account belongs to the first, and the second caused the other email.
		assert.Equal(t, http.StatusOK, postSignin(testApi, "new@example.com", "Password123!").Code)
		messages := runMailJobs(t, testApi.App)
		require.Len(t, messages, 2)
		subjects := messages[0].Subject + messages[1].Subject
		assert.Contains(t, subjects, "Verify your email address")
		assert.Contains(t, subjects, "You already have an account")
	})
}
