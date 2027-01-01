package apis

import (
	"context"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

type SignoutDto struct {
	RefreshToken string `json:"refresh_token" cookie:"refresh_token" form:"refresh_token" required:"true"`
}

func (a *Api) bindSignout(api huma.API) {
	huma.Register(
		api,
		huma.Operation{
			OperationID: "signout",
			Method:      http.MethodPost,
			Path:        "/auth/signout",
			Summary:     "Signout",
			Description: "End the session of a refresh token. It needs no access token, which can expire before the user signs out.",
			Tags:        []string{"Auth"},
			Errors:      []int{http.StatusBadRequest},
		},
		a.Signout,
	)
}

func (api *Api) Signout(ctx context.Context, input *struct{ Body SignoutDto }) (*struct{}, error) {
	err := api.App().Auth().Signout(ctx, input.Body.RefreshToken)
	if err != nil {
		return nil, fmt.Errorf("error signing out: %w", err)
	}
	return nil, nil
}
