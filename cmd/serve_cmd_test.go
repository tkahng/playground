package cmd

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A deploy stops the app while people use it. A request that is already running must get its
// answer before the app closes.
func TestShutdown_WaitsForOpenRequests(t *testing.T) {
	t.Parallel()

	// started is closed when the handler starts, which unblocks the receive below.
	started := make(chan struct{})

	// A server whose request is still working when the shutdown starts.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte("saved"))
	}))
	defer server.Close()
	// If the shutdown is broken, Close would wait for the open request and hang the test.
	defer server.CloseClientConnections()

	// Send the request in the background, and keep the answer for the check at the end.
	// If the request is cut off, body is closed empty and the check fails.
	body := make(chan string, 1)
	go func() {
		defer close(body)
		resp, err := http.Get(server.URL)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		body <- string(b)
	}()

	// Only stop the server once the request is running. Otherwise there is nothing to wait for.
	<-started

	// Five seconds is more than the request needs, so the shutdown must succeed.
	closed := false
	require.NoError(t, shutdown(server.Config, func() { closed = true }, 5*time.Second))
	assert.True(t, closed)
	// The request got its whole answer, although the server was stopping.
	assert.Equal(t, "saved", <-body)
}

// A request that never finishes must not keep the app from closing. The shutdown cuts it off
// when the time is up, and then closes the app.
func TestShutdown_ClosesAppWhenRequestTakesTooLong(t *testing.T) {
	t.Parallel()

	// started is closed when the handler starts, which unblocks the receive below.
	started := make(chan struct{})
	// requestEnded is closed when the handler returns.
	requestEnded := make(chan struct{})

	// A server whose request only ends when its connection is closed.
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(requestEnded)
	}))
	defer server.Close()
	// If the shutdown is broken, Close would wait for the open request and hang the test.
	defer server.CloseClientConnections()

	// Send the request in the background, and wait until it is running.
	go func() {
		if resp, err := http.Get(server.URL); err == nil {
			resp.Body.Close()
		}
	}()
	<-started

	// Closing the real app waits for its database connections, which requests hold until they
	// end. This stand-in gives up after two seconds, and then closed stays false.
	closed := false
	err := shutdown(server.Config, func() {
		select {
		case <-requestEnded:
			closed = true
		case <-time.After(2 * time.Second):
		}
	}, 100*time.Millisecond)

	// The caller learns that the time ran out, and the app was closed after the request ended.
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.True(t, closed)
}
