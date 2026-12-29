package sse_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// clientBuffer is how many messages wait for a connection that is busy writing.
const clientBuffer = 32

// finishes fails the test if fn doesn't return, instead of hanging the whole test run. The time is
// only a limit for a blocked call: a working one returns at once.
func finishes(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s is blocked", what)
	}
}

// One connection that stops reading must not hold up the others, or the jobs that send. It is
// closed instead, so that the browser connects again and loads what it missed.
func TestManager_ClosesFullConnectionWithoutWaiting(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := sse.NewManager(slog.Default())
	go m.Run(ctx)

	// A connection that hangs while it writes its first message, until the test lets it fail.
	writing, fail := make(chan struct{}), make(chan struct{})
	stalled := sse.NewClient("room", func(any) error {
		close(writing)
		<-fail
		return errors.New("connection lost")
	}, slog.Default(), nil)
	stalledCtx, stalledCancel := context.WithCancel(ctx)
	m.RegisterClient(stalledCtx, stalledCancel, stalled)

	// Its writer runs as it does in ServeSSE, and removes the connection when it ends.
	removed := make(chan struct{})
	go func() {
		stalled.WriteForever(stalledCtx, m.UnregisterClient, time.Hour)
		close(removed)
	}()

	// The first message is being written, and the next ones fill the buffer.
	require.NoError(t, m.Send("room", "first"))
	<-writing
	for range clientBuffer {
		require.NoError(t, m.Send("room", "waiting"))
	}
	require.NoError(t, stalledCtx.Err(), "a connection that still has room stays open")

	// A second connection on the same channel, which reads what it gets.
	received := make(chan any, 1)
	healthy := sse.NewClient("room", func(data any) error {
		received <- data
		return nil
	}, slog.Default(), nil)
	healthyCtx, healthyCancel := context.WithCancel(ctx)
	defer healthyCancel()
	m.RegisterClient(healthyCtx, healthyCancel, healthy)
	go healthy.WriteForever(healthyCtx, m.UnregisterClient, time.Hour)

	// This message doesn't fit. The connection breaks at the same moment, so it can be gone before
	// the message or after it. Both must end.
	sent := make(chan struct{})
	go func() {
		_ = m.Send("room", "too much")
		close(sent)
	}()
	close(fail)
	finishes(t, "sending and closing", func() {
		<-sent
		<-removed
	})

	// Only the full connection was closed. The other one got the message.
	assert.Error(t, stalledCtx.Err())
	assert.NoError(t, healthyCtx.Err())
	finishes(t, "the healthy connection", func() { assert.Equal(t, "too much", <-received) })

	// The manager still works: it lists only the open connection and reaches it.
	assert.Equal(t, []sse.Client{healthy}, m.Clients())
	finishes(t, "sending to everyone", func() {
		assert.NoError(t, m.SendAll("later"))
		assert.Equal(t, "later", <-received)
	})
}

// A connection can fill up more than once before it is gone, close twice, and be sent to after it
// closed. None of these may block or panic.
func TestManager_ClosingAConnectionIsRepeatable(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := sse.NewManager(slog.Default())
	go m.Run(ctx)

	// A connection whose writer has already ended, so nothing empties its buffer.
	client := sse.NewClient("room", func(any) error { return nil }, slog.Default(), nil)
	clientCtx, clientCancel := context.WithCancel(ctx)
	m.RegisterClient(clientCtx, clientCancel, client)

	finishes(t, "closing", func() {
		// Every message after the buffer is full closes the connection again.
		for range clientBuffer {
			assert.NoError(t, m.Send("room", "waiting"))
		}
		assert.Error(t, m.Send("room", "too much"))
		assert.Error(t, m.SendAll("too much"))
		assert.Error(t, clientCtx.Err())

		// Remove it twice, then send to the empty channel.
		m.UnregisterClient(client)
		m.UnregisterClient(client)
		assert.NoError(t, m.Send("room", "nobody listens"))
		assert.Empty(t, m.Clients())
	})
}

// Jobs keep sending while the app stops and connections come and go. Everything must end. Run with
// -race, this also checks that these calls may overlap.
func TestManager_StopsWhileSending(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := sse.NewManager(slog.Default())
	stopped := make(chan struct{})
	go func() {
		m.Run(ctx)
		close(stopped)
	}()

	// Eight connections that never read, so all of them fill up, each with its own sender. The
	// manager stops while they send.
	finishes(t, "stopping", func() {
		var wg sync.WaitGroup
		for range 8 {
			client := sse.NewClient("room", func(any) error { return nil }, slog.Default(), nil)
			clientCtx, clientCancel := context.WithCancel(ctx)
			m.RegisterClient(clientCtx, clientCancel, client)
			wg.Go(func() {
				for range 2 * clientBuffer {
					_ = m.Send("room", "message")
				}
				m.UnregisterClient(client)
			})
		}
		cancel()
		<-stopped
		wg.Wait()
	})

	// Nothing is left, and sending is still safe.
	assert.Empty(t, m.Clients())
	assert.NoError(t, m.Send("room", "after the stop"))
}
