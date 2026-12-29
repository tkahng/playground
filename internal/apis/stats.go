package apis

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/tkahng/playground/internal/middleware"
	"github.com/tkahng/playground/internal/middleware/humamiddleware"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
)

type UserStats struct {
	Task models.TaskStats `json:"task_stats" db:"task_stats"`
}

type StatsResponse struct {
	Body *UserStats `json:"body"`
}

func bindStatsApi(appApi *Api) {
	api := appApi.Api()
	statsGroup := huma.NewGroup(api)
	statsGroup.UseMiddleware(humamiddleware.HumaChiMiddlewares(middleware.CheckPermissionsMiddleware(shared.PermissionNameAdmin))...)
	huma.Register(
		statsGroup,
		huma.Operation{
			OperationID: "stats-get",
			Method:      http.MethodGet,
			Path:        "/stats",
			Summary:     "Get stats",
			Description: "Numbers of projects and tasks of all teams",
			Tags:        []string{"Stats"},
			Errors:      []int{http.StatusNotFound},
			Security: []map[string][]string{{
				shared.BearerAuthSecurityKey: {},
			}},
		},
		appApi.Stats,
	)
}
func (api *Api) Stats(ctx context.Context, input *struct{}) (*StatsResponse, error) {
	stats, err := api.App().Adapter().Task().GetTaskStats(ctx)
	if err != nil {
		return nil, err
	}
	return &StatsResponse{
		Body: &UserStats{
			Task: *stats,
		},
	}, nil
}
