package notify

import (
	"bufio"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSMTP is a one-connection SMTP server on the loopback interface.
type fakeSMTP struct {
	addr string
	mu   sync.Mutex
	cmds []string
	data string
}

// startFakeSMTP listens on a free port and runs handle for the first connection.
func startFakeSMTP(t *testing.T, handle func(f *fakeSMTP, c net.Conn)) *fakeSMTP {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	f := &fakeSMTP{addr: l.Addr().String()}
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		handle(f, c)
	}()
	return f
}

// talk speaks a plain SMTP dialogue without STARTTLS or AUTH and records the commands and the message.
func talk(f *fakeSMTP, c net.Conn) {
	w := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
	r := bufio.NewReader(c)
	w("220 fake ready")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		f.mu.Lock()
		f.cmds = append(f.cmds, line)
		f.mu.Unlock()
		switch cmd := strings.ToUpper(line); {
		case strings.HasPrefix(cmd, "EHLO"):
			w("250-fake")
			w("250 AUTH PLAIN")
		case strings.HasPrefix(cmd, "DATA"):
			w("354 go")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			f.mu.Lock()
			f.data = b.String()
			f.mu.Unlock()
			w("250 queued")
		case strings.HasPrefix(cmd, "AUTH"):
			w("235 welcome")
		case strings.HasPrefix(cmd, "QUIT"):
			w("221 bye")
			return
		default:
			w("250 ok")
		}
	}
}

func TestMailerSendOverSMTP(t *testing.T) {
	t.Parallel()
	f := startFakeSMTP(t, talk)
	m := Mailer{Addr: f.addr, From: "bot@test.dev", To: "gustavo@test.dev"}
	if err := m.Send("Assunto", "<p>oi</p>", "oi"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.Contains(f.data, "Subject: Assunto") {
		t.Errorf("message = %q", f.data)
	}
	if !strings.Contains(strings.Join(f.cmds, "|"), "MAIL FROM:<bot@test.dev>") {
		t.Errorf("commands = %v", f.cmds)
	}
}

func TestMailerSendTimesOutOnAStalledServer(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	f := startFakeSMTP(t, func(_ *fakeSMTP, c net.Conn) {
		_, _ = c.Write([]byte("220 fake ready\r\n"))
		<-release // never answers EHLO
	})
	m := Mailer{Addr: f.addr, From: "bot@test.dev", To: "gustavo@test.dev", Deadline: 200 * time.Millisecond}
	start := time.Now()
	if err := m.Send("x", "h", "t"); err == nil {
		t.Fatal("want a timeout error")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Send took %v, want about the 200ms deadline", d)
	}
}

func TestMailerSendDialFailure(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close() // nothing listens here any more
	m := Mailer{Addr: addr, From: "bot@test.dev", To: "gustavo@test.dev", DialTimeout: time.Second}
	if err := m.Send("x", "h", "t"); err == nil {
		t.Fatal("want a dial error")
	}
}

func TestMailerRefusesPasswordOverPlainConnectionToRemoteHost(t *testing.T) {
	t.Parallel()
	f := startFakeSMTP(t, talk)
	m := Mailer{
		Addr: "smtp.remote.example:587", User: "bot", Password: "pw", From: "bot@test.dev", To: "g@test.dev",
		// The name looks remote but the connection goes to the fake server on the loopback interface.
		dial: func(d *net.Dialer, _, _ string) (net.Conn, error) { return d.Dial("tcp", f.addr) },
	}
	err := m.Send("x", "h", "t")
	if err == nil || !strings.Contains(err.Error(), "unencrypted") {
		t.Errorf("err = %v, want a refusal to send the password unencrypted", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.cmds {
		if strings.HasPrefix(strings.ToUpper(c), "AUTH") {
			t.Errorf("AUTH was sent: %q", c)
		}
	}
}

func TestMailerAuthenticatesOnLoopback(t *testing.T) {
	t.Parallel()
	f := startFakeSMTP(t, talk)
	m := Mailer{Addr: f.addr, User: "bot", Password: "pw", From: "bot@test.dev", To: "g@test.dev"}
	if err := m.Send("x", "h", "t"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.Contains(strings.ToUpper(strings.Join(f.cmds, "|")), "AUTH PLAIN") {
		t.Errorf("commands = %v, want AUTH PLAIN", f.cmds)
	}
}
