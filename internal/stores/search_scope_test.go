package stores_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/mapper"
	"github.com/tkahng/playground/internal/tools/types"
)

// Search must narrow a list, never replace its other filters. Both owners have a
// matching row everywhere, so a dropped filter shows up as a second result.
func TestSearchKeepsOtherFilters(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)

		type owner struct {
			user    *models.User
			team    *models.Team
			project *models.TaskProject
			task    *models.Task
			medium  *models.Medium
		}
		newOwner := func(name string) owner {
			user := stores.CreateUser(adapter, ctx, "secret-"+name+"@example.com")
			team := stores.CreateTeam(adapter, ctx, "secret-"+name)
			member := stores.CreateTeamMember(adapter, ctx, team, user, models.TeamMemberRoleOwner, true)
			project := stores.CreateTeamProject(adapter, ctx, member, "Secret project", "")
			task := stores.CreateTask(adapter, ctx, &models.Task{
				ProjectID:         project.ID,
				Name:              "Secret task",
				Status:            models.TaskStatusTodo,
				CreatedByMemberID: types.Pointer(member.ID),
				TeamID:            team.ID,
			})
			medium, err := adapter.Media().CreateMedia(ctx, &models.Medium{
				UserID:           &user.ID,
				StorageKey:       "secret-" + name,
				OriginalFilename: "secret.txt",
			})
			require.NoError(t, err)
			return owner{user: user, team: team, project: project, task: task, medium: medium}
		}
		a := newOwner("a")
		newOwner("b")

		newPost := func(title string) *models.BlogPost {
			post, err := adapter.Blog().CreatePost(ctx, &stores.CreateBlogPostDTO{Title: title, AuthorID: a.user.ID})
			require.NoError(t, err)
			return post
		}
		published, err := adapter.Blog().PublishPost(ctx, newPost("Secret published").ID)
		require.NoError(t, err)
		newPost("Secret draft")

		const q = "secret"
		teamIds := []uuid.UUID{a.team.ID}
		userIds := []uuid.UUID{a.user.ID}

		t.Run("tasks", func(t *testing.T) {
			filter := &stores.TaskFilter{Q: q, TeamIds: teamIds}
			rows, err := adapter.Task().ListTasks(ctx, filter)
			require.NoError(t, err)
			count, err := adapter.Task().CountTasks(ctx, filter)
			require.NoError(t, err)
			assert.Equal(t, []uuid.UUID{a.task.ID}, mapper.Map(rows, func(r *models.Task) uuid.UUID { return r.ID }))
			assert.Equal(t, int64(1), count)
		})
		t.Run("projects", func(t *testing.T) {
			filter := &stores.TaskProjectsFilter{Q: q, TeamIds: teamIds}
			rows, err := adapter.Task().ListTaskProjects(ctx, filter)
			require.NoError(t, err)
			count, err := adapter.Task().CountTaskProjects(ctx, filter)
			require.NoError(t, err)
			assert.Equal(t, []uuid.UUID{a.project.ID}, mapper.Map(rows, func(r *models.TaskProject) uuid.UUID { return r.ID }))
			assert.Equal(t, int64(1), count)
		})
		t.Run("media", func(t *testing.T) {
			filter := &stores.MediaListFilter{Q: q, UserIds: userIds}
			rows, err := adapter.Media().FindMedia(ctx, filter)
			require.NoError(t, err)
			count, err := adapter.Media().CountMedia(ctx, filter)
			require.NoError(t, err)
			assert.Equal(t, []uuid.UUID{a.medium.ID}, mapper.Map(rows, func(r *models.Medium) uuid.UUID { return r.ID }))
			assert.Equal(t, int64(1), count)
		})
		t.Run("blog posts", func(t *testing.T) {
			filter := &stores.BlogPostFilter{Q: q, Status: []models.BlogPostStatus{models.BlogPostStatusPublished}}
			rows, err := adapter.Blog().ListPosts(ctx, filter)
			require.NoError(t, err)
			count, err := adapter.Blog().CountPosts(ctx, filter)
			require.NoError(t, err)
			assert.Equal(t, []uuid.UUID{published.ID}, mapper.Map(rows, func(r *models.BlogPost) uuid.UUID { return r.ID }))
			assert.Equal(t, int64(1), count)
		})
		t.Run("teams", func(t *testing.T) {
			filter := &stores.TeamFilter{Q: q, UserIds: userIds}
			rows, err := adapter.TeamGroup().ListTeams(ctx, filter)
			require.NoError(t, err)
			count, err := adapter.TeamGroup().CountTeams(ctx, filter)
			require.NoError(t, err)
			assert.Equal(t, []uuid.UUID{a.team.ID}, mapper.Map(rows, func(r *models.Team) uuid.UUID { return r.ID }))
			assert.Equal(t, int64(1), count)
		})
		t.Run("users", func(t *testing.T) {
			filter := &stores.UserFilter{Q: q, Emails: []string{a.user.Email}}
			rows, err := adapter.User().FindUsers(ctx, filter)
			require.NoError(t, err)
			count, err := adapter.User().CountUsers(ctx, filter)
			require.NoError(t, err)
			assert.Equal(t, userIds, mapper.Map(rows, func(r *models.User) uuid.UUID { return r.ID }))
			assert.Equal(t, int64(1), count)
		})
	})
}

// A page without results can still ask for related rows.
func TestLoadRelated_NoIDs(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		// separate savepoints, so that one failing query does not break the other
		assert.NoError(t, db.RunInTx(ctx, func(tx database.Dbx) error {
			_, err := stores.NewStorageAdapter(tx).Task().LoadTaskProjectsTasks(ctx)
			return err
		}))
		assert.NoError(t, db.RunInTx(ctx, func(tx database.Dbx) error {
			_, err := stores.NewStorageAdapter(tx).UserAccount().GetUserAccounts(ctx)
			return err
		}))
	})
}
