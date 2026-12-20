package apis_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/auth"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/mailer"
)

func TestApi_RequestVerification(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		testMailer := core.ExtractTestMailer(t, testApi.App)

		tests := []apis.ApiScenario{
			{
				Name:           "Test request verification fail",
				Method:         http.MethodPost,
				URL:            "/auth/request-verification",
				ExpectedStatus: http.StatusConflict,
				TestAppFactory: func(t testing.TB) *apis.TestApi {
					return testApi
				},
				BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
					userInfo := core.CreateUserWithOptions(
						t,
						testApi.App,
						core.UserWithPassword("Password123!"),
						core.UserWithEmail("test2@example.com"),
						core.UserWithVerified(time.Now()),
					)
					header := core.CreateTokenHeader(t, testApi.App, userInfo.User.Email)
					scenario.Headers = append(scenario.Headers, header)
				},
				ExpectedContent: []string{
					"Email already verified",
				},
			},
			{
				Name:           "Test request verification success",
				Method:         http.MethodPost,
				URL:            "/auth/request-verification",
				ExpectedStatus: http.StatusNoContent,
				TestAppFactory: func(t testing.TB) *apis.TestApi {
					return testApi
				},
				BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
					userInfo := core.CreateUserWithOptions(
						t,
						testApi.App,
						core.UserWithPassword("Password123!"),
						core.UserWithEmail("test1@example.com"),
					)
					header := core.CreateTokenHeader(t, testApi.App, userInfo.User.Email)
					scenario.Headers = append(scenario.Headers, header)
				},
				AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
					if err := app.JobManager().PollOnce(context.Background()); err != nil {
						t.Fatalf("Error polling job manager: %v", err)
					}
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
					err = app.Token().CheckToken(ctx, token, models.TokenTypesVerificationToken)
					if err != nil {
						t.Fatalf("Error checking token email: %v", err)
					}
				},
			},
		}
		for _, tt := range tests {
			tt.Test(t)
		}
	})
}

func TestApi_VerifyEmail(t *testing.T) {
	t.Parallel()
	tests := []apis.ApiScenario{
		{
			Name:           "Fail: Unknown error during customer creation",
			Method:         http.MethodPost,
			URL:            "/auth/confirm-verification",
			ExpectedStatus: http.StatusInternalServerError,
			BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
				userInfo, err := app.Auth().Signup(t.Context(), &auth.SignupInput{
					Email:    "test2@example.com",
					Password: "Password123!",
				})
				if err != nil {
					t.Fatalf("Error signing up user: %v", err)
				}
				if err := app.JobManager().PollOnce(context.Background()); err != nil {
					t.Fatalf("Error polling job manager: %v", err)
				}
				testMailer := core.ExtractTestMailer(t, app)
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
				header := core.CreateTokenHeader(t, app, userInfo.User.Email)
				scenario.Headers = append(scenario.Headers, header)
				dto := apis.EmailVerificationPostInput{
					Token: token,
				}
				data, err := json.Marshal(dto)
				if err != nil {
					t.Errorf("Error marshalling input: %v", err)
				}
				scenario.Body = strings.NewReader(string(data))
				var customerStore *stores.CustomerStoreDecorator
				if m, ok := app.Adapter().Customer().(*stores.CustomerStoreDecorator); ok {
					customerStore = m
				} else {
					t.Fatal("customer store is not a CustomerStoreDecorator")
				}
				customerStore.CreateCustomerFunc = func(ctx context.Context, customer *models.StripeCustomer) (*models.StripeCustomer, error) {
					return nil, errors.New("unknown error")
				}
			},
			AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
				dbx := app.Db()
				customerCount := repository.MustCountAllCtx(t, t.Context(), repository.StripeCustomer, dbx, nil)
				user := repository.MustFindOneCtx(t, t.Context(), repository.User, dbx, nil)
				assert.Nil(t, user.EmailVerifiedAt, "EmailVerifiedAt should be nil")
				assert.Equal(t, 0, int(customerCount), "customer count should be 0")
			},
		},
		{
			Name:           "Success: confirm email verification",
			Method:         http.MethodPost,
			URL:            "/auth/confirm-verification",
			ExpectedStatus: http.StatusNoContent,
			BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
				testMailer := core.ExtractTestMailer(t, app)
				userInfo, err := app.Auth().Signup(t.Context(), &auth.SignupInput{
					Email:    "test1@example.com",
					Password: "Password123!",
				})
				if err != nil {
					t.Fatalf("Error signing up user: %v", err)
				}
				if err := app.JobManager().PollOnce(context.Background()); err != nil {
					t.Fatalf("Error polling job manager: %v", err)
				}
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
				header := core.CreateTokenHeader(t, app, userInfo.User.Email)
				scenario.Headers = append(scenario.Headers, header)
				dto := apis.EmailVerificationPostInput{
					Token: token,
				}
				data, err := json.Marshal(dto)
				if err != nil {
					t.Errorf("Error marshalling input: %v", err)
				}
				scenario.Body = strings.NewReader(string(data))
			},
			AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
				dbx := app.Db()
				customerCount := repository.MustCountAllCtx(t, t.Context(), repository.StripeCustomer, dbx, nil)
				user := repository.MustFindOneCtx(t, t.Context(), repository.User, dbx, nil)
				assert.NotNil(t, user.EmailVerifiedAt, "EmailVerifiedAt should not be nil")
				assert.True(t, user.EmailVerifiedAt.Before(time.Now()), "EmailVerifiedAt should have been before now")
				assert.Equal(t, 1, int(customerCount), "customer count should be 1")
			},
		},
	}
	for _, tt := range tests {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			testApi := apis.SetupApi(t, ctx, db)
			tt.TestAppFactory = func(t testing.TB) *apis.TestApi {
				return testApi
			}
			tt.Test(t)
		})
	}
	// })
}
func TestApi_VerifyOtp(t *testing.T) {
	t.Parallel()
	tests := []apis.ApiScenario{
		{
			Name:           "Fail: Unknown error during customer creation",
			Method:         http.MethodPost,
			URL:            "/auth/confirm-verification/otp",
			ExpectedStatus: http.StatusInternalServerError,
			BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
				userInfo, err := app.Auth().Signup(t.Context(), &auth.SignupInput{
					Email:    "test2@example.com",
					Password: "Password123!",
				})
				if err != nil {
					t.Fatalf("Error signing up user: %v", err)
				}
				if err := app.JobManager().PollOnce(context.Background()); err != nil {
					t.Fatalf("Error polling job manager: %v", err)
				}
				testMailer := core.ExtractTestMailer(t, app)
				var message *mailer.Message

				if len(testMailer.Messages) > 0 {
					message = testMailer.Messages[0]
				} else {
					t.Fatalf("No message found for user")
				}
				code, err := test.GetCodeParam(message.Body)
				if err != nil {
					t.Fatalf("Error getting code from email: %v", err)
				}
				if code == "" {
					t.Fatalf("No code found in email. Body: %s", message.Body)
				}
				header := core.CreateTokenHeader(t, app, userInfo.User.Email)
				scenario.Headers = append(scenario.Headers, header)
				dto := apis.OtpDto{
					Otp: code,
				}
				data, err := json.Marshal(dto)
				if err != nil {
					t.Errorf("Error marshalling input: %v", err)
				}
				scenario.Body = strings.NewReader(string(data))
				var customerStore *stores.CustomerStoreDecorator
				if m, ok := app.Adapter().Customer().(*stores.CustomerStoreDecorator); ok {
					customerStore = m
				} else {
					t.Fatal("customer store is not a CustomerStoreDecorator")
				}
				customerStore.CreateCustomerFunc = func(ctx context.Context, customer *models.StripeCustomer) (*models.StripeCustomer, error) {
					return nil, errors.New("unknown error")
				}
			},
			AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
				dbx := app.Db()
				customerCount := repository.MustCountAllCtx(t, t.Context(), repository.StripeCustomer, dbx, nil)
				user := repository.MustFindOneCtx(t, t.Context(), repository.User, dbx, nil)
				assert.Nil(t, user.EmailVerifiedAt, "EmailVerifiedAt should be nil")
				assert.Equal(t, 0, int(customerCount), "customer count should be 0")
			},
		},
		{
			Name:           "Success: confirm email verification",
			Method:         http.MethodPost,
			URL:            "/auth/confirm-verification/otp",
			ExpectedStatus: http.StatusNoContent,
			BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
				testMailer := core.ExtractTestMailer(t, app)
				userInfo, err := app.Auth().Signup(t.Context(), &auth.SignupInput{
					Email:    "test1@example.com",
					Password: "Password123!",
				})
				if err != nil {
					t.Fatalf("Error signing up user: %v", err)
				}
				if err := app.JobManager().PollOnce(context.Background()); err != nil {
					t.Fatalf("Error polling job manager: %v", err)
				}
				var message *mailer.Message
				if len(testMailer.Messages) > 0 {
					message = testMailer.Messages[0]
				} else {
					t.Fatalf("No message found for user")
				}
				code, err := test.GetCodeParam(message.Body)
				if err != nil {
					t.Fatalf("Error getting code from email: %v", err)
				}
				if code == "" {
					t.Fatalf("No code found in email. Body: %s", message.Body)
				}
				header := core.CreateTokenHeader(t, app, userInfo.User.Email)
				scenario.Headers = append(scenario.Headers, header)
				dto := apis.OtpDto{
					Otp: code,
				}
				data, err := json.Marshal(dto)
				if err != nil {
					t.Errorf("Error marshalling input: %v", err)
				}
				scenario.Body = strings.NewReader(string(data))
			},
			AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
				dbx := app.Db()
				customerCount := repository.MustCountAllCtx(t, t.Context(), repository.StripeCustomer, dbx, nil)
				user := repository.MustFindOneCtx(t, t.Context(), repository.User, dbx, nil)
				assert.NotNil(t, user.EmailVerifiedAt, "EmailVerifiedAt should not be nil")
				assert.True(t, user.EmailVerifiedAt.Before(time.Now()), "EmailVerifiedAt should have been before now")
				assert.Equal(t, 1, int(customerCount), "customer count should be 1")
			},
		},
	}
	for _, tt := range tests {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			testApi := apis.SetupApi(t, ctx, db)
			tt.TestAppFactory = func(t testing.TB) *apis.TestApi {
				return testApi
			}
			tt.Test(t)
		})
	}
	// })
}

// Opening a points checkout creates the customer, and doesn't need a verified email.
func TestApi_VerifyEmail_UserAlreadyHasCustomer(t *testing.T) {
	t.Parallel()
	tests := []struct {
		url  string
		body func(t *testing.T, message string) any
	}{
		{"/auth/confirm-verification", func(t *testing.T, message string) any {
			token, err := test.GetLinkParam(message, "token")
			require.NoError(t, err)
			return apis.EmailVerificationPostInput{Token: token}
		}},
		{"/auth/confirm-verification/otp", func(t *testing.T, message string) any {
			code, err := test.GetCodeParam(message)
			require.NoError(t, err)
			return apis.OtpDto{Otp: code}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				api := apis.SetupApi(t, ctx, db)
				app := api.App
				userInfo, err := app.Auth().Signup(ctx, &auth.SignupInput{Email: "points@example.com", Password: "Password123!"})
				require.NoError(t, err)
				require.NoError(t, app.JobManager().PollOnce(ctx))
				messages := core.ExtractTestMailer(t, app).Messages
				require.NotEmpty(t, messages)
				customer, err := app.Payment().CreateUserCustomer(ctx, &userInfo.User)
				require.NoError(t, err)

				resp := api.TestApi.Post(tt.url, core.CreateTokenHeader(t, app, userInfo.User.Email), tt.body(t, messages[0].Body))

				assert.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
				user, err := app.Adapter().User().FindUserByID(ctx, userInfo.User.ID)
				require.NoError(t, err)
				assert.NotNil(t, user.EmailVerifiedAt)
				found, err := app.Payment().FindCustomerByUserId(ctx, user.ID)
				require.NoError(t, err)
				assert.Equal(t, customer.ID, found.ID)
			})
		})
	}
}
