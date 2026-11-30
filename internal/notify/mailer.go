package notify

import (
	"bytes"
	"crypto/tls"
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

const (
	// dialTimeout is how long connecting to the SMTP server may take.
	dialTimeout = 10 * time.Second
	// sendDeadline is how long a whole SMTP conversation may take.
	sendDeadline = 30 * time.Second
)

// SendFunc has the signature of smtp.SendMail. Tests replace it.
type SendFunc func(addr string, a smtp.Auth, from string, to []string, msg []byte) error

// Mailer sends the digest over SMTP. The default send function dials with a
// timeout, puts a deadline on the whole conversation and upgrades the
// connection with STARTTLS when the server offers it; PlainAuth additionally
// refuses to send the password over an unencrypted connection to a remote
// host.
type Mailer struct {
	Addr     string
	User     string
	Password string
	From     string
	// SendFunc delivers the message; nil means the built-in sender with the timeouts below.
	SendFunc SendFunc
	// DialTimeout limits connecting to the server; zero means 10 seconds.
	DialTimeout time.Duration
	// Deadline limits the whole conversation; zero means 30 seconds.
	Deadline time.Duration
	// dial connects to the server; tests replace it. It receives the dialer already set up.
	dial func(d *net.Dialer, network, addr string) (net.Conn, error)
	// Now returns the Date header time; nil means time.Now.
	Now func() time.Time
}

// Send delivers a multipart/alternative message with a plain-text part and an
// HTML part to the single address to. The subject, From and to must be free of
// line breaks; to is checked on every call.
func (m Mailer) Send(to, subject, htmlBody, textBody string) error {
	if strings.ContainsAny(subject, "\r\n") {
		return errors.New("notify: subject contains a line break")
	}
	from, err := parseAddress(m.From)
	if err != nil {
		return fmt.Errorf("notify: from address: %w", err)
	}
	rcpt, err := parseAddress(to)
	if err != nil {
		return errors.New("notify: invalid recipient address")
	}

	now := time.Now
	if m.Now != nil {
		now = m.Now
	}
	msg, err := buildMessage(from, rcpt, subject, htmlBody, textBody, now())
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
	send := m.sendSMTP
	if m.SendFunc != nil {
		send = m.SendFunc
	}
	if err := send(m.Addr, auth, from.Address, []string{rcpt.Address}, msg); err != nil {
		return fmt.Errorf("notify: send digest: %w", err)
	}
	return nil
}

// sendSMTP delivers msg to addr. The connection has a dial timeout and an overall deadline, and is upgraded
// with STARTTLS when the server offers it.
func (m Mailer) sendSMTP(addr string, a smtp.Auth, from string, to []string, msg []byte) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("smtp address: %w", err)
	}
	dialTO, deadline := m.DialTimeout, m.Deadline
	if dialTO <= 0 {
		dialTO = dialTimeout
	}
	if deadline <= 0 {
		deadline = sendDeadline
	}
	d := &net.Dialer{Timeout: dialTO}
	var conn net.Conn
	if m.dial != nil {
		conn, err = m.dial(d, "tcp", addr)
	} else {
		conn, err = d.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	if err := conn.SetDeadline(time.Now().Add(deadline)); err != nil {
		_ = conn.Close()
		return fmt.Errorf("set deadline: %w", err)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("greeting: %w", err)
	}
	defer func() { _ = c.Close() }()
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("starttls: %w", err)
		}
	}
	if a != nil {
		if err := c.Auth(a); err != nil {
			return err
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, rcpt := range to {
		if err := c.Rcpt(rcpt); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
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
