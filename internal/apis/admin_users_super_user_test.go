package apis_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

// Only the super user can save the super user's profile. Everyone else gets an error, and nothing changes.
func TestAdminUsersUpdate_SuperUser(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		otherAdmin := adminHeader(t, testApi)
		superUser := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail(shared.SuperUserEmail), core.UserWithName("Super"), core.UserWithPermission(shared.PermissionNameAdmin))
		superHeader := core.CreateTokenHeader(t, testApi.App, shared.SuperUserEmail)

		// Another admin is refused, whether the change is to the address or only to the name.
		for _, input := range []apis.UserMutationInput{
			{Email: "changed@example.com", Name: types.Pointer("Changed")},
			{Email: shared.SuperUserEmail, Name: types.Pointer("Changed")},
		} {
			res := putUser(testApi, otherAdmin, superUser.User.ID, input)
			assert.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
		}

		// Nothing was saved.
		saved, err := testApi.App.Adapter().User().FindUserByID(ctx, superUser.User.ID)
		require.NoError(t, err)
		assert.Equal(t, shared.SuperUserEmail, saved.Email)
		assert.Equal(t, "Super", *saved.Name)

		// The super user can still save their own profile.
		res := putUser(testApi, superHeader, superUser.User.ID, apis.UserMutationInput{Email: shared.SuperUserEmail, Name: types.Pointer("New name")})
		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
		saved, err = testApi.App.Adapter().User().FindUserByID(ctx, superUser.User.ID)
		require.NoError(t, err)
		assert.Equal(t, "New name", *saved.Name)
	})
}
