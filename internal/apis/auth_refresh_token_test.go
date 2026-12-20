package apis_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

func TestApi_RefreshToken(t *testing.T) {
	// t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)

		userInfo := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword("Password123!"))

		tests := []apis.ApiScenario{
			{
				Name:           "Test refresh token success",
				Method:         http.MethodPost,
				URL:            "/auth/refresh-token",
				ExpectedStatus: http.StatusOK,
				TestAppFactory: func(t testing.TB) *apis.TestApi {
					return testApi
				},
				BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
					tokens, err := app.Auth().GenerateAuthTokens(ctx, userInfo.User.Email)
					if err != nil {
						t.Errorf("Error creating auth tokens: %v", err)
					}
					dto := apis.RefreshTokenInput{
						RefreshToken: tokens.Tokens.RefreshToken,
					}
					data, err := json.Marshal(dto)
					if err != nil {
						t.Errorf("Error marshalling input: %v", err)
					}
					scenario.Body = strings.NewReader(string(data))
				},
				AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
					var body apis.ApiOutput[*apis.ApiUserInfoTokens]
					err := json.NewDecoder(res.Body).Decode(&body)
					if err != nil {
						t.Errorf("Error decoding response: %v", err)
					}
					// tokens, err := app.Adapter().Token().GetToken(ctx, )
				},
			},
		}
		for _, tt := range tests {
			tt.Test(t)
		}
	})
}
