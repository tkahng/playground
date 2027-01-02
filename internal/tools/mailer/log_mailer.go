package mailer

import (
	"html"
	"log/slog"
)

// LogMailer writes emails to the log instead of sending them. That includes their sign-in links
// and codes, so that people can sign up and reset passwords without a mail server.
type LogMailer struct {
}

// Send implements Mailer.
func (l *LogMailer) Send(message *Message) error {
	slog.Info("email not sent, only logged",
		slog.String("to", message.To),
		slog.String("subject", message.Subject),
		// Unescaped, so that links can be copied.
		slog.String("body", html.UnescapeString(message.Body)),
	)
	return nil
}

var _ Mailer = (*LogMailer)(nil)
