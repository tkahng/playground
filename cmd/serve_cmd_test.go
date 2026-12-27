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

func TestShutdown_WaitsForOpenRequests(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte("saved"))
	}))
	defer server.Close()
	defer server.CloseClientConnections()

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
	<-started

	closed := false
	require.NoError(t, shutdown(server.Config, func() { closed = true }, 5*time.Second))
	assert.True(t, closed)
	assert.Equal(t, "saved", <-body)
}

func TestShutdown_ClosesAppWhenRequestTakesTooLong(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	requestEnded := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(requestEnded)
	}))
	defer server.Close()
	defer server.CloseClientConnections()
	go func() {
		if resp, err := http.Get(server.URL); err == nil {
			resp.Body.Close()
		}
	}()
	<-started

	// The app waits for its database connections, which requests hold until they end.
	closed := false
	err := shutdown(server.Config, func() {
		select {
		case <-requestEnded:
			closed = true
		case <-time.After(2 * time.Second):
		}
	}, 100*time.Millisecond)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.True(t, closed)
}
