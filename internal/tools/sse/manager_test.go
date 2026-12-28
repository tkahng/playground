package sse_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/tkahng/playground/internal/tools/sse"
)

func TestManager_IsChannelConnected_FalseWhenEmpty(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := sse.NewManager(slog.Default())
	go m.Run(ctx)

	assert.False(t, m.IsChannelConnected("player_id:some-id"))
}

func TestManager_IsChannelConnected_TrueAfterRegister(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := sse.NewManager(slog.Default())
	go m.Run(ctx)

	clientCtx, clientCancel := context.WithCancel(ctx)
	client := sse.NewClient("player_id:abc", func(any) error { return nil }, slog.Default(), nil)
	m.RegisterClient(clientCtx, clientCancel, client)

	assert.True(t, m.IsChannelConnected("player_id:abc"))
	// Different channel must not match.
	assert.False(t, m.IsChannelConnected("player_id:xyz"))

	// UnregisterClient blocks until the manager has processed the removal,
	// so no sleep is needed before the subsequent assertion.
	clientCancel()
	m.UnregisterClient(client)

	assert.False(t, m.IsChannelConnected("player_id:abc"))
}

func TestManager_IsChannelConnected_FalseAfterUnregister(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := sse.NewManager(slog.Default())
	go m.Run(ctx)

	clientCtx, clientCancel := context.WithCancel(ctx)
	client := sse.NewClient("player_id:test", func(any) error { return nil }, slog.Default(), nil)
	m.RegisterClient(clientCtx, clientCancel, client)
	assert.True(t, m.IsChannelConnected("player_id:test"))

	clientCancel()
	m.UnregisterClient(client)

	assert.False(t, m.IsChannelConnected("player_id:test"))
}

func TestManager_IsChannelConnected_TrueWhileOneOfTwoClientsConnected(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := sse.NewManager(slog.Default())
	go m.Run(ctx)

	const channel = "player_id:multi"
	noop := func(any) error { return nil }

	ctx1, cancel1 := context.WithCancel(ctx)
	c1 := sse.NewClient(channel, noop, slog.Default(), nil)
	m.RegisterClient(ctx1, cancel1, c1)

	ctx2, cancel2 := context.WithCancel(ctx)
	c2 := sse.NewClient(channel, noop, slog.Default(), nil)
	m.RegisterClient(ctx2, cancel2, c2)

	assert.True(t, m.IsChannelConnected(channel))

	// Remove first client — channel still has c2.
	cancel1()
	m.UnregisterClient(c1)
	assert.True(t, m.IsChannelConnected(channel))

	// Remove second client — channel is now empty.
	cancel2()
	m.UnregisterClient(c2)
	assert.False(t, m.IsChannelConnected(channel))
}

// Streams end after the manager when the app stops, and must not wait for it.
func TestManager_DoesNotBlockClientsAfterStop(t *testing.T) {
	// Start the manager. stopped tells us when Run has returned.
	ctx, cancel := context.WithCancel(context.Background())
	m := sse.NewManager(slog.Default())
	stopped := make(chan struct{})
	go func() {
		m.Run(ctx)
		close(stopped)
	}()

	// Connect one stream, then stop the manager as the app does.
	open := sse.NewClient("open", func(any) error { return nil }, slog.Default(), nil)
	openCtx, openCancel := context.WithCancel(context.Background())
	m.RegisterClient(openCtx, openCancel, open)
	cancel()
	<-stopped

	assert.Error(t, openCtx.Err(), "stopping ends open streams")

	// Nothing answers the manager's channels now. The open stream still has to disconnect, and a
	// request that was already on its way may still connect.
	late := sse.NewClient("late", func(any) error { return nil }, slog.Default(), nil)
	lateCtx, lateCancel := context.WithCancel(context.Background())
	defer lateCancel()

	// Both calls run in the background, so that a blocked one fails the test instead of hanging it.
	done := make(chan struct{})
	go func() {
		m.UnregisterClient(open)
		m.RegisterClient(lateCtx, lateCancel, late)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("client is blocked by the stopped manager")
	}

	assert.Error(t, lateCtx.Err(), "a stream opened after the stop ends at once")
}
