// Package testdb gives each test its own Postgres database.
//
// One container is started per test binary. Its template database holds the
// migrations and any data seeded by [Main], and every test uses a clone of it.
package testdb

import (
	"context"
	"fmt"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/amacneil/dbmate/v2/pkg/driver/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/tools/logger"
	"github.com/tkahng/playground/internal/tools/security"
)

const (
	image    = "tkahng/postgres:18" // PostgreSQL 18 with PostGIS
	template = "playground_test"
	user     = "postgres"
	password = "postgres"
)

// clone is a copy of the template with its own connection pool.
type clone struct {
	name string
	db   *database.Queries
}

var (
	startOnce sync.Once
	config    conf.DBConfig
	admin     *pgxpool.Pool // connected to the "postgres" database

	idleMu sync.Mutex
	idle   []*clone
)

// Main runs each seed on the template database, then the tests. Call it from TestMain
// to add data that every test in the package needs. Every database in the package starts
// with that data, so tests that count rows must allow for it.
//
// Starting the container sets the DATABASE_* variables for the whole test binary. Tests
// must not change them.
func Main(m *testing.M, seed ...func(ctx context.Context, db database.Dbx) error) {
	start()
	if err := seedTemplate(context.Background(), seed); err != nil {
		panic(fmt.Sprintf("seed test database: %v", err))
	}
	os.Exit(m.Run())
}

// WithTx runs fn in a transaction that is rolled back. Tests that run at the same time
// use different databases, so it is safe in parallel tests. now() does not advance.
func WithTx(t *testing.T, fn func(ctx context.Context, db database.Dbx)) {
	t.Helper()
	start()
	ctx := context.Background()
	c := borrow(t, ctx)
	tx, err := c.db.BeginTx(ctx)
	if err != nil {
		c.drop(t, ctx)
		t.Fatalf("begin test transaction: %v", err)
	}
	defer func() {
		err := tx.Rollback(ctx)
		if err != nil {
			t.Logf("roll back test transaction: %v", err)
		}
		// A failed test may have left something running, so don't reuse its database.
		if err != nil || t.Failed() {
			c.drop(t, ctx)
			return
		}
		giveBack(c)
	}()
	defer failOnPanic(t)
	fn(ctx, database.NewTxQueries(tx))
}

// WithClone runs fn with a database of its own, which is dropped afterwards. Use it for
// tests that commit, need several connections or need now() to advance.
func WithClone(t *testing.T, fn func(ctx context.Context, db database.Dbx)) {
	t.Helper()
	start()
	ctx := context.Background()
	c := newClone(t, ctx)
	defer c.drop(t, ctx)
	defer failOnPanic(t)
	fn(ctx, c.db)
}

// FailInserts makes every insert into table fail until the transaction is rolled back. In
// a [WithClone] test, where nothing is rolled back, that is until the test ends. The table
// name includes its schema, as in "billing.stripe_customers".
func FailInserts(t testing.TB, db database.Dbx, table string) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `create or replace function public.fail_insert() returns trigger language plpgsql as
		$$ begin raise exception 'insert refused by test'; end $$`); err != nil {
		t.Fatalf("create failing trigger function: %v", err)
	}
	name := pgx.Identifier(strings.Split(table, ".")).Sanitize()
	if _, err := db.Exec(ctx, "create trigger fail_insert before insert on "+name+
		" for each statement execute function public.fail_insert()"); err != nil {
		t.Fatalf("make inserts into %s fail: %v", table, err)
	}
}

// WaitUntilBlocked waits until n connections to db's database are waiting for a lock. It
// reports whether that happened, and fails the test if it didn't.
//
// It counts waits for any lock. Use it in a [WithClone] test, whose database has no other
// users, and where only the calls being tested can wait.
func WaitUntilBlocked(t testing.TB, db database.Dbx, n int) bool {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var blocked int
		if err := db.QueryRow(context.Background(), `select count(*) from pg_stat_activity
			where datname = current_database() and wait_event_type = 'Lock'`).Scan(&blocked); err != nil {
			t.Errorf("count blocked connections: %v", err)
			return false
		}
		if blocked >= n {
			return true
		}
		if time.Now().After(deadline) {
			t.Errorf("%d connections are waiting for a lock, want %d", blocked, n)
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// failOnPanic fails only the current test, so that the rest of the package still runs.
func failOnPanic(t *testing.T) {
	if r := recover(); r != nil {
		t.Fatalf("panic: %v\n%s", r, debug.Stack())
	}
}

func borrow(t *testing.T, ctx context.Context) *clone {
	t.Helper()
	idleMu.Lock()
	if n := len(idle); n > 0 {
		c := idle[n-1]
		idle = idle[:n-1]
		idleMu.Unlock()
		return c
	}
	idleMu.Unlock()
	return newClone(t, ctx)
}

func giveBack(c *clone) {
	idleMu.Lock()
	defer idleMu.Unlock()
	idle = append(idle, c)
}

func newClone(t *testing.T, ctx context.Context) *clone {
	t.Helper()
	cfg := config
	cfg.Db = template + "_" + security.RandomString(16)
	if err := database.CreateDatabaseWithTemplate(ctx, admin, cfg.Db, template); err != nil {
		t.Fatalf("clone test database: %v", err)
	}
	db, err := database.CreateNewQueriesContext(ctx, cfg.GetDatabaseURL())
	if err != nil {
		t.Fatalf("connect to cloned database: %v", err)
	}
	return &clone{name: cfg.Db, db: db}
}

func (c *clone) drop(t *testing.T, ctx context.Context) {
	t.Helper()
	c.db.Close()
	if err := database.DeleteDatabase(ctx, admin, c.name); err != nil {
		t.Errorf("drop cloned database: %v", err)
	}
}

// seedTemplate closes its connections before returning, because Postgres can't clone a
// database that is in use.
func seedTemplate(ctx context.Context, seed []func(context.Context, database.Dbx) error) error {
	if len(seed) == 0 {
		return nil
	}
	db, err := database.CreateNewQueriesContext(ctx, config.GetDatabaseURL())
	if err != nil {
		return err
	}
	defer db.Close()
	for _, fn := range seed {
		if err := fn(ctx, db); err != nil {
			return err
		}
	}
	return nil
}

func start() {
	startOnce.Do(func() {
		if err := startContainer(context.Background()); err != nil {
			panic(fmt.Sprintf("start test database: %v", err))
		}
	})
}

// startContainer starts Postgres, migrates the template and points the DATABASE_*
// variables at it, which conf reads. The container is removed when the process exits.
func startContainer(ctx context.Context) error {
	_ = logger.GetDefaultLogger()
	ctr, err := tcpostgres.Run(ctx, image,
		tcpostgres.WithDatabase(template),
		tcpostgres.WithUsername(user),
		tcpostgres.WithPassword(password),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
		),
	)
	if err != nil {
		return err
	}
	host, err := ctr.Host(ctx)
	if err != nil {
		return err
	}
	port, err := ctr.MappedPort(ctx, "5432")
	if err != nil {
		return err
	}
	for key, value := range map[string]string{
		"DATABASE_HOST":     host,
		"DATABASE_PORT":     port.Port(),
		"DATABASE_USER":     user,
		"DATABASE_PASSWORD": password,
		"DATABASE_DB":       template,
		"DATABASE_SSL":      "disable",
	} {
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	config = conf.ZeroEnvConfig().Db

	migrator := database.NewMigrator(&database.MigratorConfig{
		DatabaseURL:    config.GetDatabaseURL(),
		AutoDumpSchema: false,
	})
	if err := migrator.CreateAndMigrate(); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	adminConfig := config
	adminConfig.Db = "postgres"
	admin, err = database.CreatePool(ctx, adminConfig.GetDatabaseURL())
	return err
}
