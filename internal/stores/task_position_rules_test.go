package stores

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/tkahng/playground/internal/models"
)

func TestRanksForMove(t *testing.T) {
	t.Parallel()
	moved, a, b, c := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	column := func(ranks ...float64) []*models.Task {
		tasks := []*models.Task{}
		for i, rank := range ranks {
			tasks = append(tasks, &models.Task{ID: []uuid.UUID{a, b, c}[i], Rank: rank})
		}
		return tasks
	}
	type ranks = map[uuid.UUID]float64

	for _, tt := range []struct {
		name     string
		others   []*models.Task
		position int64
		want     ranks
	}{
		{"empty column", column(), 3, ranks{moved: 0}},
		{"first", column(10, 20), 0, ranks{moved: -990}},
		{"between", column(10, 20), 1, ranks{moved: 15}},
		{"last", column(10, 20), 2, ranks{moved: 1020}},
		{"past the end", column(10, 20), 9, ranks{moved: 1020}},
		{"negative", column(10, 20), -1, ranks{moved: -990}},
		{"equal ranks renumber the column", column(0, 0, 0), 1, ranks{a: 1000, moved: 2000, b: 3000, c: 4000}},
		{"no number left between", column(1, 1.0000000000000002), 1, ranks{a: 1000, moved: 2000, b: 3000}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ranksForMove(tt.others, moved, tt.position))
		})
	}
}
