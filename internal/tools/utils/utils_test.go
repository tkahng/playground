package utils

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestInt64ToOptionalISODate(t *testing.T) {
	assert.Nil(t, Int64ToOptionalISODate(0))

	got := Int64ToOptionalISODate(1766016000)
	if assert.NotNil(t, got) {
		assert.True(t, time.Date(2025, 12, 18, 0, 0, 0, 0, time.UTC).Equal(*got), "got %s", got)
	}
}
