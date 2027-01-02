package mailer

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/conf"
	"github.com/wneessen/go-mail"
)

var testMessage = &Message{
	From:    "app@example.com",
	To:      "person@example.com",
	Subject: "Verify your email address",
	Body:    `<h3>123456</h3><a href="http://localhost/confirm?token=abc&amp;token_type=verify">Confirm</a>`,
}

// fakeServer is a mail server on this machine. It accepts one connection and delivers nothing.
type fakeServer struct {
	port int
	// clientTLS makes a client trust the server's certificate.
	clientTLS *tls.Config
	// received gets everything the client sent, once it disconnects.
	received chan received
}

type received struct {
	// plain is what the client sent before the connection was encrypted, encrypted what came after.
	plain, encrypted []string
}

// encryption is how a fake server encrypts its connection.
type encryption int

const (
	noEncryption encryption = iota
	startTLS                // once the client asks for it
	fromTheStart
)

func startFakeServer(t *testing.T, encryption encryption) *fakeServer {
	t.Helper()

	// Borrow the certificate for 127.0.0.1 that the standard library has for tests.
	web := httptest.NewTLSServer(nil)
	t.Cleanup(web.Close)
	roots := x509.NewCertPool()
	roots.AddCert(web.Certificate())

	// Any free port, so never the default one.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	server := &fakeServer{
		port:      listener.Addr().(*net.TCPAddr).Port,
		clientTLS: &tls.Config{RootCAs: roots, ServerName: "127.0.0.1"},
		received:  make(chan received, 1),
	}
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		config := &tls.Config{Certificates: web.TLS.Certificates}
		if encryption == fromTheStart {
			conn = tls.Server(conn, config)
		}
		server.received <- talk(conn, encryption == startTLS, config)
	}()
	return server
}

// talk answers the client's commands until it disconnects, and returns what it sent.
func talk(conn net.Conn, offersTLS bool, config *tls.Config) received {
	var got received
	lines := &got.plain
	if _, ok := conn.(*tls.Conn); ok {
		lines = &got.encrypted
	}
	text := textproto.NewConn(conn)
	_ = text.PrintfLine("220 ready")
	for {
		line, err := text.ReadLine()
		if err != nil {
			return got
		}
		*lines = append(*lines, line)

		switch command, _, _ := strings.Cut(line, " "); command {
		case "EHLO":
			// The server offers sign-in, and encryption until the connection has it.
			_ = text.PrintfLine("250-localhost")
			if offersTLS && lines == &got.plain {
				_ = text.PrintfLine("250-STARTTLS")
			}
			_ = text.PrintfLine("250 AUTH PLAIN")
		case "STARTTLS":
			_ = text.PrintfLine("220 go ahead")
			text = textproto.NewConn(tls.Server(conn, config))
			lines = &got.encrypted
		case "AUTH":
			_ = text.PrintfLine("235 signed in")
		case "DATA":
			_ = text.PrintfLine("354 send the email")
			email, _ := io.ReadAll(text.DotReader())
			*lines = append(*lines, string(email))
			_ = text.PrintfLine("250 accepted")
		case "QUIT":
			_ = text.PrintfLine("221 bye")
		default:
			_ = text.PrintfLine("250 ok")
		}
	}
}

// Emails go to the port in the settings. They contain sign-in codes, and the client sends the mail
// account's password, so all of that must be encrypted.
func TestNewMailer_SendsEncryptedToConfiguredPort(t *testing.T) {
	t.Parallel()
	server := startFakeServer(t, startTLS)

	// The mailer as the app makes it. It only has to trust the fake server's certificate as well.
	mailer, ok := NewMailer(conf.SmtpConfig{
		Host: "127.0.0.1", Port: server.port, Username: "user", EmailPass: "password", SmtpEnabled: true,
	}).(*SmtpMailer)
	require.True(t, ok)
	require.NoError(t, mailer.client.SetTLSConfig(server.clientTLS))

	require.NoError(t, mailer.Send(testMessage))
	got := <-server.received

	// Before encryption, the client only greets the server and asks for encryption.
	require.Len(t, got.plain, 2)
	assert.Contains(t, got.plain[0], "EHLO")
	assert.Equal(t, "STARTTLS", got.plain[1])

	// The sign-in and the email come after it.
	encrypted := strings.Join(got.encrypted, "\n")
	assert.Contains(t, encrypted, "AUTH PLAIN")
	assert.Contains(t, encrypted, "RCPT TO:<person@example.com>")
	assert.Contains(t, encrypted, "123456")
}

// Mail servers expect encryption from the start on port 465, and don't offer STARTTLS there.
func TestNewMailer_EncryptsFromTheStartOnPort465(t *testing.T) {
	t.Parallel()
	server := startFakeServer(t, fromTheStart)
	mailer, ok := NewMailer(conf.SmtpConfig{
		Host: "127.0.0.1", Port: 465, Username: "user", EmailPass: "password", SmtpEnabled: true,
	}).(*SmtpMailer)
	require.True(t, ok)
	require.NoError(t, mailer.client.SetTLSConfig(server.clientTLS))

	// A test can't use port 465. The mailer has already chosen how to encrypt, so move it to the
	// fake server's port.
	require.NoError(t, mail.WithPort(server.port)(mailer.client))

	require.NoError(t, mailer.Send(testMessage))

	// Everything was encrypted, also the greeting, and the email arrived.
	got := <-server.received
	assert.Empty(t, got.plain)
	assert.Contains(t, strings.Join(got.encrypted, "\n"), "123456")
}

// If the mail server can't encrypt, sending must fail. Nothing may be sent in plain text instead.
func TestNewMailer_RefusesUnencryptedServer(t *testing.T) {
	t.Parallel()
	server := startFakeServer(t, noEncryption)

	mailer := NewMailer(conf.SmtpConfig{
		Host: "127.0.0.1", Port: server.port, Username: "user", EmailPass: "password", SmtpEnabled: true,
	})
	require.ErrorContains(t, mailer.Send(testMessage), "STARTTLS")

	// The client greeted the server and left, without a password or an email.
	got := <-server.received
	require.NotEmpty(t, got.plain)
	for _, line := range got.plain {
		assert.Regexp(t, "^(EHLO|QUIT)", line)
	}
}

// With email off, the app needs no mail server, and the log shows the email with a link that works
// when copied. Not parallel: it replaces the logger that the whole test binary shares.
func TestNewMailer_LogsEmailsWhenOff(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	// No host: a mailer that sends can't be made from these settings.
	//nolint:exhaustruct
	mailer := NewMailer(conf.SmtpConfig{SmtpEnabled: false})
	require.NoError(t, mailer.Send(testMessage))

	// The log has the recipient, the code, and the link without HTML escapes such as &amp;.
	assert.Contains(t, logs.String(), "person@example.com")
	assert.Contains(t, logs.String(), "123456")
	assert.Contains(t, logs.String(), "http://localhost/confirm?token=abc&token_type=verify")
}

// A server that was set up earlier can still have SMTP_TLS, which is no longer used. It must not
// change how emails go out on port 587, for example to encryption from the start as on port 465.
// Not parallel: it changes environment variables.
func TestNewMailer_IgnoresOldTLSSetting(t *testing.T) {
	server := startFakeServer(t, startTLS)

	// The settings are read as the app reads them, also with capitals.
	t.Setenv("SMTP_HOST", "127.0.0.1")
	t.Setenv("SMTP_PORT", "587")
	t.Setenv("SMTP_TLS", "TRUE")
	t.Setenv("SMTP_ENABLED", "TRUE")
	t.Setenv("SMTP_USERNAME", "user")
	t.Setenv("SMTP_PASSWORD", "password")
	mailer, ok := NewMailer(conf.GetConfig[conf.SmtpConfig]()).(*SmtpMailer)
	require.True(t, ok, "must send emails, not log them")
	require.NoError(t, mailer.client.SetTLSConfig(server.clientTLS))

	// A test can't use port 587, so note the address the client asks for and connect to the fake
	// server instead.
	var address string
	redirect := mail.WithDialContextFunc(func(ctx context.Context, network, asked string) (net.Conn, error) {
		address = asked
		var dialer net.Dialer
		return dialer.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", strconv.Itoa(server.port)))
	})
	require.NoError(t, redirect(mailer.client))

	require.NoError(t, mailer.Send(testMessage))
	assert.Equal(t, "127.0.0.1:587", address)

	// The client asked for STARTTLS, and sent the email only after it.
	got := <-server.received
	require.Len(t, got.plain, 2)
	assert.Equal(t, "STARTTLS", got.plain[1])
	assert.Contains(t, strings.Join(got.encrypted, "\n"), "123456")
}
