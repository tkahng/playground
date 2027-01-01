package middleware

import (
	"net/http"

	"github.com/tkahng/playground/internal/contextstore"
	"github.com/tkahng/playground/internal/core"
	appHttp "github.com/tkahng/playground/internal/tools/http"
)

// SelectCustomerFromTeam puts the team's customer in the context. It creates a missing one, in
// case the job that does it hasn't run yet.
func SelectCustomerFromTeam(app core.App) HTTPMiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rawCtx := r.Context()

			teamInfo := contextstore.GetContextTeamInfo(rawCtx)
			if teamInfo == nil {
				appHttp.WriteErr(w, r, http.StatusForbidden, "no team info found")
				return
			}
			customer, err := app.Payment().FindOrCreateTeamCustomer(rawCtx, &teamInfo.Team)
			if err != nil {
				appHttp.WriteErr(w, r, http.StatusInternalServerError, "error getting customer", err)
				return
			}
			newCtx := contextstore.SetContextCurrentCustomer(rawCtx, customer)
			r = r.WithContext(newCtx)
			next.ServeHTTP(w, r)
		})
	}
}
