package services_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/notification"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// notificationsOf returns everything saved for a member.
func notificationsOf(t *testing.T, ctx context.Context, adapter stores.StorageAdapterInterface, memberID uuid.UUID) []*models.Notification {
	t.Helper()
	found, err := adapter.Notification().FindNotifications(ctx, &stores.NotificationFilter{
		TeamMemberIds: []uuid.UUID{memberID},
	})
	require.NoError(t, err)
	return found
}

// A member can be removed after the comment is saved and before its jobs run. They must not get
// either notification, although they are still the task's assignee.
func TestTaskCommentNotifications_SkipRemovedMember(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter, author, assignee, task, comment := setupCommentNotifyFixture(t, ctx, db)
		notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter, nil), adapter)

		// The assignee leaves the team.
		assignee.Active = false
		assignee.UserID = nil
		_, err := adapter.TeamMember().UpdateTeamMember(ctx, assignee)
		require.NoError(t, err)

		// Neither job fails, and neither saves a notification.
		require.NoError(t, notifier.NotifyTaskCommentCreated(ctx, task.ID, comment.ID, author.ID, nil))
		require.NoError(t, notifier.NotifyTaskCommentMention(ctx, task.ID, comment.ID, author.ID, assignee.ID))
		assert.Empty(t, notificationsOf(t, ctx, adapter, assignee.ID))
	})
}

// Notifications show a mention as the person's name. The comment itself stores it with the
// member's ID, which means nothing to the reader.
func TestTaskCommentNotifications_ShowMentionsAsNames(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter, author, assignee, task, _ := setupCommentNotifyFixture(t, ctx, db)
		notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter, nil), adapter)

		// The mention's code crosses the 100 character limit, but the name doesn't.
		text := strings.Repeat("a", 90)
		comment, err := adapter.TaskComment().CreateTaskComment(ctx, &models.TaskComment{
			TaskID:            task.ID,
			CreatedByMemberID: author.ID,
			Content:           text + " @[Ada](" + assignee.ID.String() + ") please look",
		})
		require.NoError(t, err)
		want := text + " @Ada plea..."

		// Send both kinds of notification.
		require.NoError(t, notifier.NotifyTaskCommentCreated(ctx, task.ID, comment.ID, author.ID, nil))
		require.NoError(t, notifier.NotifyTaskCommentMention(ctx, task.ID, comment.ID, author.ID, assignee.ID))

		// Both show the name, in the text and in the data.
		saved := notificationsOf(t, ctx, adapter, assignee.ID)
		require.Len(t, saved, 2)
		for _, n := range saved {
			// The mention's data has the same excerpt field.
			var payload notification.NotificationPayload[notification.TaskCommentCreatedNotificationData]
			require.NoError(t, json.Unmarshal(n.Payload, &payload))
			assert.Equal(t, want, payload.Data.Excerpt, n.Type)
			assert.Contains(t, payload.Notification.Body, want, n.Type)
		}
	})
}

// A comment can be deleted before its jobs run. That is not an error, so the jobs must not
// fail and be tried again.
func TestTaskCommentNotifications_DeletedCommentSendsNothing(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter, author, assignee, task, comment := setupCommentNotifyFixture(t, ctx, db)
		notifier := services.NewDbNotificationPublisher(noopSSE{}, services.NewTeamService(adapter, nil), adapter)

		// Only the comment is deleted.
		require.NoError(t, adapter.TaskComment().DeleteTaskComment(ctx, comment.ID))
		require.NoError(t, notifier.NotifyTaskCommentCreated(ctx, task.ID, comment.ID, author.ID, nil))
		require.NoError(t, notifier.NotifyTaskCommentMention(ctx, task.ID, comment.ID, author.ID, assignee.ID))

		// Deleting the task deletes its comments too, so the result is the same.
		require.NoError(t, adapter.Task().DeleteTask(ctx, task.ID))
		require.NoError(t, notifier.NotifyTaskCommentCreated(ctx, task.ID, comment.ID, author.ID, nil))
		require.NoError(t, notifier.NotifyTaskCommentMention(ctx, task.ID, comment.ID, author.ID, assignee.ID))
		assert.Empty(t, notificationsOf(t, ctx, adapter, assignee.ID))
	})
}
