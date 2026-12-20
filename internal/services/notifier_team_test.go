package services_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// TestNotifyMembersOfNewMember_RemovedMember is TRK-155: the new-member
// announcement job does not crash when the member was removed before it ran.
func TestNotifyMembersOfNewMember_RemovedMember(t *testing.T) {
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)

		ownerUser, err := adapter.User().CreateUser(ctx, &models.User{Email: "new-member-owner@example.com"})
		require.NoError(t, err)
		owner, err := adapter.TeamMember().CreateTeamMemberFromUserAndSlug(ctx, ownerUser, "new-member-team", models.TeamMemberRoleOwner)
		require.NoError(t, err)

		joinedUser, err := adapter.User().CreateUser(ctx, &models.User{Email: "new-member-joined@example.com"})
		require.NoError(t, err)
		joined, err := adapter.TeamMember().CreateTeamMember(ctx, &models.TeamMember{
			TeamID: owner.TeamID, UserID: &joinedUser.ID, Role: models.TeamMemberRoleMember, Active: true,
		})
		require.NoError(t, err)

		// Remove the member before the announcement job runs: the row stays,
		// but active is false and user_id is cleared.
		joined.Active = false
		joined.UserID = nil
		_, err = adapter.TeamMember().UpdateTeamMember(ctx, joined)
		require.NoError(t, err)

		notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter), adapter)
		require.NoError(t, notifier.NotifyMembersOfNewMember(ctx, joined.ID))

		count, err := adapter.Notification().CountNotification(ctx, &stores.NotificationFilter{
			TeamMemberIds: []uuid.UUID{owner.ID},
			Types:         []string{"new_team_member"},
		})
		require.NoError(t, err)
		assert.Equal(t, int64(0), count, "no announcement should be sent for a removed member")
	})
}
