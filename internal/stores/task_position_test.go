package stores_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
)

func TestUpdateTaskRankStatus_PlacesTaskInItsColumn(t *testing.T) {
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)
		user := stores.CreateUser(adapter, ctx, "owner@example.com")
		team := stores.CreateTeam(adapter, ctx, "Team")
		member := stores.CreateTeamMember(adapter, ctx, team, user, models.TeamMemberRoleOwner, true)

		create := func(project *models.TaskProject, column uuid.UUID, name string, rank float64) uuid.UUID {
			task, err := adapter.Task().CreateTask(ctx, &models.Task{
				ProjectID: project.ID, TeamID: team.ID, CreatedByMemberID: &member.ID,
				Name: name, WorkflowStatusID: &column, Rank: rank,
			})
			require.NoError(t, err)
			return task.ID
		}
		// order lists a column the way the board does.
		order := func(project *models.TaskProject, column uuid.UUID) string {
			tasks, err := adapter.Task().ListTasks(ctx, &stores.TaskFilter{
				PaginatedInput:    stores.PaginatedInput{PerPage: 100},
				SortParams:        stores.SortParams{SortBy: "rank", SortOrder: "asc"},
				ProjectIds:        []uuid.UUID{project.ID},
				WorkflowStatusIds: []uuid.UUID{column},
			})
			require.NoError(t, err)
			var names strings.Builder
			for _, task := range tasks {
				names.WriteString(task.Name)
			}
			return names.String()
		}

		// Both columns have the same category, so only the workflow status tells them apart.
		workflowID := stores.CreateTeamProject(adapter, ctx, member, "First project", "").WorkflowID
		require.NotNil(t, workflowID)
		todo := createColumn(t, ctx, adapter, *workflowID, "First")
		other := createColumn(t, ctx, adapter, *workflowID, "Second")

		for _, start := range []struct {
			name  string
			ranks [4]float64
		}{
			{"spaced ranks", [4]float64{1000, 2000, 3000, 4000}},
			{"equal ranks", [4]float64{}}, // the board creates tasks without a rank
		} {
			for from := range 5 { // 4 is a task from another column
				for position := range 4 {
					t.Run(fmt.Sprintf("%s: move %d to %d", start.name, from, position), func(t *testing.T) {
						project := stores.CreateTeamProject(adapter, ctx, member, "Project", "")
						ids := map[string]uuid.UUID{}
						for i, name := range []string{"A", "B", "C", "D"} {
							ids[name] = create(project, todo, name, start.ranks[i])
						}
						for i, name := range []string{"x", "y", "z"} {
							ids[name] = create(project, other, name, float64(i)*1000+500)
						}

						name := (order(project, todo) + "y")[from : from+1]
						rest := strings.Replace(order(project, todo), name, "", 1)
						want := rest[:position] + name + rest[position:]

						require.NoError(t, adapter.Task().UpdateTaskRankStatus(ctx, ids[name], int64(position), "", &todo))

						assert.Equal(t, want, order(project, todo))
						assert.Equal(t, strings.Replace("xyz", name, "", 1), order(project, other))
					})
				}
			}
		}
	})
}

func createColumn(t *testing.T, ctx context.Context, adapter stores.StorageAdapterInterface, workflowID uuid.UUID, name string) uuid.UUID {
	t.Helper()
	status, err := adapter.Task().CreateWorkflowStatus(ctx, workflowID, &stores.CreateWorkflowStatusDTO{
		Name: name, Category: string(models.TaskStatusTodo),
	})
	require.NoError(t, err)
	return status.ID
}
