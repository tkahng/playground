package services_test

import (
	"context"
	"fmt"
	"testing"
	"time"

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

// Everyone who is active in the team hears about a new member, however large the team is.
// Lists for the API stop at 10 by default and at 100 at most, so the team here is larger.
func TestNotifyMembersOfNewMember_NotifiesWholeTeam(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)
		notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter), adapter)

		// A team with only its owner.
		ownerUser, err := adapter.User().CreateUser(ctx, &models.User{Email: "large-team-owner@example.com"})
		require.NoError(t, err)
		owner, err := adapter.TeamMember().CreateTeamMemberFromUserAndSlug(ctx, ownerUser, "large-team", models.TeamMemberRoleOwner)
		require.NoError(t, err)

		// addMember creates a user and adds them to the team.
		addMember := func(email string) *models.TeamMember {
			user, err := adapter.User().CreateUser(ctx, &models.User{Email: email})
			require.NoError(t, err)
			member, err := adapter.TeamMember().CreateTeamMember(ctx, &models.TeamMember{
				TeamID: owner.TeamID, UserID: &user.ID, Role: models.TeamMemberRoleMember, Active: true,
			})
			require.NoError(t, err)
			return member
		}

		// Someone who has left. Their row stays, without a user.
		former := addMember("large-team-former@example.com")
		former.Active = false
		former.UserID = nil
		_, err = adapter.TeamMember().UpdateTeamMember(ctx, former)
		require.NoError(t, err)

		// With the owner, 101 people are in the team before the new member joins.
		want := make([]uuid.UUID, 0, 101)
		want = append(want, owner.ID)
		for i := range 100 {
			want = append(want, addMember(fmt.Sprintf("large-team-%d@example.com", i)).ID)
		}
		joined := addMember("large-team-joined@example.com")

		require.NoError(t, notifier.NotifyMembersOfNewMember(ctx, joined.ID))

		// Each of them has one notification. The former and the new member have none.
		notified, err := database.QueryManySingleColumn[uuid.UUID](ctx, db,
			"select team_member_id from messaging.notifications where type = 'new_team_member'")
		require.NoError(t, err)
		assert.ElementsMatch(t, want, notified)
	})
}

// A task or project can be deleted before its notification jobs run. Then there is nothing to
// tell anyone, so the jobs must end without an error. With one, they would be tried again and
// recorded as failed.
func TestTaskNotifications_DeletedTaskOrProjectSendsNothing(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter, assigner, assignee, task := setupAssignNotifyFixture(t, ctx, db)
		notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter), adapter)

		// Deleting the project deletes its task too.
		require.NoError(t, adapter.Task().DeleteTaskProject(ctx, task.ProjectID))
		deleted, err := adapter.Task().FindTaskByID(ctx, task.ID)
		require.NoError(t, err)
		require.Nil(t, deleted)

		// No job fails.
		assert.NoError(t, notifier.NotifyAssignedToTask(ctx, task.ID, assigner.ID, assignee.ID))
		assert.NoError(t, notifier.NotifyTaskDueToday(ctx, task.ID))
		assert.NoError(t, notifier.NotifyTaskOverdue(ctx, task.ID))
		assert.NoError(t, notifier.NotifyTaskCompleted(ctx, task.ID, assigner.ID, time.Now()))
		assert.NoError(t, notifier.NotifyTaskStatusChanged(ctx, task.ID, "todo", "in_progress", assigner.ID))
		assert.NoError(t, notifier.NotifyProjectStatusChanged(ctx, task.ProjectID, "todo", "in_progress", assigner.ID))

		// The person who assigned the task may have left the team as well.
		assigner.Active = false
		assigner.UserID = nil
		_, err = adapter.TeamMember().UpdateTeamMember(ctx, assigner)
		require.NoError(t, err)
		assert.NoError(t, notifier.NotifyAssignedToTask(ctx, task.ID, assigner.ID, assignee.ID))
	})
}

// If the database can't say whether the task or project exists, the job must fail, so that it
// is tried again. Otherwise the notification would be lost.
func TestTaskNotifications_DatabaseErrorFailsTheJob(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter, assigner, assignee, task := setupAssignNotifyFixture(t, ctx, db)
		notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter), adapter)

		// After a statement fails, Postgres refuses every query until the transaction ends.
		_, err := db.Exec(ctx, "select 1/0")
		require.Error(t, err)

		assert.Error(t, notifier.NotifyAssignedToTask(ctx, task.ID, assigner.ID, assignee.ID))
		assert.Error(t, notifier.NotifyTaskDueToday(ctx, task.ID))
		assert.Error(t, notifier.NotifyTaskOverdue(ctx, task.ID))
		assert.Error(t, notifier.NotifyTaskCompleted(ctx, task.ID, assigner.ID, time.Now()))
		assert.Error(t, notifier.NotifyTaskStatusChanged(ctx, task.ID, "todo", "in_progress", assigner.ID))
		assert.Error(t, notifier.NotifyProjectStatusChanged(ctx, task.ProjectID, "todo", "in_progress", assigner.ID))
	})
}
