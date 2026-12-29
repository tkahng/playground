package stores_test

import (
	"context"

	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/testdb"

	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
)

func TestListRoles(t *testing.T) {
	t.Parallel()
	// _ = logger.GetDefaultLogger()
	testdb.WithTx(t, func(ctx context.Context, tx database.Dbx) {
		// Create test roles and permissions
		rbacstore := stores.NewDbRBACStore(tx)
		repository.CreateRolesAndPermissions(t, ctx, tx, shared.KnownRoleNamesPermissionsMap)
		type args struct {
			input *stores.RoleListFilter
		}
		tests := []struct {
			name      string
			args      args
			wantCount int
			wantErr   bool
		}{
			{
				name: "Test List Roles with names superuser or basic",
				args: args{
					input: &stores.RoleListFilter{
						Names: []string{
							shared.PermissionNameBasic,
							shared.PermissionNameAdmin,
						},
						PaginatedInput: stores.PaginatedInput{
							Page:    0,
							PerPage: 10,
						},
					},
				},
				wantCount: 2,
				wantErr:   false,
			},
			{
				name: "Test List Roles with names superuser",
				args: args{
					input: &stores.RoleListFilter{
						Names: []string{
							shared.PermissionNameAdmin,
						},
						PaginatedInput: stores.PaginatedInput{
							Page:    0,
							PerPage: 10,
						},
					},
				},
				wantCount: 1,
				wantErr:   false,
			},
			{
				name: "Test List Roles all",
				args: args{
					input: &stores.RoleListFilter{
						PaginatedInput: stores.PaginatedInput{
							Page:    0,
							PerPage: 10,
						},
					},
				},
				wantCount: 4,
				wantErr:   false,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got, err := rbacstore.ListRoles(ctx, tt.args.input)
				if (err != nil) != tt.wantErr {
					t.Errorf("ListRoles() error = %v, wantErr %v", err, tt.wantErr)
					return
				}
				if !reflect.DeepEqual(len(got), tt.wantCount) {
					t.Errorf("ListRoles() = %v, want %v", len(got), tt.wantCount)
				}
			})
		}
	})
}

func TestCountRoles(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, tx database.Dbx) {
		rbacstore := stores.NewDbRBACStore(tx)
		err := rbacstore.EnsureRoleAndPermissions(
			ctx,
			shared.PermissionNameAdmin,
			shared.PermissionNameAdmin,
			shared.PermissionNameBasic,
		)

		if err != nil {
			t.Fatalf("failed to ensure role and permissions: %v", err)
		}
		err = rbacstore.EnsureRoleAndPermissions(
			ctx,
			shared.PermissionNameBasic,
			shared.PermissionNameBasic,
		)
		if err != nil {
			t.Fatalf("failed to ensure role and permissions: %v", err)
		}
		tests := []struct {
			name    string
			filter  *stores.RoleListFilter
			want    int64
			wantErr bool
		}{
			{
				name: "Count all roles",
				filter: &stores.RoleListFilter{
					Names: []string{
						shared.PermissionNameAdmin,
						shared.PermissionNameBasic,
					},
				},
				want:    2,
				wantErr: false,
			},
			{
				name: "Count filtered roles",
				filter: &stores.RoleListFilter{
					Names: []string{
						shared.PermissionNameAdmin,
					},
				},
				want:    1,
				wantErr: false,
			},
			{
				name:    "Count with nil filter",
				filter:  nil,
				want:    2,
				wantErr: false,
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				store := stores.NewDbRBACStore(tx)
				got, err := store.CountRoles(ctx, tt.filter)
				if (err != nil) != tt.wantErr {
					t.Errorf("CountRoles() error = %v, wantErr %v", err, tt.wantErr)
					return
				}
				if got != tt.want {
					t.Errorf("CountRoles() = %v, want %v", got, tt.want)
				}
			})
		}
	})
}

func TestLoadRolePermissions(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, dbxx database.Dbx) {
		rbacStore := stores.NewDbRBACStore(dbxx)
		err := rbacStore.EnsureRoleAndPermissions(ctx, "basic", "basic")
		if err != nil {
			t.Fatalf("failed to ensure role and permissions: %v", err)
		}
		role, err := rbacStore.FindOrCreateRole(ctx, "basic")
		if err != nil {
			t.Fatalf("failed to find or create role: %v", err)
		}
		type args struct {
			ctx     context.Context
			roleIds []uuid.UUID
		}
		tests := []struct {
			name    string
			args    args
			want    [][]*models.Permission
			wantErr bool
		}{
			{
				name: "basic role",
				args: args{
					ctx:     ctx,
					roleIds: []uuid.UUID{role.ID},
				},
				want: [][]*models.Permission{
					{
						{
							Name: "basic",
						},
					},
				},
				wantErr: false,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got, err := rbacStore.LoadRolePermissions(tt.args.ctx, tt.args.roleIds...)
				if (err != nil) != tt.wantErr {
					t.Errorf("LoadRolePermissions() error = %v, wantErr %v", err, tt.wantErr)
					return
				}
				if !reflect.DeepEqual(got[0][0].Name, tt.want[0][0].Name) {
					t.Errorf("LoadRolePermissions() = %v, want %v", got[0][0].Name, tt.want[0][0].Name)
				}
			})
		}
	})
}

func TestFindOrCreateRole(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, dbxx database.Dbx) {
		rbacStore := stores.NewDbRBACStore(dbxx)
		type args struct {
			ctx      context.Context
			roleName string
		}
		tests := []struct {
			name    string
			args    args
			want    string
			wantErr bool
		}{
			{
				name: "create new role",
				args: args{
					ctx: ctx,

					roleName: "test_role",
				},
				want:    "test_role",
				wantErr: false,
			},
			{
				name: "find existing role",
				args: args{
					ctx: ctx,

					roleName: "test_role",
				},
				want:    "test_role",
				wantErr: false,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got, err := rbacStore.FindOrCreateRole(tt.args.ctx, tt.args.roleName)
				if (err != nil) != tt.wantErr {
					t.Errorf("FindOrCreateRole() error = %v, wantErr %v", err, tt.wantErr)
					return
				}
				if got.Name != tt.want {
					t.Errorf("FindOrCreateRole() = %v, want %v", got.Name, tt.want)
				}
			})
		}
	})
}
func TestCreateRole(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, dbxx database.Dbx) {
		rbacStore := stores.NewDbRBACStore(dbxx)
		type args struct {
			ctx  context.Context
			role *stores.CreateRoleDto
		}
		tests := []struct {
			name    string
			args    args
			want    string
			wantErr bool
		}{
			{
				name: "create role with name only",
				args: args{
					ctx: ctx,
					role: &stores.CreateRoleDto{
						Name: "test_role",
					},
				},
				want:    "test_role",
				wantErr: false,
			},
			{
				name: "create role with description",
				args: args{
					ctx: ctx,

					role: &stores.CreateRoleDto{
						Name:        "test_role_2",
						Description: new(string),
					},
				},
				want:    "test_role_2",
				wantErr: false,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got, err := rbacStore.CreateRole(tt.args.ctx, tt.args.role)
				if (err != nil) != tt.wantErr {
					t.Errorf("CreateRole() error = %v, wantErr %v", err, tt.wantErr)
					return
				}
				if got.Name != tt.want {
					t.Errorf("CreateRole() = %v, want %v", got.Name, tt.want)
				}
			})
		}
	})
}

func TestUpdateRole(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, dbxx database.Dbx) {
		// Create initial role to update
		rbacStore := stores.NewDbRBACStore(dbxx)
		role, err := rbacStore.CreateRole(ctx, &stores.CreateRoleDto{
			Name: "initial_role",
		})
		if err != nil {
			t.Fatalf("failed to create initial role: %v", err)
		}

		description := "updated description"

		type args struct {
			ctx     context.Context
			id      uuid.UUID
			roledto *stores.UpdateRoleDto
		}
		tests := []struct {
			name    string
			args    args
			wantErr bool
		}{
			{
				name: "update existing role",
				args: args{
					ctx: ctx,

					id: role.ID,
					roledto: &stores.UpdateRoleDto{
						Name:        "updated_role",
						Description: &description,
					},
				},
				wantErr: false,
			},
			{
				name: "update non-existent role",
				args: args{
					ctx: ctx,

					id: uuid.New(),
					roledto: &stores.UpdateRoleDto{
						Name: "test_role",
					},
				},
				wantErr: false,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				err := rbacStore.UpdateRole(tt.args.ctx, tt.args.id, tt.args.roledto)
				if (err != nil) != tt.wantErr {
					t.Errorf("UpdateRole() error = %v, wantErr %v", err, tt.wantErr)
					return
				}

				if tt.name == "update existing role" {
					// Verify the update
					updatedRole, err := repository.Role.GetOne(ctx,
						dbxx,
						&map[string]any{
							"id": map[string]any{
								"_eq": tt.args.id.String(),
							},
						})
					if err != nil {
						t.Errorf("Failed to get updated role: %v", err)
						return
					}
					if updatedRole.Name != tt.args.roledto.Name {
						t.Errorf("Role name = %v, want %v", updatedRole.Name, tt.args.roledto.Name)
					}
					if *updatedRole.Description != *tt.args.roledto.Description {
						t.Errorf("Role description = %v, want %v", *updatedRole.Description, *tt.args.roledto.Description)
					}
				}
			})
		}
	})
}

func TestDeleteRole(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, dbxx database.Dbx) {
		// Create a role to delete
		rbacStore := stores.NewDbRBACStore(dbxx)
		role, err := rbacStore.CreateRole(ctx, &stores.CreateRoleDto{
			Name: "role_to_delete",
		})
		if err != nil {
			t.Fatalf("failed to create test role: %v", err)
		}

		type args struct {
			ctx context.Context
			id  uuid.UUID
		}
		tests := []struct {
			name    string
			args    args
			wantErr bool
		}{
			{
				name: "delete existing role",
				args: args{
					ctx: ctx,

					id: role.ID,
				},
				wantErr: false,
			},
			{
				name: "delete non-existent role",
				args: args{
					ctx: ctx,

					id: uuid.New(),
				},
				wantErr: false,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				err := rbacStore.DeleteRole(tt.args.ctx, tt.args.id)
				if (err != nil) != tt.wantErr {
					t.Errorf("DeleteRole() error = %v, wantErr %v", err, tt.wantErr)
				}

				if tt.name == "delete existing role" {
					// Verify the role was deleted
					deletedRole, err := repository.Role.GetOne(ctx,
						dbxx,
						&map[string]any{
							"id": map[string]any{
								"_eq": tt.args.id.String(),
							},
						})
					if err != nil {
						t.Errorf("Failed to check deleted role: %v", err)
						return
					}
					if deletedRole != nil {
						t.Errorf("Role still exists after deletion")
					}
				}
			})
		}
	})
}

func TestDeletePermission(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, dbxx database.Dbx) {
		rbacStore := stores.NewDbRBACStore(dbxx)
		// Create a permission to delete
		permission, err := rbacStore.CreatePermission(ctx, "permission_to_delete", nil)
		if err != nil {
			t.Fatalf("failed to create test permission: %v", err)
		}

		type args struct {
			ctx context.Context
			id  uuid.UUID
		}
		tests := []struct {
			name    string
			args    args
			wantErr bool
		}{
			{
				name: "delete existing permission",
				args: args{
					ctx: ctx,

					id: permission.ID,
				},
				wantErr: false,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				err := rbacStore.DeletePermission(tt.args.ctx, tt.args.id)
				if (err != nil) != tt.wantErr {
					t.Errorf("DeletePermission() error = %v, wantErr %v", err, tt.wantErr)
				}

				if tt.name == "delete existing permission" {
					// Verify the permission was deleted
					deletedPermission, err := repository.Permission.GetOne(ctx,
						dbxx,
						&map[string]any{
							"id": map[string]any{
								"_eq": tt.args.id.String(),
							},
						})
					if err != nil {
						t.Errorf("Failed to check deleted permission: %v", err)
						return
					}
					if deletedPermission != nil {
						t.Errorf("Permission still exists after deletion")
					}
				}
			})
		}
	})
}

func TestDeleteUserRole(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)
		role, err := adapter.Rbac().CreateRole(ctx, &stores.CreateRoleDto{Name: "shared_role"})
		require.NoError(t, err)
		first := stores.CreateUser(adapter, ctx, "first@example.com")
		second := stores.CreateUser(adapter, ctx, "second@example.com")
		require.NoError(t, adapter.Rbac().CreateUserRoles(ctx, first.ID, role.ID))
		require.NoError(t, adapter.Rbac().CreateUserRoles(ctx, second.ID, role.ID))

		require.NoError(t, adapter.Rbac().DeleteUserRole(ctx, first.ID, role.ID))

		roles, err := adapter.Rbac().GetUserRoles(ctx, first.ID, second.ID)
		require.NoError(t, err)
		assert.Empty(t, roles[0])
		require.Len(t, roles[1], 1)
		assert.Equal(t, role.ID, roles[1][0].ID)

		assert.NoError(t, adapter.Rbac().DeleteUserRole(ctx, first.ID, role.ID), "removing it again is not an error")
	})
}

// The team role permissions in the code decide what each role may do. One that is taken out of
// the code must also leave the database at the next start, or the role would keep it.
func TestSyncTeamRolePermissions(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		store := stores.NewDbRBACStore(db)

		// saved returns the permissions a role has in the database.
		saved := func(role models.TeamMemberRole) []string {
			names, err := database.QueryManySingleColumn[string](ctx, db,
				"select permission_name from org.team_role_permissions where role = $1", role)
			require.NoError(t, err)
			return names
		}

		// The first start adds everything.
		require.NoError(t, store.SyncTeamRolePermissions(ctx, map[string][]string{
			"owner":  {"tasks.create", "tasks.delete"},
			"member": {"tasks.create", "tasks.delete"},
			"guest":  {"tasks.create"},
		}))

		// The next version gives members one permission less and one more, gives guests none, and
		// doesn't mention owners.
		require.NoError(t, store.SyncTeamRolePermissions(ctx, map[string][]string{
			"member": {"tasks.create", "tasks.edit"},
			"guest":  nil,
		}))

		// Only the roles in the list change.
		assert.ElementsMatch(t, []string{"tasks.create", "tasks.edit"}, saved(models.TeamMemberRoleMember))
		assert.Empty(t, saved(models.TeamMemberRoleGuest))
		assert.ElementsMatch(t, []string{"tasks.create", "tasks.delete"}, saved(models.TeamMemberRoleOwner))
	})
}

// If a change can't be saved, every role keeps the permissions it had. A role must not lose
// some of them without getting the new ones.
func TestSyncTeamRolePermissions_ChangesAllOrNothing(t *testing.T) {
	t.Parallel()
	// Not WithTx: its transaction would hide a change that was saved on its own.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		store := stores.NewDbRBACStore(db)
		require.NoError(t, store.SyncTeamRolePermissions(ctx, map[string][]string{"member": {"tasks.create"}}))

		// The new permission is refused, after the old one was removed.
		testdb.FailInserts(t, db, "org.team_role_permissions")
		require.Error(t, store.SyncTeamRolePermissions(ctx, map[string][]string{"member": {"tasks.edit"}}))

		// The old one is still there.
		allowed, err := store.HasTeamRolePermission(ctx, models.TeamMemberRoleMember, "tasks.create")
		require.NoError(t, err)
		assert.True(t, allowed)
	})
}
