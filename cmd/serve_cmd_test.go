package cmd

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/tools/sse"
	"github.com/tkahng/playground/internal/userreaction"
)

// startTestServer runs the app's server with a short time limit, and returns its address.
func startTestServer(t *testing.T, handler http.Handler, limit time.Duration) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := newServer(listener.Addr().String(), handler, limit)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return listener.Addr().String()
}

// Notification streams stay open for as long as the page does, so the time limit for requests must
// not end them. This connects through the whole app, as a browser does.
func TestNewServer_KeepsStreamsOpen(t *testing.T) {
	t.Parallel()

	// The app, with the part that delivers messages to open streams. It needs no database.
	app := core.NewTestBaseApp(conf.ZeroEnvConfig(), &database.Queries{})
	go app.SseManager().Run(t.Context())
	api := apis.NewAppApiWithRouter(app)
	api.RegisterRoutes()
	const limit = 300 * time.Millisecond
	address := startTestServer(t, api.Router(), limit)

	// A page opens the public stream, and waits until it is connected. The ten seconds only end the
	// test if the message never comes.
	client := http.Client{Timeout: 10 * time.Second}
	res, err := client.Get("http://" + address + "/api/user-reactions/sse")
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Eventually(t, func() bool {
		return app.SseManager().IsChannelConnected(sse.UserReactionsChannel)
	}, 5*time.Second, time.Millisecond)

	// Long after the limit, the stream is still connected.
	time.Sleep(3 * limit)
	require.True(t, app.SseManager().IsChannelConnected(sse.UserReactionsChannel), "the stream was cut off")

	// A message sent now still arrives.
	require.NoError(t, app.SseManager().Send(sse.UserReactionsChannel, &userreaction.LatestUserReactionStatsSseEvent{}))
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "event: latest_user_reaction_stats\n", line)
}

// A client that sends its request too slowly is cut off, so that it can't keep a connection busy.
func TestNewServer_CutsOffSlowRequests(t *testing.T) {
	t.Parallel()

	// readErr receives what the handler gets when it reads the body.
	readErr := make(chan error, 1)
	address := startTestServer(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		readErr <- err
	}), 200*time.Millisecond)

	// Announce ten bytes, but send only one.
	conn, err := net.Dial("tcp", address)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	_, err = io.WriteString(conn, "POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 10\r\n\r\n1")
	require.NoError(t, err)

	// The server stops waiting. Without a limit it would wait for as long as the client stays.
	select {
	case err := <-readErr:
		assert.ErrorIs(t, err, os.ErrDeadlineExceeded)
	case <-time.After(5 * time.Second):
		t.Fatal("the server is still waiting for the request")
	}
}

// A client that doesn't read its response is cut off too.
func TestNewServer_CutsOffSlowReaders(t *testing.T) {
	t.Parallel()

	// A response that never ends. It only stops when writing fails, which writeErr receives.
	writeErr := make(chan error, 1)
	address := startTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for {
			if _, err := w.Write(make([]byte, 1<<20)); err != nil {
				writeErr <- err
				return
			}
		}
	}), 200*time.Millisecond)

	// Ask for the response, but never read it.
	conn, err := net.Dial("tcp", address)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	_, err = io.WriteString(conn, "GET / HTTP/1.1\r\nHost: localhost\r\n\r\n")
	require.NoError(t, err)

	// The server stops writing.
	select {
	case err := <-writeErr:
		assert.ErrorIs(t, err, os.ErrDeadlineExceeded)
	case <-time.After(5 * time.Second):
		t.Fatal("the server is still writing the response")
	}
}

// A connection that never finishes its request headers, or that sends nothing more, is closed after
// its own shorter limit. Both are too long to wait for here, so this only checks that they are set.
func TestNewServer_LimitsHeadersAndIdleConnections(t *testing.T) {
	t.Parallel()
	server := newServer("", nil, requestLimit)
	assert.Positive(t, server.ReadHeaderTimeout)
	assert.Positive(t, server.IdleTimeout)
}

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
