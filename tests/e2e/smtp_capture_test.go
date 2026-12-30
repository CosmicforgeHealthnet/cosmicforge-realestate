package e2e

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// Local SMTP recipient fixture only. The REAL Notification SMTP adapter
// renders and sends messages; no real email delivery is certified here.
type smtpCapture struct {
	mu sync.Mutex
	// history keeps every message per recipient, oldest first.
	history map[string][]string
	addr    string
}

func startSMTPCapture(t *testing.T) *smtpCapture {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := &smtpCapture{history: map[string][]string{}, addr: l.Addr().String()}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go c.receive(conn)
		}
	}()
	return c
}

func (c *smtpCapture) receive(conn net.Conn) {
	defer conn.Close()
	p := textproto.NewConn(conn)
	_ = p.PrintfLine("220 localhost TEST SMTP")
	var recipient string
	for {
		line, err := p.ReadLine()
		if err != nil {
			return
		}
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			_ = p.PrintfLine("250 localhost")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			_ = p.PrintfLine("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			recipient = strings.Trim(strings.TrimSpace(line[len("RCPT TO:"):]), "<>")
			_ = p.PrintfLine("250 OK")
		case upper == "DATA":
			_ = p.PrintfLine("354 Send TEST message")
			raw, err := p.ReadDotBytes()
			if err != nil {
				return
			}
			msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
			if err != nil {
				return
			}
			var reader io.Reader = msg.Body
			content, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
			encoding := msg.Header.Get("Content-Transfer-Encoding")
			if strings.HasPrefix(content, "multipart/") {
				part, err := multipart.NewReader(msg.Body, params["boundary"]).NextPart()
				if err != nil {
					return
				}
				defer part.Close()
				reader = part
				encoding = part.Header.Get("Content-Transfer-Encoding")
			}
			if strings.EqualFold(encoding, "base64") {
				reader = base64.NewDecoder(base64.StdEncoding, reader)
			}
			body, err := io.ReadAll(reader)
			if err != nil {
				return
			}
			c.mu.Lock()
			c.history[recipient] = append(c.history[recipient], string(body))
			c.mu.Unlock()
			_ = p.PrintfLine("250 TEST accepted")
		case upper == "QUIT":
			_ = p.PrintfLine("221 Bye")
			return
		default:
			_ = p.PrintfLine("250 OK")
		}
	}
}

// latestMatch is the newest message to destination that matches re (other
// notifications to the same address do not hide an earlier code).
func (c *smtpCapture) latestMatch(destination string, re *regexp.Regexp) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.history[destination]
	for i := len(h) - 1; i >= 0; i-- {
		if m := re.FindStringSubmatch(h[i]); m != nil {
			return m
		}
	}
	return nil
}

// notificationCapture configures the real notification-service to hand its
// email to a capture: the dev capture file on Linux, a local SMTP recipient on
// Windows (where the capture file is unsupported).
func notificationCapture(p *platformEnv, captureSMS bool) []string {
	if runtime.GOOS != "windows" {
		return []string{"NOTIFY_DEV_CAPTURE_FILE", p.captureFile}
	}
	p.smtp = startSMTPCapture(p.t)
	host, port, _ := net.SplitHostPort(p.smtp.addr)
	options := []string{"NOTIFY_EMAIL_PROVIDER", "smtp", "SMTP_HOST", host, "SMTP_PORT", port, "SMTP_FROM", "test@cosmicforge.example", "SMTP_REQUIRE_TLS", "false"}
	if !captureSMS {
		return options
	}
	// Windows does not support the dev capture file. Exercise the service's
	// Termii adapter against a private receiver, using only synthetic credentials.
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/sms/send" {
			http.NotFound(w, r)
			return
		}
		var in struct {
			To      string `json:"to"`
			Body    string `json:"sms"`
			Channel string `json:"channel"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in) != nil ||
			!strings.HasPrefix(in.To, "23480") || in.Channel != "dnd" || in.Body == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		recipient := "+" + in.To
		p.smtp.mu.Lock()
		p.smtp.history[recipient] = append(p.smtp.history[recipient], in.Body)
		p.smtp.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"code":"ok","message_id_str":"loopback-sms"}`)
	}))
	p.t.Cleanup(receiver.Close)
	return append(options, "NOTIFY_SMS_PROVIDER", "termii", "TERMII_BASE_URL", receiver.URL, "TERMII_API_KEY", "test-only", "TERMII_SENDER_ID", "Ownesto", "TERMII_ROUTE", "dnd")
}
