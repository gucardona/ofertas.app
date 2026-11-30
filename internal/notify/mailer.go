package notify

import (
	"bytes"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"
)

// SendFunc has the signature of smtp.SendMail. Tests replace it.
type SendFunc func(addr string, a smtp.Auth, from string, to []string, msg []byte) error

// Mailer sends the digest over SMTP. The default send function is
// smtp.SendMail, which upgrades the connection with STARTTLS when the server
// offers it; PlainAuth additionally refuses to send the password over an
// unencrypted connection to a remote host.
type Mailer struct {
	Addr     string
	User     string
	Password string
	From     string
	To       string
	// SendFunc delivers the message; nil means smtp.SendMail.
	SendFunc SendFunc
	// Now returns the Date header time; nil means time.Now.
	Now func() time.Time
}

// Send delivers a multipart/alternative message with a plain-text part and an
// HTML part. The subject, From and To must be free of line breaks.
func (m Mailer) Send(subject, htmlBody, textBody string) error {
	if strings.ContainsAny(subject, "\r\n") {
		return errors.New("notify: subject contains a line break")
	}
	from, err := parseAddress(m.From)
	if err != nil {
		return fmt.Errorf("notify: from address: %w", err)
	}
	to, err := parseAddress(m.To)
	if err != nil {
		return fmt.Errorf("notify: to address: %w", err)
	}

	now := time.Now
	if m.Now != nil {
		now = m.Now
	}
	msg, err := buildMessage(from, to, subject, htmlBody, textBody, now())
	if err != nil {
		return err
	}

	var auth smtp.Auth
	if m.User != "" {
		host, _, err := net.SplitHostPort(m.Addr)
		if err != nil {
			return fmt.Errorf("notify: smtp address: %w", err)
		}
		auth = smtp.PlainAuth("", m.User, m.Password, host)
	}
	send := smtp.SendMail
	if m.SendFunc != nil {
		send = m.SendFunc
	}
	if err := send(m.Addr, auth, from.Address, []string{to.Address}, msg); err != nil {
		return fmt.Errorf("notify: send digest: %w", err)
	}
	return nil
}

// parseAddress parses one e-mail address and rejects line breaks.
func parseAddress(s string) (*mail.Address, error) {
	if strings.ContainsAny(s, "\r\n") {
		return nil, errors.New("line break in address")
	}
	return mail.ParseAddress(s)
}

// buildMessage assembles the RFC 5322 message with CRLF line endings.
func buildMessage(from, to *mail.Address, subject, htmlBody, textBody string, now time.Time) ([]byte, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	// Plain text first: clients show the last part they support.
	for _, p := range []struct{ ctype, content string }{
		{"text/plain", textBody},
		{"text/html", htmlBody},
	} {
		w, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.ctype + "; charset=UTF-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, fmt.Errorf("notify: build message: %w", err)
		}
		qp := quotedprintable.NewWriter(w)
		if _, err := qp.Write([]byte(p.content)); err != nil {
			return nil, fmt.Errorf("notify: build message: %w", err)
		}
		if err := qp.Close(); err != nil {
			return nil, fmt.Errorf("notify: build message: %w", err)
		}
	}
	if err := mw.Close(); err != nil {
		return nil, fmt.Errorf("notify: build message: %w", err)
	}

	var msg bytes.Buffer
	headers := []struct{ k, v string }{
		{"From", from.String()},
		{"To", to.String()},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", now.Format(time.RFC1123Z)},
		{"MIME-Version", "1.0"},
		{"Content-Type", "multipart/alternative; boundary=" + mw.Boundary()},
	}
	for _, h := range headers {
		msg.WriteString(h.k + ": " + h.v + "\r\n")
	}
	msg.WriteString("\r\n")
	msg.Write(body.Bytes())
	return msg.Bytes(), nil
}
