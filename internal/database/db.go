package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type contextKey string

const (
	txContextKey contextKey = "tx_context_key"
)

func setContextTx(ctx context.Context, tx Dbx) context.Context {
	return context.WithValue(ctx, txContextKey, tx)
}
func getContextTx(ctx context.Context) Dbx {
	if tx, ok := ctx.Value(txContextKey).(Dbx); ok {
		return tx
	} else {
		return nil
	}
}
func GetContextOrDefaultDbx(ctx context.Context, dbx Dbx) Dbx {
	tx := getContextTx(ctx)
	if tx != nil {
		return tx
	}
	return dbx
}

type Executor interface {
	Query(ctx context.Context, sql string, arguments ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, arguments ...any) pgx.Row
	SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults
}

type Dbx interface {
	Executor

	BeginTx(ctx context.Context, opts ...func(*pgx.TxOptions)) (pgx.Tx, error)

	// Close
	//
	// Close calls close on the underlying pool.
	Close()
	// RunInTx
	//
	RunInTx(ctx context.Context, fn func(Dbx) error) error
	RunInTxCtx(ctx context.Context, fn func(context.Context) error) error
}

// type TxFunc

var _ Dbx = (*Queries)(nil)

type Queries struct {
	db *pgxpool.Pool
}

// Close calls close on the underlying pool.
func (v *Queries) Close() {
	slog.Debug("close called on Queries. calling close on pool.")
	v.db.Close()
}

func (v *Queries) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return v.db.QueryRow(ctx, sql, args...)
}

// BeginTx acquires a connection from the Pool and starts a transaction with pgx.TxOptions determining the transaction mode.
// Unlike database/sql, the context only affects the begin command. i.e. there is no auto-rollback on context cancellation.
func (v *Queries) BeginTx(ctx context.Context, opts ...func(*pgx.TxOptions)) (pgx.Tx, error) {
	opt := &pgx.TxOptions{}
	for _, f := range opts {
		f(opt)
	}
	return v.db.BeginTx(ctx, *opt)
}

// SendBatch implements Dbx.
func (v *Queries) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	return v.db.SendBatch(ctx, b)
}

func (v *Queries) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return v.db.Query(ctx, sql, args...)
}

func (v *Queries) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return v.db.Exec(ctx, sql, args...)
}

// RunInTx implements Dbx.
func (v *Queries) RunInTx(ctx context.Context, fn func(Dbx) error) error {
	return WithTx(ctx, v, fn)
}

func (v *Queries) RunInTxCtx(ctx context.Context, fn func(context.Context) error) error {
	return WithCtxTx(ctx, v, fn)
}

var _ Dbx = (*txQueries)(nil)

type txQueries struct {
	db pgx.Tx
}

func NewTxQueries(tx pgx.Tx) *txQueries {
	return &txQueries{db: tx}
}

// BeginTx for txQueries will simply call the Begin, starting a pseudo nested transaction.
// the opts will be ignored
func (v *txQueries) BeginTx(ctx context.Context, opts ...func(*pgx.TxOptions)) (pgx.Tx, error) {
	return v.db.Begin(ctx)
}

// Close is a no-op. this is here to implement Dbx
func (v *txQueries) Close() {
	slog.Debug("close called on txQueries, nothing to do.")
}

// RunInTxCtx implements Dbx.
func (v *txQueries) RunInTxCtx(ctx context.Context, fn func(context.Context) error) error {
	return WithCtxTx(ctx, v, fn)
}

// QueryRow implements Dbx.
func (v *txQueries) QueryRow(ctx context.Context, sql string, arguments ...any) pgx.Row {
	return v.db.QueryRow(ctx, sql, arguments...)
}

// SendBatch implements Dbx.
func (v *txQueries) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	return v.db.SendBatch(ctx, b)
}

func (v *txQueries) Commit(ctx context.Context) error {
	return v.db.Commit(ctx)
}

func (v *txQueries) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return v.db.Query(ctx, sql, args...)
}

func (v *txQueries) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return v.db.Exec(ctx, sql, args...)
}

func (v *txQueries) RunInTx(ctx context.Context, fn func(Dbx) error) error {
	return WithTx(ctx, v, fn)
}

// WithTx
//
// Deprecated: use WithTxContext
func WithTx(ctx context.Context, dbx Dbx, fn func(tx Dbx) error) error {
	return runTx(ctx, GetContextOrDefaultDbx(ctx, dbx), nil, func(tx pgx.Tx) error {
		return fn(NewTxQueries(tx))
	})
}

// WithCtxTx
//
// creates a new transaction from the dbx, and embeds it in the provided context ctx.
// it is then passed to the given function fn, which can check the context for the embedded transaction
// and use it as needed.
func WithCtxTx(ctx context.Context, dbx Dbx, fn func(context.Context) error, opts ...func(*pgx.TxOptions)) error {
	return runTx(ctx, GetContextOrDefaultDbx(ctx, dbx), opts, func(tx pgx.Tx) error {
		return fn(setContextTx(ctx, &txQueries{db: tx}))
	})
}

// runTx runs fn in a transaction. It commits if fn succeeds and rolls back if fn fails
// or panics. It logs nothing: the caller gets every error, and a rollback that fails
// after another error is joined to it.
func runTx(ctx context.Context, dbx Dbx, opts []func(*pgx.TxOptions), fn func(pgx.Tx) error) (returnErr error) {
	tx, err := dbx.BeginTx(ctx, opts...)
	if err != nil {
		return fmt.Errorf("starting transaction: %w", err)
	}
	defer func() {
		if rec := recover(); rec != nil {
			returnErr = fmt.Errorf("panic in transaction: %v\n%s", rec, debug.Stack())
			if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
				returnErr = errors.Join(returnErr, fmt.Errorf("rolling back: %w", rollbackErr))
			}
		}
	}()
	if err := fn(tx); err != nil {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
			return errors.Join(err, fmt.Errorf("rolling back: %w", rollbackErr))
		}
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("committing transaction: %w", err)
	}
	return nil
}
