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
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// permissionNames returns what the user may do, directly or through a role.
func permissionNames(t *testing.T, ctx context.Context, testApi *apis.TestApi, user models.User) []string {
	t.Helper()
	sources, err := testApi.App.Adapter().Rbac().ListUserPermissionsSource(ctx, user.ID, 50, 0)
	require.NoError(t, err)
	names := make([]string, 0, len(sources))
	for _, source := range sources {
		names = append(names, source.Name)
	}
	return names
}

// Removing a permission from a user changes only that user. Everyone else keeps the permission.
func TestAdminUserPermissionsDelete_OnlyThatUser(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		repository.CreateRolesAndPermissions(t, ctx, db, shared.KnownRoleNamesPermissionsMap)
		testApi := apis.SetupApi(t, ctx, db)
		rbac := testApi.App.Adapter().Rbac()
		header := adminHeader(t, testApi)
		basic, err := rbac.FindPermissionByName(ctx, shared.PermissionNameBasic)
		require.NoError(t, err)

		// Two users have the permission directly, and a third has it through a role.
		direct := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("direct@example.com")).User
		other := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("other@example.com")).User
		byRole := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("role@example.com"), core.UserWithRoles(shared.PermissionNameBasic)).User
		require.NoError(t, rbac.CreateUserPermissions(ctx, direct.ID, basic.ID))
		require.NoError(t, rbac.CreateUserPermissions(ctx, other.ID, basic.ID))

		res := testApi.TestApi.Delete("/admin/users/"+direct.ID.String()+"/permissions/"+basic.ID.String(), header)
		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())

		// Only the first user lost it.
		assert.NotContains(t, permissionNames(t, ctx, testApi, direct), shared.PermissionNameBasic)
		assert.Contains(t, permissionNames(t, ctx, testApi, other), shared.PermissionNameBasic)
		assert.Contains(t, permissionNames(t, ctx, testApi, byRole), shared.PermissionNameBasic)
	})
}

// The superuser permission has the same limits as the superuser role: an admin can't remove
// their own, and nobody can remove the super user's. Other admins can lose it.
func TestAdminUserPermissionsDelete_Superuser(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		withPermission := core.UserWithPermission(shared.PermissionNameAdmin)
		admin := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("admin@example.com"), withPermission).User
		superUser := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail(shared.SuperUserEmail), withPermission).User
		other := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("other@example.com"), withPermission).User
		header := core.CreateTokenHeader(t, testApi.App, admin.Email)
		permission, err := testApi.App.Adapter().Rbac().FindPermissionByName(ctx, shared.PermissionNameAdmin)
		require.NoError(t, err)

		tests := []struct {
			name   string
			user   models.User
			status int
			kept   bool
		}{
			{"their own is kept", admin, http.StatusBadRequest, true},
			{"the super user's is kept", superUser, http.StatusBadRequest, true},
			{"another admin's is removed", other, http.StatusNoContent, false},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				res := testApi.TestApi.Delete("/admin/users/"+tt.user.ID.String()+"/permissions/"+permission.ID.String(), header)
				assert.Equal(t, tt.status, res.Code, res.Body.String())
				names := permissionNames(t, ctx, testApi, tt.user)
				assert.Equal(t, tt.kept, len(names) == 1, names)
			})
		}
	})
}
