package apis

import (
	"context"

	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/contextstore"
	"github.com/tkahng/playground/internal/middleware"
	"github.com/tkahng/playground/internal/middleware/humamiddleware"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/populator"

	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/tools/mapper"
	"github.com/tkahng/playground/internal/tools/types"
	"github.com/tkahng/playground/internal/workers"
)

type TeamMember struct {
	_                struct{}       `db:"team_members" json:"-"`
	ID               uuid.UUID      `db:"id" json:"id" format:"uuid"`
	TeamID           uuid.UUID      `db:"team_id" json:"team_id" format:"uuid"`
	UserID           *uuid.UUID     `db:"user_id" json:"user_id" nullable:"true" format:"uuid"`
	Active           bool           `db:"active" json:"active"`
	Role             TeamMemberRole `db:"role" json:"role" enum:"owner,member,guest"`
	HasBillingAccess bool           `db:"has_billing_access" json:"has_billing_access"`
	LastSelectedAt   time.Time      `db:"last_selected_at" json:"last_selected_at"`
	CreatedAt        time.Time      `db:"created_at" json:"created_at"`
	UpdatedAt        time.Time      `db:"updated_at" json:"updated_at"`
	Team             *Team          `db:"team" src:"team_id" dest:"id" table:"team" json:"team,omitempty"`
	User             *ApiUser       `db:"user" src:"user_id" dest:"id" table:"users" json:"user,omitempty"`
}

func fromTeamMemberModel(member *models.TeamMember) *TeamMember {
	if member == nil {
		return nil
	}
	return &TeamMember{
		ID:               member.ID,
		TeamID:           member.TeamID,
		UserID:           member.UserID,
		Active:           member.Active,
		Role:             TeamMemberRole(member.Role),
		HasBillingAccess: member.HasBillingAccess,
		LastSelectedAt:   member.LastSelectedAt,
		CreatedAt:        member.CreatedAt,
		UpdatedAt:        member.UpdatedAt,
		Team:             fromTeamModel(member.Team),
		User:             fromUserModel(member.User),
	}
}

type TeamMemberOutput struct {
	Body *TeamMember `json:"body"`
}

type UserTeamMembersParams struct {
	PaginatedInput
	Q                string                    `query:"q"`
	SortBy           string                    `query:"sort_by,omitempty" default:"last_selected_at" required:"false" enum:"last_selected_at,team.name,team.created_at,team.updated_at,user.email,user.name,user.created_at,user.updated_at"`
	SortOrder        string                    `query:"sort_order,omitempty" default:"asc" required:"false" enum:"asc,desc"`
	Roles            []TeamMemberRole          `query:"roles,omitempty" minimum:"1" maximum:"3" enum:"owner,member,guest"`
	Active           types.OptionalParam[bool] `query:"active" required:"false"`
	HasBillingAccess types.OptionalParam[bool] `query:"has_billing_access" required:"false"`
}

func (api *Api) GetUserTeamMembersBind(humaApi huma.API) {
	huma.Register(
		humaApi,
		huma.Operation{
			OperationID: "get-user-team-members",
			Method:      http.MethodGet,
			Path:        "/team-members",
			Summary:     "get-user-team-members",
			Description: "get all team members for a user",
			Tags:        []string{"Teams", "Team Members"},
			Errors:      []int{http.StatusInternalServerError, http.StatusBadRequest},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
		},
		func(ctx context.Context, input *UserTeamMembersParams) (*ApiPaginatedOutput[*TeamMember], error) {
			info := contextstore.GetContextUserInfo(ctx)
			if info == nil {
				return nil, huma.Error401Unauthorized("unauthorized")
			}
			params := &stores.TeamMemberFilter{
				UserIds: []uuid.UUID{info.User.ID},
			}
			if input != nil {
				params.Page = input.Page
				params.PerPage = input.PerPage
				params.SortBy = input.SortBy
				params.SortOrder = input.SortOrder
				params.Active = input.Active
				params.Roles = mapper.Map(input.Roles, func(role TeamMemberRole) models.TeamMemberRole { return models.TeamMemberRole(role) })
				params.HasBillingAccess = input.HasBillingAccess
				params.Q = input.Q
			}

			members, err := api.App().Adapter().TeamMember().FindTeamMembers(ctx, params)
			if err != nil {
				return nil, err
			}
			pop := populator.New(api.app.Adapter())
			for _, r := range members {
				err := populator.PopulateTeamMember(ctx, pop, r)
				if err != nil {
					return nil, err
				}
			}
			count, err := api.App().Adapter().TeamMember().CountTeamMembers(ctx, params)
			if err != nil {
				return nil, err
			}
			othermembers := mapper.Map(members, func(m *models.TeamMember) *TeamMember {
				return fromTeamMemberModel(m)
			})
			return &ApiPaginatedOutput[*TeamMember]{
				Body: ApiPaginatedResponse[*TeamMember]{
					Data: othermembers,
					Meta: ApiGenerateMeta(&input.PaginatedInput, count),
				},
			}, nil
		},
	)
}

type FindTeamTeamMemberByIDInput struct {
	TeamID       string `path:"team-id" required:"true" format:"uuid"`
	TeamMemberID string `path:"team-member-id" required:"true" format:"uuid"`
}

func (api *Api) FindTeamMemberByIDBind(aapi huma.API) {
	huma.Register(
		aapi,
		huma.Operation{
			OperationID: "find-team-team-member-by-id",
			Method:      http.MethodGet,
			Path:        "/teams/{team-id}/team-members/{team-member-id}",
			Summary:     "find-team-team-member-by-id",
			Description: "find team team member by id",
			Tags:        []string{"Team Members"},
			Errors:      []int{http.StatusInternalServerError, http.StatusBadRequest},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
			),
		},
		func(ctx context.Context, input *FindTeamTeamMemberByIDInput) (*ApiOutput[*TeamMember], error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error404NotFound("team not found")
			}

			member := contextstore.GetContextTeamMember(ctx)
			if member == nil {
				return nil, huma.Error404NotFound("team member not found")
			}
			// A member of another team is reported as missing.
			if member.TeamID != teamInfo.Team.ID {
				return nil, huma.Error404NotFound("team member not found")
			}
			member.Team = &teamInfo.Team
			if member.UserID != nil {
				user, err := api.App().Adapter().User().FindUserByID(ctx, *member.UserID)
				if err != nil {
					return nil, err
				}
				if user != nil {
					member.User = user
				}
			}

			teamMember := fromTeamMemberModel(member)
			return &ApiOutput[*TeamMember]{
				Body: teamMember,
			}, nil
		},
	)
}

type FindTeamTeamMembersInput struct {
	PaginatedInput
	SortParams
	Roles  []TeamMemberRole          `query:"roles,omitempty" required:"false" minimum:"1" maximum:"100" enum:"owner,member,guest"`
	Q      string                    `query:"q,omitempty" required:"false"`
	TeamID string                    `path:"team-id" required:"true" format:"uuid"`
	Active types.OptionalParam[bool] `query:"active,omitempty" required:"false"`
}

func (api *Api) FindTeamTeamMembersBind(humaApi huma.API) {
	huma.Register(
		humaApi,
		huma.Operation{
			OperationID: "get-team-team-members",
			Method:      http.MethodGet,
			Path:        "/teams/{team-id}/members",
			Summary:     "get-team-team-members",
			Description: "get members of a team by team team ID",
			Tags:        []string{"Teams", "Team Members"},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Errors: []int{http.StatusInternalServerError, http.StatusBadRequest},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
			),
		},
		func(ctx context.Context, input *FindTeamTeamMembersInput) (*ApiPaginatedOutput[*TeamMember], error) {
			team := contextstore.GetContextTeam(ctx)
			if team == nil {
				return nil, huma.Error404NotFound("team not found")
			}
			teamID := team.ID
			filter := &stores.TeamMemberFilter{}
			filter.Page = input.Page
			filter.PerPage = input.PerPage
			filter.Active = input.Active
			filter.SortBy = input.SortBy
			filter.SortOrder = input.SortOrder
			filter.TeamIds = []uuid.UUID{teamID}
			filter.Q = input.Q
			filter.Roles = mapper.Map(input.Roles, func(role TeamMemberRole) models.TeamMemberRole {
				return models.TeamMemberRole(role)
			})
			members, err := api.App().Adapter().TeamMember().FindTeamMembers(ctx, filter)
			if err != nil {
				return nil, err
			}
			if len(members) > 0 {
				userIds := make([]uuid.UUID, len(members))
				for idx, member := range members {
					if member == nil {
						continue
					}
					member.Team = team
					if member.UserID == nil {
						continue
					}
					userIds[idx] = *member.UserID
				}
				users, err := api.App().Adapter().User().LoadUsersByUserIds(ctx, userIds...)
				if err != nil {
					return nil, err
				}
				for idx := range userIds {
					member := members[idx]
					if member == nil {
						continue
					}
					user := users[idx]
					if user == nil {
						continue
					}
					member.User = user
				}
			}
			count, err := api.App().Adapter().TeamMember().CountTeamMembers(ctx, filter)
			if err != nil {
				return nil, err
			}
			return &ApiPaginatedOutput[*TeamMember]{
				Body: ApiPaginatedResponse[*TeamMember]{
					Data: mapper.Map(members, fromTeamMemberModel),
					Meta: ApiGenerateMeta(&input.PaginatedInput, count),
				},
			}, nil
		},
	)
}

type UpdateTeamMemberDto struct {
	Role TeamMemberRole `json:"role" enum:"owner,member,guest"`
}
type UpdateTeamsTeamMemberInput struct {
	TeamMemberID string `path:"team-member-id" required:"true" format:"uuid"`
	Body         UpdateTeamMemberDto
}

func (api *Api) UpdateTeamMemberBind(humaApi huma.API) {
	huma.Register(
		humaApi,
		huma.Operation{
			OperationID: "update-team-member",
			Method:      http.MethodPut,
			Path:        "/team-members/{team-member-id}",
			Summary:     "update-team-member",
			Description: "update a team member",
			Tags:        []string{"Team Members"},
			Errors:      []int{http.StatusInternalServerError, http.StatusBadRequest, http.StatusConflict},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
				middleware.RequireTeamPermission(api.App(), shared.TeamPermissionMembersManage),
			),
		},
		func(ctx context.Context, input *UpdateTeamsTeamMemberInput) (*struct{}, error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error401Unauthorized("no team info")
			}
			memberId, err := uuid.Parse(input.TeamMemberID)
			if err != nil {
				return nil, err
			}
			// find the member to be updated
			member, err := api.App().Adapter().TeamMember().FindTeamMember(ctx, &stores.TeamMemberFilter{
				Ids: []uuid.UUID{memberId},
			})
			if err != nil {
				return nil, err
			}
			if member == nil {
				return nil, huma.Error404NotFound("team member not found")
			}
			// check if the member can be deleted
			//
			if !member.Active { // already deleted
				return nil, huma.Error400BadRequest("cannot update inactive user.")
			}
			role := models.TeamMemberRole(input.Body.Role)
			// update member
			txErr := api.App().Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
				if role != models.TeamMemberRoleOwner {
					if err := api.App().Team().EnsureMemberIsNotBillingOwner(txCtx, member.ID); err != nil {
						return err
					}
				}
				return api.App().Adapter().TeamMember().UpdateActiveTeamMember(txCtx, member.ID, map[string]any{
					models.TeamMemberTable.Role: role,
				})
			})
			if txErr != nil {
				return nil, txErr
			}
			return nil, nil
		},
	)
}

type DeactivateTeamMemberInput struct {
	TeamMemberID string `path:"team-member-id" required:"true" format:"uuid"`
}

func (api *Api) DeactivateTeamMemberBind(humaApi huma.API) {
	huma.Register(
		humaApi,
		huma.Operation{
			OperationID: "delete-team-member",
			Method:      http.MethodDelete,
			Path:        "/team-members/{team-member-id}",
			Summary:     "delete-team-member",
			Description: "delete a team member",
			Tags:        []string{"Team Members"},
			Errors:      []int{http.StatusInternalServerError, http.StatusBadRequest, http.StatusConflict},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
				middleware.RequireTeamPermission(api.App(), shared.TeamPermissionMembersManage),
			),
		},
		func(ctx context.Context, input *DeactivateTeamMemberInput) (*struct{}, error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error401Unauthorized("no team info")
			}
			memberId, err := uuid.Parse(input.TeamMemberID)
			if err != nil {
				return nil, err
			}
			// find the member to be updated
			member, err := api.App().Adapter().TeamMember().FindTeamMember(ctx, &stores.TeamMemberFilter{
				Ids: []uuid.UUID{memberId},
				Active: types.OptionalParam[bool]{
					Value: true, IsSet: true,
				},
			})
			if err != nil {
				return nil, err
			}
			if member == nil {
				return nil, huma.Error404NotFound("team member not found")
			}
			// update member
			txErr := api.App().Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
				if err := api.App().Team().EnsureMemberIsNotBillingOwner(txCtx, member.ID); err != nil {
					return err
				}
				err := api.App().Adapter().TeamMember().UpdateActiveTeamMember(txCtx, member.ID, map[string]any{
					models.TeamMemberTable.Active: false,
					models.TeamMemberTable.UserID: nil,
				})
				if err != nil {
					return err
				}
				return api.App().JobService().EnqueueTeamSeatsJob(txCtx, &workers.TeamSeatsJobArgs{TeamID: member.TeamID})
			})
			if txErr != nil {
				return nil, txErr
			}
			return nil, nil
		},
	)
}

type LeaveTeamInput struct {
	TeamID string `path:"team-id" required:"true" format:"uuid"`
}

func (api *Api) LeaveTeam(humaApi huma.API) {
	huma.Register(
		humaApi,
		huma.Operation{
			OperationID: "leave-team",
			Method:      http.MethodDelete,
			Path:        "/team/{team-id}/leave",
			Summary:     "leave-team",
			Description: "leave a team",
			Tags:        []string{"Team"},
			Errors:      []int{http.StatusInternalServerError, http.StatusBadRequest, http.StatusConflict},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
			),
		},
		func(ctx context.Context, input *LeaveTeamInput) (*struct{}, error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error401Unauthorized("no team info")
			}
			// update member
			txErr := api.App().Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
				if err := api.App().Team().EnsureMemberIsNotBillingOwner(txCtx, teamInfo.Member.ID); err != nil {
					return err
				}
				err := api.App().Adapter().TeamMember().UpdateActiveTeamMember(txCtx, teamInfo.Member.ID, map[string]any{
					models.TeamMemberTable.Active: false,
					models.TeamMemberTable.UserID: nil,
				})
				if err != nil {
					return err
				}
				return api.App().JobService().EnqueueTeamSeatsJob(txCtx, &workers.TeamSeatsJobArgs{TeamID: teamInfo.Member.TeamID})
			})
			if txErr != nil {
				return nil, txErr
			}
			return nil, nil
		},
	)
}

func (api *Api) ReassignBillingAccess(humaApi huma.API) {
	huma.Register(
		humaApi,
		huma.Operation{
			OperationID: "reassign-billing-access",
			Method:      http.MethodPut,
			Path:        "/team-members/{team-member-id}/reassign-billing-access",
			Summary:     "reassign-billing-access",
			Description: "reassign billing access to a user. only owners with billing access can do this to other owners. the owner performing this action will lose billing access.",
			Tags:        []string{"Team"},
			Errors:      []int{http.StatusInternalServerError, http.StatusUnauthorized, http.StatusBadRequest, http.StatusConflict},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
				middleware.RequireTeamPermission(api.App(), shared.TeamPermissionBillingManage),
				middleware.RequireTeamMemberBillingAccessMiddleware(),
			),
		},
		func(ctx context.Context, input *struct {
			TeamMemberID string `path:"team-member-id" required:"true" format:"uuid"`
		}) (*struct{}, error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error403Forbidden("team info not found. you are not a member of the team related to this request")
			}
			memberToAssign := contextstore.GetContextTeamMember(ctx)
			if memberToAssign == nil {
				return nil, huma.Error400BadRequest("member to assign not found")
			}
			// update member
			txErr := api.App().Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
				ids := []uuid.UUID{teamInfo.Member.ID, memberToAssign.ID}
				if err := api.App().Adapter().TeamMember().LockTeamMembers(txCtx, ids...); err != nil {
					return err
				}
				members, err := api.App().Adapter().TeamMember().LoadTeamMembersByIds(txCtx, ids...)
				if err != nil {
					return err
				}
				current, next := members[0], members[1]
				if current == nil || !current.Active || !current.HasBillingAccess {
					return huma.Error409Conflict("You no longer manage billing for this team.")
				}
				if next == nil {
					return huma.Error400BadRequest("member to assign not found")
				}
				// must be owner role
				if next.Role != models.TeamMemberRoleOwner {
					return huma.Error400BadRequest("member to assign is not an owner")
				}
				// must not have billing access
				if next.HasBillingAccess {
					return huma.Error403Forbidden("member to assign already has billing access")
				}
				// must be active
				if !next.Active {
					return huma.Error400BadRequest("member to assign is not active")
				}
				// must have userId
				if next.UserID == nil {
					return huma.Error400BadRequest("member to assign does not have a user ID")
				}
				err = api.App().Adapter().TeamMember().UpdateActiveTeamMember(txCtx, current.ID, map[string]any{
					models.TeamMemberTable.HasBillingAccess: false,
				})
				if err != nil {
					return err
				}
				err = api.App().Adapter().TeamMember().UpdateActiveTeamMember(txCtx, next.ID, map[string]any{
					models.TeamMemberTable.HasBillingAccess: true,
				})
				if err != nil {
					return err
				}
				return api.App().Payment().RefreshCustomerBillingAccess(txCtx, teamInfo.Team.ID)
			})
			if txErr != nil {
				return nil, txErr
			}
			return nil, nil
		},
	)
}
