package database_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/tkahng/playground/internal/database"
)

var errRollback = errors.New("rollback failed")

type failingRollbackTx struct{ pgx.Tx }

func (failingRollbackTx) Rollback(context.Context) error { return errRollback }

type failingRollbackDb struct{ database.Dbx }

func (failingRollbackDb) BeginTx(context.Context, ...func(*pgx.TxOptions)) (pgx.Tx, error) {
	return failingRollbackTx{}, nil
}

func captureDefaultLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

// Not parallel: it replaces the default logger.
func TestTransaction_RollbackFailsAfterError(t *testing.T) {
	logs := captureDefaultLog(t)
	errFn := errors.New("insert failed")

	err := database.WithCtxTx(context.Background(), failingRollbackDb{}, func(context.Context) error { return errFn })
	assert.ErrorIs(t, err, errFn)
	assert.ErrorIs(t, err, errRollback)

	err = database.WithTx(context.Background(), failingRollbackDb{}, func(database.Dbx) error { return errFn })
	assert.ErrorIs(t, err, errFn)
	assert.ErrorIs(t, err, errRollback)

	assert.Empty(t, logs.String())
}

func TestTransaction_PanicKeepsStack(t *testing.T) {
	logs := captureDefaultLog(t)
	err := database.WithCtxTx(context.Background(), failingRollbackDb{}, func(context.Context) error { panic("boom") })
	assert.ErrorIs(t, err, errRollback)
	assert.ErrorContains(t, err, "boom")
	assert.ErrorContains(t, err, "goroutine", "the error must carry the stack")
	assert.Empty(t, logs.String())
}
