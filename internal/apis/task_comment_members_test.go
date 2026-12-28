package apis_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// removeMember leaves the member as the app does when someone leaves a team: the row stays, but
// it is not active and has no user.
func removeMember(t *testing.T, ctx context.Context, app *core.BaseApp, member models.TeamMember) {
	t.Helper()
	member.Active = false
	member.UserID = nil
	_, err := app.Adapter().TeamMember().UpdateTeamMember(ctx, &member)
	require.NoError(t, err)
}

// Every response with a comment says who wrote it, because the UI shows the name from it.
func TestApi_TaskComments_ReturnAuthor(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		team, task := setupTaskCommentFixture(t, ctx, testApi)
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, team.User.Email)
		url := fmt.Sprintf("/tasks/%s/comments", task.ID)

		// Creating a comment returns its author.
		res := testApi.TestApi.Post(url, header, map[string]any{"content": "first"})
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		created := test.MustUnMarshal[apis.TaskComment](t, res.Body.Bytes())
		require.NotNil(t, created.CreatedByMember)
		require.NotNil(t, created.CreatedByMember.User)
		assert.Equal(t, team.User.Email, created.CreatedByMember.User.Email)

		// So does editing it.
		res = testApi.TestApi.Put(url+"/"+created.ID.String(), header, map[string]any{"content": "edited"})
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		edited := test.MustUnMarshal[apis.TaskComment](t, res.Body.Bytes())
		require.NotNil(t, edited.CreatedByMember)
		require.NotNil(t, edited.CreatedByMember.User)
		assert.Equal(t, team.User.Email, edited.CreatedByMember.User.Email)

		// Two more comments: one by another member, and one by someone who then left the team.
		other := CreateTeamMember(t, testApi.App, &team.Team)
		former := CreateTeamMember(t, testApi.App, &team.Team)
		for _, author := range []*models.TeamInfoModel{other, former} {
			_, err := testApi.App.Adapter().TaskComment().CreateTaskComment(ctx, &models.TaskComment{
				TaskID: task.ID, CreatedByMemberID: author.Member.ID, Content: "hello",
			})
			require.NoError(t, err)
		}
		removeMember(t, ctx, testApi.App, former.Member)

		// The list has the right author for each comment.
		res = testApi.TestApi.Get(url, header)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		comments := test.MustUnMarshal[[]*apis.TaskComment](t, res.Body.Bytes())
		require.Len(t, comments, 3)
		for i, email := range []string{team.User.Email, other.User.Email} {
			require.NotNil(t, comments[i].CreatedByMember)
			require.NotNil(t, comments[i].CreatedByMember.User)
			assert.Equal(t, email, comments[i].CreatedByMember.User.Email)
		}

		// The one who left is an inactive member without a user, which the UI shows as such.
		require.NotNil(t, comments[2].CreatedByMember)
		assert.False(t, comments[2].CreatedByMember.Active)
		assert.Nil(t, comments[2].CreatedByMember.User)
	})
}

// Someone who left the team is not told about new comments, even if a comment mentions them.
func TestApi_TaskCommentCreate_MentionsOnlyActiveMembers(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		team, task := setupTaskCommentFixture(t, ctx, testApi)
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, team.User.Email)
		former := CreateTeamMember(t, testApi.App, &team.Team)
		removeMember(t, ctx, testApi.App, former.Member)

		// More active members than a page of the member list, which has 10 by default.
		content := fmt.Sprintf("@[Former](%s)", former.Member.ID)
		for i := range 11 {
			member := CreateTeamMember(t, testApi.App, &team.Team)
			content += fmt.Sprintf(" @[Member %d](%s)", i, member.Member.ID)
		}

		// Each active member gets a notification job, and the former one doesn't.
		res := testApi.TestApi.Post(fmt.Sprintf("/tasks/%s/comments", task.ID), header,
			strings.NewReader(fmt.Sprintf(`{"content":%q}`, content)))
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		assert.Equal(t, int64(11), countJobsByKind(t, ctx, db, "task_comment_mention"))
	})
}
