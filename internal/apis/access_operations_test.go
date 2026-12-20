package apis_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tkahng/playground/internal/shared"
)

// Every operation of the API must be in exactly one of these lists. Put a new operation in
// the list that says who may use it. Team operations also need a rule in teamAccessRules.
var (
	// publicOperations work without signing in.
	publicOperations = []string{
		"blog-post-get",
		"blog-post-list",
		"blog-tag-list",
		"check-password-reset",
		"check-valid-invitation",
		"confirm-password-reset",
		"confirm-verification",
		"create-user-reaction",
		"find-user-team-invitation-by-token",
		"get",
		"oauth2-authorization-url",
		"oauth2-callback-get",
		"oauth2-callback-post",
		"permissions-list",
		"refresh-token",
		"request-password-reset",
		"reset-password",
		"signin",
		"signup",
		"stripe-products-with-prices",
		"stripe-webhook",
		"submit-move-with-token",
		"user-reaction-sse",
		"user-reaction-stats",
		"verify-get",
		"verify-post",
		"verify-rps-game-invite",
	}

	// signedInOperations are for any user, usually on their own data.
	signedInOperations = []string{
		"accept-invitation",
		"api-protected",
		"check-team-slug",
		"confirm-verification-otp",
		"create-ledger-wallet",
		"create-points-checkout",
		"create-team",
		"decline-invitation",
		"delete-media",
		"find-user-team-invitations",
		"get-checkout-session",
		"get-ledger-balance",
		"get-ledger-transactions",
		"get-media",
		"get-user-team-members",
		"list-media",
		"me",
		"me-delete",
		"meUpdate",
		"request-verification",
		"signout",
		"stats-get",
		"update-media",
		"upload-media",
	}

	// playerOperations are for the game. They act on the caller's player.
	playerOperations = []string{
		"accept-friend-request",
		"accept-rps-rematch",
		"block-player",
		"cancel-rps-game",
		"challenge-house",
		"decline-friend-request",
		"decline-rps-rematch",
		"find-current-players-rps-games",
		"get-current-player-rps-stats",
		"get-friendship",
		"get-my-player",
		"get-player-online-status",
		"get-players",
		"get-rps-rematch-request",
		"issue-player-sse-ticket",
		"list-friend-requests",
		"list-friends",
		"player-sse-notifications",
		"put-my-player",
		"remove-friend",
		"request-rps-rematch",
		"search-registered-player",
		"send-friend-request",
		"send-game-request-to-registered-player",
		"send-game-request-to-unregistered-player",
		"submit-move-to-rps-game",
		"unblock-player",
	}

	// adminOperations need the superuser permission.
	adminOperations = []string{
		"admin-ai-usage-list",
		"admin-create-product-permissions",
		"admin-create-user-roles",
		"admin-delete-product-permissions",
		"admin-house-stats",
		"admin-house-toggle",
		"admin-job-get",
		"admin-job-update",
		"admin-jobs-get",
		"admin-permissions",
		"admin-permissions-create",
		"admin-permissions-delete",
		"admin-permissions-get",
		"admin-permissions-update",
		"admin-plan-features-get",
		"admin-plan-features-list",
		"admin-plan-features-upsert",
		"admin-roles",
		"admin-roles-create",
		"admin-roles-create-permissions",
		"admin-roles-delete",
		"admin-roles-delete-permissions",
		"admin-roles-get",
		"admin-roles-update",
		"admin-stripe-product-get",
		"admin-stripe-products",
		"admin-stripe-subscription-get",
		"admin-stripe-subscriptions",
		"admin-stripe-sync",
		"admin-user-accounts",
		"admin-user-get",
		"admin-user-permission-sources",
		"admin-user-permissions-create",
		"admin-user-permissions-delete",
		"admin-user-roles-delete",
		"admin-users",
		"admin-users-create",
		"admin-users-delete",
		"admin-users-update",
		"admin-users-update-password",
		"blog-post-archive",
		"blog-post-create",
		"blog-post-delete",
		"blog-post-publish",
		"blog-post-unpublish",
		"blog-post-update",
		"blog-tag-create",
	}

	// otherTeamOperations are team operations with tests in other files, not in
	// teamAccessRules.
	otherTeamOperations = []string{
		"find-team-invitations",
		"get-team",
		"team-members-sse-team-member-notifications",
	}
)

func teamOperations() []string {
	operations := slices.Clone(otherTeamOperations)
	for _, rule := range teamAccessRules {
		operations = append(operations, rule.operation)
	}
	slices.Sort(operations)
	return slices.Compact(operations)
}

func TestOperationAccess(t *testing.T) {
	signedInLists := slices.Concat(signedInOperations, playerOperations, adminOperations, teamOperations())
	withAccessEnv(t, func(t *testing.T, env *accessEnv) {
		t.Run("every operation is in one list", func(t *testing.T) {
			lists := map[string]int{}
			for _, id := range slices.Concat(publicOperations, signedInLists) {
				lists[id]++
				_, registered := env.operations[id]
				assert.True(t, registered, "%q is listed but not registered", id)
			}
			for id, operation := range env.operations {
				assert.Equal(t, 1, lists[id], "%s %s: add %q to the one list that says who may use it", operation.method, operation.path, id)
			}
		})

		t.Run("public operations don't ask for a token", func(t *testing.T) {
			for _, id := range publicOperations {
				for _, scheme := range env.operation(t, id).Security {
					assert.NotContains(t, scheme, shared.BearerAuthSecurityKey, id)
				}
			}
		})

		t.Run("other operations refuse signed out callers", func(t *testing.T) {
			for _, id := range signedInLists {
				response := env.send(t, asSignedOut, env.operation(t, id), nil, "", nil)
				assert.Equal(t, http.StatusUnauthorized, response.Code, "%s: %s", id, response.Body.String())
			}
		})

		t.Run("admin operations refuse ordinary users", func(t *testing.T) {
			for _, id := range adminOperations {
				response := env.send(t, asMember, env.operation(t, id), nil, "", nil)
				assert.Equal(t, http.StatusForbidden, response.Code, "%s: %s", id, response.Body.String())
			}
		})
	})
}
