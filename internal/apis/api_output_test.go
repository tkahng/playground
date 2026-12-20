package apis

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tkahng/playground/internal/tools/types"
)

func TestApiGenerateMeta(t *testing.T) {
	t.Parallel()
	tests := []struct {
		page, perPage, total int64
		hasMore              bool
		next, prev           *int64
	}{
		{page: 0, perPage: 10, total: 0},
		{page: 0, perPage: 10, total: 10},
		{page: 0, perPage: 10, total: 11, hasMore: true, next: types.Pointer(int64(1))},
		{page: 1, perPage: 10, total: 11, prev: types.Pointer(int64(0))},
		{page: 1, perPage: 10, total: 30, hasMore: true, next: types.Pointer(int64(2)), prev: types.Pointer(int64(0))},
		{page: 0, perPage: 0, total: 11, hasMore: true, next: types.Pointer(int64(1))},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("page %d of %d by %d", tt.page, tt.total, tt.perPage), func(t *testing.T) {
			meta := ApiGenerateMeta(&PaginatedInput{Page: tt.page, PerPage: tt.perPage}, tt.total)
			assert.Equal(t, tt.hasMore, meta.HasMore, "has_more")
			assert.Equal(t, tt.next, meta.NextPage, "next_page")
			assert.Equal(t, tt.prev, meta.PrevPage, "prev_page")
		})
	}
}
