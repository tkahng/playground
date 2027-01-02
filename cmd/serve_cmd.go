package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/core"
	database "github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/shared"
	appOtel "github.com/tkahng/playground/internal/tools/otel"
)

var port int

func NewServeCmd() *cobra.Command {
	serveCmd := &cobra.Command{
		Use:   "serve",
		Short: "Start the HTTP server",
		Long:  `Starts the HTTP server on a specified port`,
		Run: func(cmd *cobra.Command, args []string) {
			if err := Run2(); err != nil {
				fmt.Fprintf(os.Stderr, "%s\n", err)
				os.Exit(1)
			}
		},
	}
	serveCmd.Flags().IntVarP(&port, "port", "p", 8080, "Port to listen on")
	return serveCmd
}

func migrate(dbUrl string) error {
	mConfig := database.MigratorConfig{
		DatabaseURL: dbUrl,
	}
	migrator := database.NewMigrator(&mConfig)
	return migrator.CreateAndMigrate()
}

func Run2() error {
	firstCtx, firstCancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	defer firstCancel()

	opts := conf.AppConfigGetter()

	if opts.OtelEnabled {
		otelShutdown, err := appOtel.Setup(firstCtx, "playground", "1.0.0")
		if err != nil {
			slog.Warn("otel setup failed, continuing without telemetry", slog.Any("error", err))
		} else {
			defer func() {
				shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := otelShutdown(shutCtx); err != nil {
					slog.Warn("otel shutdown error", slog.Any("error", err))
				}
			}()
		}
	}
	// migrate database
	if err := migrate(opts.Db.GetDatabaseURL()); err != nil {
		return err
	}

	app := core.NewApp(opts)
	if err := app.Adapter().Rbac().SyncTeamRolePermissions(firstCtx, shared.KnownTeamRolePermissionsMap); err != nil {
		return fmt.Errorf("sync team role permissions: %w", err)
	}
	appApi := apis.NewAppApiWithRouter(app)
	appApi.RegisterRoutes()
	if port == 0 {
		port = 8080
	}

	httpServer := newServer(fmt.Sprintf("0.0.0.0:%d", port), appApi.Router(), requestLimit)
	serverShutdownErr := make(chan error, 1)

	go func() {
		quit := make(chan os.Signal, 1)
		signal.Notify(quit, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)

		quitSignal := <-quit
		signal.Stop(quit)
		slog.Info(fmt.Sprintf("quit signal: %q received. starting graceful shutdown\n", quitSignal.String()), slog.String("signal", quitSignal.String()))
		firstCancel()
		serverShutdownErr <- shutdown(httpServer, appApi.App().Close, shutdownWait)
	}()

	app.RunBackgroundProcesses(firstCtx)

	if off := opts.FeaturesOff(); len(off) > 0 {
		slog.Warn("optional features are off, by choice or because settings are missing", slog.Any("features", off))
	}
	slog.Info("starting server", slog.Int("port", port))

	if err := httpServer.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	if err := <-serverShutdownErr; err != nil {
		return err
	}

	return nil
}

// requestLimit is how long a request may take, from its headers to the end of the response. It is
// long enough for AI answers. Uploads have their own limit, and notification streams stay open:
// each message they send gets a new one.
const requestLimit = 2 * time.Minute

// newServer creates the HTTP server, which cuts off clients that are too slow.
func newServer(addr string, handler http.Handler, limit time.Duration) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       limit,
		WriteTimeout:      limit,
		// Longer than the 90 seconds that proxies usually keep an unused connection, so that they
		// don't send a request on one that is just being closed.
		IdleTimeout: 2 * time.Minute,
	}
}

// shutdownWait is how long open requests get to finish. Docker kills the app 10 seconds after
// asking it to stop, so some of that time is left for the running job.
const shutdownWait = 7 * time.Second

// shutdown lets open requests finish before it closes the app. Requests that take longer than wait
// are cut off, because closing the app waits for the database connections they hold.
func shutdown(server *http.Server, closeApp func(), wait time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()

	err := server.Shutdown(ctx)
	if err != nil {
		err = errors.Join(err, server.Close())
	}
	closeApp()
	return err
}
