package mailer

import "github.com/tkahng/playground/internal/conf"

type Message struct {
	From    string
	To      string
	Subject string
	Body    string
}

type Mailer interface {
	Send(message *Message) error
}

// NewMailer returns a mailer that sends emails, or only logs them when SMTP_ENABLED is false.
func NewMailer(cfg conf.SmtpConfig) Mailer {
	if !cfg.SmtpEnabled {
		return &LogMailer{}
	}
	return NewSmtpMailer(cfg)
}
