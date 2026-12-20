package stores

import (
	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/models"
)

const taskRankGap = 1000

// ranksForMove returns the ranks to save so that the task ends up at the given
// position among others, the column's other tasks in order. Usually that is only
// the moved task. If there is no room between its neighbors, it is the whole column.
func ranksForMove(others []*models.Task, taskID uuid.UUID, position int64) map[uuid.UUID]float64 {
	index := int(min(max(position, 0), int64(len(others))))
	switch {
	case len(others) == 0:
		return map[uuid.UUID]float64{taskID: 0}
	case index == 0:
		return map[uuid.UUID]float64{taskID: others[0].Rank - taskRankGap}
	case index == len(others):
		return map[uuid.UUID]float64{taskID: others[index-1].Rank + taskRankGap}
	}

	before, after := others[index-1].Rank, others[index].Rank
	if middle := before + (after-before)/2; before < middle && middle < after {
		return map[uuid.UUID]float64{taskID: middle}
	}

	ranks := map[uuid.UUID]float64{taskID: float64(index+1) * taskRankGap}
	for i, other := range others {
		if i >= index {
			i++
		}
		ranks[other.ID] = float64(i+1) * taskRankGap
	}
	return ranks
}
