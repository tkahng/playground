package apis

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	humasse "github.com/danielgtaylor/huma/v2/sse"
	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/contextstore"
	"github.com/tkahng/playground/internal/middleware"
	"github.com/tkahng/playground/internal/middleware/humamiddleware"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/notification"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/tools/mapper"
	"github.com/tkahng/playground/internal/tools/sse"
)

func TeamChannel(teamMemberId string) string {
	return "team_member_id:" + teamMemberId
}

type TeamMemberSseInput struct {
	TeamMemberID string `path:"team-member-id"`
	Ticket       string `query:"ticket"`
}

type IssueSSETicketResponse struct {
	Body struct {
		Ticket string `json:"ticket"`
	}
}

func (api *Api) IssueSSETicketBind(humapi huma.API) {
	huma.Register(
		humapi,
		huma.Operation{
			OperationID: "issue-sse-ticket",
			Method:      http.MethodPost,
			Path:        "/team-members/{team-member-id}/sse/ticket",
			Summary:     "issue-sse-ticket",
			Description: "Issue a short-lived (60 s) ticket for SSE authentication",
			Tags:        []string{"Team Members"},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
				middleware.MemberIDBelongsToUser(),
			),
			Errors: []int{http.StatusUnauthorized},
		},
		func(ctx context.Context, input *struct {
			TeamMemberID string `path:"team-member-id" required:"true" format:"uuid"`
		}) (*IssueSSETicketResponse, error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error401Unauthorized("unauthorized")
			}
			userInfo := contextstore.GetContextUserInfo(ctx)
			if userInfo == nil {
				return nil, huma.Error401Unauthorized("unauthorized")
			}
			t := api.App().SseTickets().Issue(userInfo.User.ID, teamInfo.Member.ID)
			resp := &IssueSSETicketResponse{}
			resp.Body.Ticket = t
			return resp, nil
		},
	)
}

const teamNotificationStreamOperation = "team-members-sse-team-member-notifications"

func (api *Api) TeamMembersSseEventsBind(humapi huma.API) {
	handler := sse.ServeSSE(
		func(ctx context.Context, f func(any) error, input *TeamMemberSseInput) sse.Client {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			return sse.NewClient(TeamChannel(teamInfo.Member.ID.String()), f, slog.Default(), func() any {
				return &PingMessage{
					Message: "ping",
				}
			})
		},
		func(ctx context.Context, cf context.CancelFunc, c sse.Client) {
			api.app.SseManager().RegisterClient(ctx, cf, c)
		},
		func(c sse.Client) {
			api.app.SseManager().UnregisterClient(c)
		},
		30*time.Second,
	)
	humasse.Register(
		humapi,
		huma.Operation{
			OperationID: teamNotificationStreamOperation,
			Method:      http.MethodGet,
			Path:        "/team-members/{team-member-id}/sse",
			Summary:     "team-members-sse-team-member-notifications",
			Description: "team-members-sse-team-member-notifications",
			Tags:        []string{"Team Members"},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
				middleware.MemberIDBelongsToUser(),
			),

			Errors: []int{http.StatusInternalServerError, http.StatusBadRequest},
		},
		map[string]any{
			"task_completed":         &notification.NotificationPayload[notification.TaskCompletedNotificationData]{},
			"task_due_today":         &notification.NotificationPayload[notification.TaskDueTodayNotificationData]{},
			"task_overdue":           &notification.NotificationPayload[notification.TaskOverdueNotificationData]{},
			"task_status_changed":    &notification.NotificationPayload[notification.TaskStatusChangedNotificationData]{},
			"project_status_changed": &notification.NotificationPayload[notification.ProjectStatusChangedNotificationData]{},
			"new_team_member":        &notification.NotificationPayload[notification.NewTeamMemberNotificationData]{},
			"assigned_to_task":       &notification.NotificationPayload[notification.AssignedToTaskNotificationData]{},
			"task_comment_created":   &notification.NotificationPayload[notification.TaskCommentCreatedNotificationData]{},
			"task_comment_mention":   &notification.NotificationPayload[notification.TaskCommentMentionNotificationData]{},
			"ping":                   &PingMessage{},
		},
		handler,
	)
}

type PingMessage struct {
	Message string `json:"message"`
}

func (PingMessage) Kind() string {
	return "ping"
}

type TeamMembersNotificationsInput struct {
	PaginatedInput
	SortParams
	TeamMemberID string `path:"team-member-id" required:"true" format:"uuid"`
}

type Notification struct {
	_            struct{}       `db:"notifications" json:"-"`
	ID           uuid.UUID      `db:"id,pk" json:"id"`
	CreatedAt    time.Time      `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time      `db:"updated_at" json:"updated_at"`
	ReadAt       *time.Time     `db:"read_at" json:"read_at,omitempty"`
	Channel      string         `db:"channel" json:"channel"`
	Payload      string         `db:"payload" json:"payload"`
	UserID       *uuid.UUID     `db:"user_id" json:"user_id,omitempty"`
	TeamMemberID *uuid.UUID     `db:"team_member_id" json:"team_member_id,omitempty"`
	TeamID       *uuid.UUID     `db:"team_id" json:"team_id,omitempty"`
	Metadata     map[string]any `db:"metadata" json:"metadata"`
	Type         string         `db:"type" json:"type"`
	User         *ApiUser       `db:"user" src:"user_id" dest:"id" table:"users" json:"user,omitempty"`
	TeamMember   *TeamMember    `db:"team_member" src:"team_member_id" dest:"id" table:"team_members" json:"team_member,omitempty"`
	Team         *Team          `db:"team" src:"team_id" dest:"id" table:"teams" json:"team,omitempty"`
}

func fromModelNotification(notification *models.Notification) *Notification {
	return &Notification{
		ID:           notification.ID,
		CreatedAt:    notification.CreatedAt,
		UpdatedAt:    notification.UpdatedAt,
		ReadAt:       notification.ReadAt,
		Channel:      notification.Channel,
		UserID:       notification.UserID,
		Payload:      string(notification.Payload),
		TeamMemberID: notification.TeamMemberID,
		TeamID:       notification.TeamID,
		Metadata:     notification.Metadata,
		Type:         notification.Type,
		User:         fromUserModel(notification.User),
		TeamMember:   fromTeamMemberModel(notification.TeamMember),
		Team:         fromTeamModel(notification.Team),
	}
}
func (api *Api) FindTeamMembersNotificationsBind(aapi huma.API) {
	huma.Register(
		aapi,
		huma.Operation{
			OperationID: "find-team-members-notifications",
			Method:      http.MethodGet,
			Path:        "/team-members/{team-member-id}/notifications",
			Summary:     "find-team-members-notifications",
			Description: "find team members notifications",
			Tags:        []string{"Team Members"},
			Errors:      []int{http.StatusInternalServerError, http.StatusBadRequest},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
				middleware.MemberIDBelongsToUser(),
			),
		},
		func(ctx context.Context, input *TeamMembersNotificationsInput) (*ApiPaginatedOutput[*Notification], error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error401Unauthorized("no team info")
			}
			filter := &stores.NotificationFilter{
				TeamMemberIds: []uuid.UUID{
					teamInfo.Member.ID,
				},
			}
			filter.Page = input.Page
			filter.PerPage = input.PerPage
			filter.SortBy = input.SortBy
			filter.SortOrder = input.SortOrder
			notifications, err := api.App().Adapter().Notification().FindNotifications(ctx, filter)
			if err != nil {
				return nil, err
			}
			count, err := api.App().Adapter().Notification().CountNotification(ctx, filter)
			if err != nil {
				return nil, err
			}
			return &ApiPaginatedOutput[*Notification]{
				Body: ApiPaginatedResponse[*Notification]{
					Meta: ApiGenerateMeta(&input.PaginatedInput, count),
					Data: mapper.Map(notifications, fromModelNotification),
				},
			}, nil
		},
	)
}

type ReadTeamMembersNotificationsInput struct {
	NotificationID string `path:"notification-id" required:"true" format:"uuid"`
	TeamMemberID   string `path:"team-member-id" required:"true" format:"uuid"`
}

func (api *Api) ReadTeamMembersNotificationsBind(aapi huma.API) {
	huma.Register(
		aapi,
		huma.Operation{
			OperationID: "read-team-members-notifications",
			Method:      http.MethodPost,
			Path:        "/team-members/{team-member-id}/notifications/{notification-id}/read",
			Summary:     "read-team-members-notifications",
			Description: "read team members notifications",
			Tags:        []string{"Team Members"},
			Errors:      []int{http.StatusInternalServerError, http.StatusBadRequest},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
				middleware.MemberIDBelongsToUser(),
			),
		},
		func(ctx context.Context, input *ReadTeamMembersNotificationsInput) (*struct{}, error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error401Unauthorized("unauthorized")
			}
			notificationID, err := uuid.Parse(input.NotificationID)
			if err != nil {
				return nil, err
			}
			notification, err := api.App().Adapter().Notification().FindNotification(ctx, &stores.NotificationFilter{
				Ids: []uuid.UUID{
					notificationID,
				},
				TeamMemberIds: []uuid.UUID{
					teamInfo.Member.ID,
				},
			})
			if err != nil {
				return nil, err
			}
			// A notification of someone else is reported as missing.
			if notification == nil {
				return nil, apierrors.NotFound("notification not found")
			}
			now := time.Now()
			notification.ReadAt = &now
			err = api.App().Adapter().Notification().UpdateNotification(ctx, notification)
			if err != nil {
				return nil, err
			}

			return nil, nil
		},
	)
}

type UnreadCountResponse struct {
	Body struct {
		Count int64 `json:"count"`
	}
}

func (api *Api) UnreadNotificationsCountBind(aapi huma.API) {
	huma.Register(
		aapi,
		huma.Operation{
			OperationID: "unread-team-members-notifications-count",
			Method:      http.MethodGet,
			Path:        "/team-members/{team-member-id}/notifications/unread-count",
			Summary:     "unread-team-members-notifications-count",
			Description: "count of unread notifications for a team member",
			Tags:        []string{"Team Members"},
			Errors:      []int{http.StatusInternalServerError, http.StatusBadRequest},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
				middleware.MemberIDBelongsToUser(),
			),
		},
		func(ctx context.Context, input *struct {
			TeamMemberID string `path:"team-member-id" required:"true" format:"uuid"`
		}) (*UnreadCountResponse, error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error401Unauthorized("no team info")
			}
			count, err := api.App().Adapter().Notification().CountNotification(ctx, &stores.NotificationFilter{
				TeamMemberIds: []uuid.UUID{teamInfo.Member.ID},
				Unread:        true,
			})
			if err != nil {
				return nil, err
			}
			resp := &UnreadCountResponse{}
			resp.Body.Count = count
			return resp, nil
		},
	)
}

func (api *Api) MarkAllNotificationsReadBind(aapi huma.API) {
	huma.Register(
		aapi,
		huma.Operation{
			OperationID: "mark-all-team-members-notifications-read",
			Method:      http.MethodPost,
			Path:        "/team-members/{team-member-id}/notifications/read-all",
			Summary:     "mark-all-team-members-notifications-read",
			Description: "mark all notifications as read for a team member",
			Tags:        []string{"Team Members"},
			Errors:      []int{http.StatusInternalServerError, http.StatusBadRequest},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
				middleware.MemberIDBelongsToUser(),
			),
		},
		func(ctx context.Context, input *struct {
			TeamMemberID string `path:"team-member-id" required:"true" format:"uuid"`
		}) (*struct{}, error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error401Unauthorized("no team info")
			}
			err := api.App().Adapter().Notification().MarkAllNotificationsRead(ctx, teamInfo.Member.ID)
			if err != nil {
				return nil, err
			}
			return nil, nil
		},
	)
}

func (api *Api) DeleteTeamMembersNotificationsBind(aapi huma.API) {
	huma.Register(
		aapi,
		huma.Operation{
			OperationID: "delete-team-members-notifications",
			Method:      http.MethodDelete,
			Path:        "/team-members/{team-member-id}/notifications/{notification-id}",
			Summary:     "delete-team-members-notifications",
			Description: "delete team members notifications",
			Tags:        []string{"Team Members"},
			Errors:      []int{http.StatusInternalServerError, http.StatusBadRequest},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
				middleware.MemberIDBelongsToUser(),
			),
		},
		func(ctx context.Context, input *ReadTeamMembersNotificationsInput) (*struct{}, error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error401Unauthorized("unauthorized")
			}
			notificationID, err := uuid.Parse(input.NotificationID)
			if err != nil {
				return nil, err
			}
			_, err = api.App().Adapter().Notification().DeleteNotifications(ctx, &stores.NotificationFilter{
				Ids: []uuid.UUID{
					notificationID,
				},
				TeamMemberIds: []uuid.UUID{
					teamInfo.Member.ID,
				},
			})
			if err != nil {
				return nil, err
			}
			return nil, nil
		},
	)
}

// NotificationPreferenceOutput is the API view of a single notification preference.
// For types with no saved row the default enabled state is true.
type NotificationPreferenceOutput struct {
	Type    string `json:"type"`
	Enabled bool   `json:"enabled"`
}

type GetNotificationPreferencesResponse struct {
	Body struct {
		Preferences []*NotificationPreferenceOutput `json:"preferences"`
	}
}

func (api *Api) GetNotificationPreferencesBind(aapi huma.API) {
	huma.Register(
		aapi,
		huma.Operation{
			OperationID: "get-notification-preferences",
			Method:      http.MethodGet,
			Path:        "/team-members/{team-member-id}/notification-preferences",
			Summary:     "get-notification-preferences",
			Description: "list notification opt-in/out preferences for a team member",
			Tags:        []string{"Team Members"},
			Errors:      []int{http.StatusInternalServerError, http.StatusUnauthorized},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
				middleware.MemberIDBelongsToUser(),
			),
		},
		func(ctx context.Context, input *struct {
			TeamMemberID string `path:"team-member-id" required:"true" format:"uuid"`
		}) (*GetNotificationPreferencesResponse, error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error401Unauthorized("unauthorized")
			}
			saved, err := api.App().Adapter().Notification().FindNotificationPreferences(ctx, teamInfo.Member.ID)
			if err != nil {
				return nil, err
			}
			byType := make(map[string]bool, len(saved))
			for _, p := range saved {
				byType[p.Type] = p.Enabled
			}
			allTypes := notification.TeamNotificationTypeList()
			out := make([]*NotificationPreferenceOutput, 0, len(allTypes))
			for _, t := range allTypes {
				enabled := true
				if v, ok := byType[t]; ok {
					enabled = v
				}
				out = append(out, &NotificationPreferenceOutput{Type: t, Enabled: enabled})
			}
			resp := &GetNotificationPreferencesResponse{}
			resp.Body.Preferences = out
			return resp, nil
		},
	)
}

type UpsertNotificationPreferenceInput struct {
	TeamMemberID string `path:"team-member-id" required:"true" format:"uuid"`
	Type         string `path:"type" required:"true"`
	Body         struct {
		Enabled bool `json:"enabled"`
	}
}

func (api *Api) UpsertNotificationPreferenceBind(aapi huma.API) {
	huma.Register(
		aapi,
		huma.Operation{
			OperationID: "upsert-notification-preference",
			Method:      http.MethodPut,
			Path:        "/team-members/{team-member-id}/notification-preferences/{type}",
			Summary:     "upsert-notification-preference",
			Description: "enable or disable a notification type for a team member",
			Tags:        []string{"Team Members"},
			Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
			Middlewares: humamiddleware.HumaChiMiddlewares(
				middleware.RequireTeamInfo(),
				middleware.MemberIDBelongsToUser(),
			),
		},
		func(ctx context.Context, input *UpsertNotificationPreferenceInput) (*struct{}, error) {
			teamInfo := contextstore.GetContextTeamInfo(ctx)
			if teamInfo == nil {
				return nil, huma.Error401Unauthorized("unauthorized")
			}
			if !notification.IsValidTeamNotificationType(input.Type) {
				return nil, huma.Error400BadRequest("unknown notification type: " + input.Type)
			}
			if err := api.App().Adapter().Notification().UpsertNotificationPreference(
				ctx, teamInfo.Member.ID, input.Type, input.Body.Enabled,
			); err != nil {
				return nil, err
			}
			return nil, nil
		},
	)
}
