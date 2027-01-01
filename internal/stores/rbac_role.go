package stores

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
)

type DbRbacStoreInterface interface { // size=16 (0x10)
	AssignUserRoles(ctx context.Context, userId uuid.UUID, roleNames ...string) error
	CountNotUserPermissionSource(ctx context.Context, userId uuid.UUID) (int64, error)
	CountPermissions(ctx context.Context, filter *PermissionFilter) (int64, error)
	CountRoles(ctx context.Context, filter *RoleListFilter) (int64, error)
	CountUserPermissionSource(ctx context.Context, userId uuid.UUID) (int64, error)
	CreatePermission(ctx context.Context, name string, description *string) (*models.Permission, error)
	CreateProductPermissions(ctx context.Context, productId string, permissionIds ...uuid.UUID) error
	CreateProductRoles(ctx context.Context, productId string, roleIds ...uuid.UUID) error
	CreateRole(ctx context.Context, role *CreateRoleDto) (*models.Role, error)
	CreateRolePermissions(ctx context.Context, roleId uuid.UUID, permissionIds ...uuid.UUID) error
	CreateUserPermissions(ctx context.Context, userId uuid.UUID, permissionIds ...uuid.UUID) error
	CreateUserRoles(ctx context.Context, userId uuid.UUID, roleIds ...uuid.UUID) error
	DeletePermission(ctx context.Context, id uuid.UUID) error
	DeleteProductRoles(ctx context.Context, productId string, roleIds ...uuid.UUID) error
	DeleteProductPermissions(ctx context.Context, productId string, permissionIds ...uuid.UUID) error
	DeleteRole(ctx context.Context, id uuid.UUID) error
	DeleteRolePermissions(ctx context.Context, roleId uuid.UUID, permissionIds ...uuid.UUID) error
	// DeleteUserPermission removes a permission that the user has directly, and not through a role.
	DeleteUserPermission(ctx context.Context, userId uuid.UUID, permissionId uuid.UUID) error
	DeleteUserRole(ctx context.Context, userId uuid.UUID, roleId uuid.UUID) error
	EnsureRoleAndPermissions(ctx context.Context, roleName string, permissionNames ...string) error
	FindOrCreatePermission(ctx context.Context, permissionName string) (*models.Permission, error)
	FindOrCreateRole(ctx context.Context, roleName string) (*models.Role, error)
	FindPermission(ctx context.Context, filter *PermissionFilter) (*models.Permission, error)
	FindPermissionById(ctx context.Context, id uuid.UUID) (*models.Permission, error)
	FindPermissionByName(ctx context.Context, name string) (*models.Permission, error)
	FindPermissionsByIds(ctx context.Context, params []uuid.UUID) ([]*models.Permission, error)
	FindRoleById(ctx context.Context, id uuid.UUID) (*models.Role, error)
	FindRoleByName(ctx context.Context, name string) (*models.Role, error)
	FindRolesByIds(ctx context.Context, params []uuid.UUID) ([]*models.Role, error)
	GetUserRoles(ctx context.Context, userIds ...uuid.UUID) ([][]*models.Role, error)
	HasTeamRolePermission(ctx context.Context, role models.TeamMemberRole, permissionName string) (bool, error)
	ListPermissions(ctx context.Context, input *PermissionFilter) ([]*models.Permission, error)
	ListRoles(ctx context.Context, input *RoleListFilter) ([]*models.Role, error)
	ListUserNotPermissionsSource(ctx context.Context, userId uuid.UUID, limit int64, offset int64) ([]*models.PermissionSource, error)
	ListUserPermissionsSource(ctx context.Context, userId uuid.UUID, limit int64, offset int64) ([]*models.PermissionSource, error)
	LoadProductPermissions(ctx context.Context, productIds ...string) ([][]*models.Permission, error)
	LoadRolePermissions(ctx context.Context, roleIds ...uuid.UUID) ([][]*models.Permission, error)
	UpdatePermission(ctx context.Context, id uuid.UUID, roledto *UpdatePermissionDto) error
	UpdateRole(ctx context.Context, id uuid.UUID, roledto *UpdateRoleDto) error
	CreateRolesAndPermissions(ctx context.Context, rolePermissionsMap map[string][]string) error
	SyncTeamRolePermissions(ctx context.Context, rolePermissionsMap map[string][]string) error
}

var _ DbRbacStoreInterface = (*DbRbacStore)(nil)

type DbRbacStore struct {
	db database.Dbx
}

func NewDbRBACStore(db database.Dbx) *DbRbacStore {
	return &DbRbacStore{
		db: db,
	}
}

type RoleListFilter struct {
	PaginatedInput
	SortParams
	Q         string      `query:"q,omitempty" required:"false"`
	Ids       []uuid.UUID `query:"ids,omitempty" required:"false" minimum:"1" maximum:"100" format:"uuid"`
	Names     []string    `query:"names,omitempty" required:"false" minimum:"1" maximum:"100"`
	UserId    uuid.UUID   `query:"user_id,omitempty" required:"false" format:"uuid"`
	Reverse   bool        `query:"reverse,omitempty" required:"false" doc:"When true, it will return the roles that do not match the filter criteria" enum:"user,product"`
	ProductId string      `query:"product_id,omitempty" required:"false"`
	Expand    []string    `query:"expand,omitempty" required:"false" minimum:"1" maximum:"100" enum:"users,permissions"`
}

func (p *DbRbacStore) WithTx(tx database.Dbx) *DbRbacStore {
	return &DbRbacStore{
		db: tx,
	}
}

func (p *DbRbacStore) HasTeamRolePermission(ctx context.Context, role models.TeamMemberRole, permissionName string) (bool, error) {
	query := `
		select exists (
			select 1
			from org.team_role_permissions trp
			where trp.role = $1
			  and trp.permission_name = $2
		)
	`
	return database.QueryOneSingleColumn[bool](ctx, p.db, query, role, permissionName)
}

func (s *DbRbacStore) FindRolesByIds(ctx context.Context, params []uuid.UUID) ([]*models.Role, error) {
	if len(params) == 0 {
		return nil, nil
	}
	newIds := make([]string, len(params))
	for i, id := range params {
		newIds[i] = id.String()
	}
	return repository.Role.Get(
		ctx,
		s.db,
		&map[string]any{
			models.RoleTable.ID: map[string]any{
				"_in": newIds,
			},
		},
		&map[string]string{
			models.RoleTable.Name: "asc",
		},
		nil,
		nil,
	)
}
func (a *DbRbacStore) FindRoleById(ctx context.Context, id uuid.UUID) (*models.Role, error) {
	return repository.Role.GetOne(ctx, a.db, &map[string]any{
		models.RoleTable.ID: map[string]any{
			"_eq": id,
		},
	})
}

func (a *DbRbacStore) FindRoleByName(ctx context.Context, name string) (*models.Role, error) {
	return repository.Role.GetOne(
		ctx,
		a.db,
		&map[string]any{
			models.RoleTable.Name: map[string]any{
				"_eq": name,
			},
		},
	)
}

type CreateRoleDto struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
}

func (p *DbRbacStore) CreateRole(ctx context.Context, role *CreateRoleDto) (*models.Role, error) {
	if role == nil {
		return nil, fmt.Errorf("role is nil")
	}
	data, err := repository.Role.PostOne(ctx, p.db, &models.Role{
		Name:        role.Name,
		Description: role.Description,
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

type UpdateRoleDto struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
}

func (p *DbRbacStore) UpdateRole(ctx context.Context, id uuid.UUID, roledto *UpdateRoleDto) error {
	role, err := repository.Role.GetOne(
		ctx,
		p.db,
		&map[string]any{
			models.RoleTable.ID: map[string]any{
				"_eq": id,
			},
		},
	)
	if err != nil {
		return err
	}
	if role == nil {
		return nil
	}
	role.Name = roledto.Name
	role.Description = roledto.Description
	_, err = repository.Role.PutOne(ctx, p.db, role)
	if err != nil {
		return err
	}
	return nil
}

func (p *DbRbacStore) DeleteRole(ctx context.Context, id uuid.UUID) error {
	_, err := repository.Role.Delete(
		ctx,
		p.db,
		&map[string]any{
			models.RoleTable.ID: map[string]any{
				"_eq": id,
			},
		},
	)
	if err != nil {
		return err
	}
	return nil
}

func (p *DbRbacStore) FindOrCreateRole(ctx context.Context, roleName string) (*models.Role, error) {
	role, err := repository.Role.GetOne(
		ctx,
		p.db,
		&map[string]any{
			models.RoleTable.Name: map[string]any{
				"_eq": roleName,
			},
		},
	)
	if err != nil {
		return nil, err
	}
	if role == nil {
		role, err = p.CreateRole(ctx, &CreateRoleDto{Name: roleName})
		if err != nil {
			return nil, err
		}
	}
	return role, nil
}

func (p *DbRbacStore) EnsureRoleAndPermissions(ctx context.Context, roleName string, permissionNames ...string) error {
	// find superuser role
	role, err := p.FindOrCreateRole(ctx, roleName)
	if err != nil {
		return err
	}
	existingPermissionIds, err := p.FindRolePermissionIds(ctx, role.ID)
	if err != nil {
		return err
	}
	for _, permissionName := range permissionNames {
		perm, err := p.FindOrCreatePermission(ctx, permissionName)
		if err != nil {
			slog.ErrorContext(ctx, "error finding or creating permission", "name", permissionName, "error", err)
			continue
		}
		if perm == nil {
			continue
		}
		if slices.Contains(existingPermissionIds, perm.ID) {
			continue
		}
		err = p.CreateRolePermissions(ctx, role.ID, perm.ID)
		if _, conflict := database.IsConflict(err); err != nil && !conflict {
			slog.ErrorContext(
				ctx,
				"error creating role permission",
				slog.Any("error", err),
				slog.String("role", role.Name),
				slog.String("permission", perm.Name),
				slog.String("role_id", role.ID.String()),
				slog.String("permission_id", perm.ID.String()),
			)
		}
	}
	return nil
}

func (p *DbRbacStore) CountRoles(ctx context.Context, filter *RoleListFilter) (int64, error) {
	q := squirrel.Select("COUNT(auth.roles.*)").From("auth.roles")

	q = p.filter(q, filter)

	data, err := database.QueryWithBuilder[database.CountOutput](ctx, p.db, q.PlaceholderFormat(squirrel.Dollar))
	if err != nil {
		return 0, err
	}
	if len(data) == 0 {
		return 0, nil
	}

	return data[0].Count, nil
}
func (p *DbRbacStore) ListRoles(ctx context.Context, input *RoleListFilter) ([]*models.Role, error) {
	q := squirrel.Select("auth.roles.*").From("auth.roles")

	q = p.filter(q, input)
	q = queryPagination(q, input)
	if input.SortOrder != "" && slices.Contains(repository.RoleBuilder.FieldNames(), input.SortBy) {
		q = q.OrderBy("auth.roles." + input.SortBy + " " + strings.ToUpper(input.SortOrder))
	}
	data, err := database.QueryWithBuilder[*models.Role](ctx, p.db, q.PlaceholderFormat(squirrel.Dollar))
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (p *DbRbacStore) filter(q squirrel.SelectBuilder, filter *RoleListFilter) squirrel.SelectBuilder {
	var sq = q
	if filter == nil {
		return sq
	}
	if filter.Q != "" {
		sq = sq.Where(
			squirrel.Or{
				squirrel.ILike{"auth.roles.name": "%" + filter.Q + "%"},
				squirrel.ILike{"auth.roles.description": "%" + filter.Q + "%"},
			})
	}
	if len(filter.Names) > 0 {
		sq = sq.Where(
			squirrel.Eq{
				"auth.roles.name": filter.Names,
			},
		)
	}
	if len(filter.Ids) > 0 {
		sq = sq.Where(
			squirrel.Eq{
				"auth.roles.id": filter.Ids,
			},
		)
	}
	if filter.UserId != uuid.Nil {
		if filter.Reverse {
			sq = sq.LeftJoin("auth.user_roles"+" on "+"auth.roles.id"+" = "+"auth.user_roles"+"."+"role_id"+" and "+"auth.user_roles"+"."+"user_id"+" = ?", filter.UserId)
			sq = sq.Where("auth.user_roles.role_id is null")
		} else {
			sq = sq.Join("auth.user_roles on auth.roles.id = auth.user_roles.role_id").Where(squirrel.Eq{"auth.user_roles.user_id": filter.UserId})
		}
	}
	return sq
}

func (p *DbRbacStore) CreateRolesAndPermissions(ctx context.Context, rolePermissionsMap map[string][]string) error {
	for roleName, permissionNames := range rolePermissionsMap {
		role, err := p.FindOrCreateRole(ctx, roleName)
		if err != nil {
			return err
		}
		for _, permissionName := range permissionNames {
			permission, err := p.FindOrCreatePermission(ctx, permissionName)
			if err != nil {
				return err
			}
			err = p.CreateRolePermissions(ctx, role.ID, permission.ID)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// SyncTeamRolePermissions gives each role in the map exactly those permissions: it adds what is
// missing and removes the rest. Roles that are not in the map keep what they have.
func (p *DbRbacStore) SyncTeamRolePermissions(ctx context.Context, rolePermissionsMap map[string][]string) error {
	return p.db.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// Roles and permissions in order, so that two servers that start together can't deadlock each other.
		for _, role := range slices.Sorted(maps.Keys(rolePermissionsMap)) {
			permissionNames := rolePermissionsMap[role]
			_, err := database.Exec(
				txCtx,
				p.db,
				`
					delete from org.team_role_permissions
					where role = $1::org.team_member_role and permission_name <> all(coalesce($2::text[], '{}'))
				`,
				role,
				permissionNames,
			)
			if err != nil {
				return err
			}
			_, err = database.Exec(
				txCtx,
				p.db,
				`
					insert into org.team_role_permissions (role, permission_name)
					select $1::org.team_member_role, name from unnest($2::text[]) as name
					order by name
					on conflict do nothing
				`,
				role,
				permissionNames,
			)
			if err != nil {
				return err
			}
		}
		return nil
	})
}
