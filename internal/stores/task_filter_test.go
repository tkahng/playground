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
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

// The two tasks differ in every field that can be filtered.
func TestListTasks_Filters(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)
		create := func(slug, name, description string, status models.TaskStatus) *models.Task {
			user := stores.CreateUser(adapter, ctx, slug+"@example.com")
			team := stores.CreateTeam(adapter, ctx, slug)
			member := stores.CreateTeamMember(adapter, ctx, team, user, models.TeamMemberRoleOwner, true)
			project := stores.CreateTeamProject(adapter, ctx, member, slug, slug)
			newTask := func(task models.Task) *models.Task {
				task.ProjectID = project.ID
				task.TeamID = team.ID
				task.CreatedByMemberID = types.Pointer(member.ID)
				created, err := adapter.Task().CreateTask(ctx, &task)
				require.NoError(t, err)
				return created
			}
			parent := newTask(models.Task{Name: slug + " parent", Status: models.TaskStatusInProgress})
			return newTask(models.Task{Name: name, Description: &description, Status: status, ParentID: &parent.ID})
		}
		match := create("match", "write report", "quarterly numbers", models.TaskStatusTodo)
		other := create("other", "book travel", "flights", models.TaskStatusDone)
		require.NotNil(t, match.WorkflowStatusID)
		require.NotEqual(t, match.WorkflowStatusID, other.WorkflowStatusID)

		// The parents share a project, team and creator with their tasks.
		tests := []struct {
			name   string
			filter stores.TaskFilter
			want   []uuid.UUID
		}{
			{"search name", stores.TaskFilter{Q: "REPORT"}, []uuid.UUID{match.ID}},
			{"search description", stores.TaskFilter{Q: "quarterly"}, []uuid.UUID{match.ID}},
			{"ids", stores.TaskFilter{Ids: []uuid.UUID{match.ID}}, []uuid.UUID{match.ID}},
			{"names", stores.TaskFilter{Names: []string{match.Name}}, []uuid.UUID{match.ID}},
			{"statuses", stores.TaskFilter{Statuses: []models.TaskStatus{models.TaskStatusTodo}}, []uuid.UUID{match.ID}},
			{"workflow statuses", stores.TaskFilter{WorkflowStatusIds: []uuid.UUID{*match.WorkflowStatusID}}, []uuid.UUID{match.ID}},
			{"parents", stores.TaskFilter{ParentIds: []uuid.UUID{*match.ParentID}}, []uuid.UUID{match.ID}},
			{"projects", stores.TaskFilter{ProjectIds: []uuid.UUID{match.ProjectID}}, []uuid.UUID{*match.ParentID, match.ID}},
			{"teams", stores.TaskFilter{TeamIds: []uuid.UUID{match.TeamID}}, []uuid.UUID{*match.ParentID, match.ID}},
			{"creators", stores.TaskFilter{CreatedByMemberIds: []uuid.UUID{*match.CreatedByMemberID}}, []uuid.UUID{*match.ParentID, match.ID}},
			{"fields are combined", stores.TaskFilter{TeamIds: []uuid.UUID{match.TeamID}, Names: []string{other.Name}}, nil},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				tasks, err := adapter.Task().ListTasks(ctx, &tt.filter)
				require.NoError(t, err)
				var got []uuid.UUID
				for _, task := range tasks {
					got = append(got, task.ID)
				}
				assert.ElementsMatch(t, tt.want, got)

				count, err := adapter.Task().CountTasks(ctx, &tt.filter)
				require.NoError(t, err)
				assert.EqualValues(t, len(tt.want), count)
			})
		}
	})
}
