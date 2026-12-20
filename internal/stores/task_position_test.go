package stores_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

func TestUpdateTaskRankStatus_PlacesTaskInItsColumn(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		board := newTestBoard(t, ctx, stores.NewStorageAdapter(db))
		// Both columns have the same category, so only the workflow status tells them apart.
		otherColumn := createColumn(t, ctx, board.adapter, *board.project.WorkflowID, "Other")

		for _, start := range []struct {
			name  string
			equal bool
		}{
			{"spaced ranks", false},
			{"equal ranks", true},
		} {
			for from := range 5 { // 4 is a task from another column
				for position := range 4 {
					t.Run(fmt.Sprintf("%s: move %d to %d", start.name, from, position), func(t *testing.T) {
						todo := *board
						todo.project = stores.CreateTeamProject(board.adapter, ctx, board.member, "Project", "")
						other := todo
						other.column = otherColumn

						ids := map[string]uuid.UUID{}
						for i, name := range []string{"A", "B", "C", "D"} {
							ids[name] = todo.create(t, name, float64(i+1)*1000)
						}
						for i, name := range []string{"x", "y", "z"} {
							ids[name] = other.create(t, name, float64(i)*1000+500)
						}
						if start.equal {
							_, err := db.Exec(ctx, "update task.tasks set rank = 0 where project_id = $1", todo.project.ID)
							require.NoError(t, err)
						}

						name := "ABCDy"[from : from+1]
						rest := strings.Replace("ABCD", name, "", 1)
						want := rest[:position] + name + rest[position:]

						require.NoError(t, board.adapter.Task().UpdateTaskRankStatus(ctx, ids[name], int64(position), "", &todo.column))

						assert.Equal(t, want, todo.order(t))
						assert.Equal(t, strings.Replace("xyz", name, "", 1), other.order(t))
					})
				}
			}
		}
	})
}

func TestCreateTask_WithoutRankGoesLastInItsColumn(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		board := newTestBoard(t, ctx, stores.NewStorageAdapter(db))
		a, b, c := board.create(t, "A", 0), board.create(t, "B", 0), board.create(t, "C", 0)
		assert.Equal(t, "ABC", board.order(t))

		require.NoError(t, board.adapter.Task().UpdateTaskRankStatus(ctx, c, 1, "", &board.column))
		board.create(t, "D", 0)
		assert.Equal(t, "ACBD", board.order(t))

		// Tasks saved before new ones got a rank all have rank 0.
		_, err := db.Exec(ctx, "update task.tasks set rank = 0 where id = any($1)", []uuid.UUID{a, b, c})
		require.NoError(t, err)
		require.NoError(t, board.adapter.Task().UpdateTaskRankStatus(ctx, a, 1, "", &board.column))
		board.create(t, "E", 0)
		assert.Equal(t, "BACDE", board.order(t))
	})
}

func TestListTasks_PagesWithEqualRanksDoNotRepeatTasks(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		board := newTestBoard(t, ctx, stores.NewStorageAdapter(db))
		var want []uuid.UUID
		for range 120 {
			want = append(want, board.create(t, "task", 5))
		}
		// Postgres stores an updated row at the end, so without a tie-breaker it comes last.
		_, err := db.Exec(ctx, "update task.tasks set description = 'changed' where id = $1", want[0])
		require.NoError(t, err)

		var got []uuid.UUID
		for page := range 4 {
			tasks, err := board.adapter.Task().ListTasks(ctx, &stores.TaskFilter{
				PaginatedInput: stores.PaginatedInput{Page: int64(page), PerPage: 30},
				SortParams:     stores.SortParams{SortBy: "rank", SortOrder: "asc"},
				ProjectIds:     []uuid.UUID{board.project.ID},
			})
			require.NoError(t, err)
			for _, task := range tasks {
				got = append(got, task.ID)
			}
		}
		assert.Equal(t, want, got)
	})
}

func TestUpdateTaskRankStatus_ConcurrentMoves(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		board := newTestBoard(t, ctx, stores.NewStorageAdapter(db))
		var ids []uuid.UUID
		for range 8 {
			ids = append(ids, board.create(t, "task", 0))
		}
		for range 10 {
			_, err := db.Exec(ctx, "update task.tasks set rank = 0")
			require.NoError(t, err)

			start := make(chan struct{})
			var wg sync.WaitGroup
			for i, id := range ids {
				wg.Go(func() {
					<-start
					assert.NoError(t, board.adapter.Task().UpdateTaskRankStatus(ctx, id, int64(1+i%6), "", &board.column))
				})
			}
			close(start)
			wg.Wait()

			tasks := board.list(t)
			for i := 1; i < len(tasks); i++ {
				require.Greater(t, tasks[i].Rank, tasks[i-1].Rank, "two tasks share a rank")
			}
		}
	})
}

func TestCreateTask_ConcurrentTasksGetDifferentRanks(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		board := newTestBoard(t, ctx, stores.NewStorageAdapter(db))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				<-start
				_, err := board.adapter.Task().CreateTask(ctx, &models.Task{
					ProjectID: board.project.ID, TeamID: board.member.TeamID, Name: "task", WorkflowStatusID: &board.column,
				})
				assert.NoError(t, err)
			})
		}
		close(start)
		wg.Wait()

		ranks := map[float64]bool{}
		for _, task := range board.list(t) {
			ranks[task.Rank] = true
		}
		assert.Len(t, ranks, 8)
	})
}

// testBoard is a project with one column that tests add tasks to.
type testBoard struct {
	ctx     context.Context
	adapter stores.StorageAdapterInterface
	member  *models.TeamMember
	project *models.TaskProject
	column  uuid.UUID
}

func newTestBoard(t *testing.T, ctx context.Context, adapter stores.StorageAdapterInterface) *testBoard {
	t.Helper()
	user := stores.CreateUser(adapter, ctx, "owner@example.com")
	team := stores.CreateTeam(adapter, ctx, "Team")
	member := stores.CreateTeamMember(adapter, ctx, team, user, models.TeamMemberRoleOwner, true)
	project := stores.CreateTeamProject(adapter, ctx, member, "Project", "")
	require.NotNil(t, project.WorkflowID)
	return &testBoard{ctx, adapter, member, project, createColumn(t, ctx, adapter, *project.WorkflowID, "Column")}
}

func (b *testBoard) create(t *testing.T, name string, rank float64) uuid.UUID {
	t.Helper()
	task, err := b.adapter.Task().CreateTask(b.ctx, &models.Task{
		ProjectID: b.project.ID, TeamID: b.member.TeamID, CreatedByMemberID: &b.member.ID,
		Name: name, WorkflowStatusID: &b.column, Rank: rank,
	})
	require.NoError(t, err)
	return task.ID
}

// list returns the column the way the board shows it.
func (b *testBoard) list(t *testing.T) []*models.Task {
	t.Helper()
	tasks, err := b.adapter.Task().ListTasks(b.ctx, &stores.TaskFilter{
		PaginatedInput:    stores.PaginatedInput{PerPage: 100},
		SortParams:        stores.SortParams{SortBy: "rank", SortOrder: "asc"},
		ProjectIds:        []uuid.UUID{b.project.ID},
		WorkflowStatusIds: []uuid.UUID{b.column},
	})
	require.NoError(t, err)
	return tasks
}

func (b *testBoard) order(t *testing.T) string {
	t.Helper()
	var names strings.Builder
	for _, task := range b.list(t) {
		names.WriteString(task.Name)
	}
	return names.String()
}

func createColumn(t *testing.T, ctx context.Context, adapter stores.StorageAdapterInterface, workflowID uuid.UUID, name string) uuid.UUID {
	t.Helper()
	status, err := adapter.Task().CreateWorkflowStatus(ctx, workflowID, &stores.CreateWorkflowStatusDTO{
		Name: name, Category: string(models.TaskStatusTodo),
	})
	require.NoError(t, err)
	return status.ID
}
