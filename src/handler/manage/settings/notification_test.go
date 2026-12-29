package settings

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/i18n"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
)

func TestNotificationTargetChanges(t *testing.T) {
	saved := model.Message{Host: "smtp.example.invalid", Port: 465, User: "notify@example.invalid", Ssl: true, Password: "mail-fixture", WebHook: "https://example.invalid/a", Key: "hook-fixture"}
	draft := saved
	draft.Password, draft.Key = "", ""
	draft.ToUser = "another@example.invalid"
	for _, tc := range []struct {
		name   string
		change func(*model.Message)
		key    int
	}{
		{"host", func(m *model.Message) { m.Host = "other.invalid" }, i18n.ER_MAIL_PASSWORD_REQUIRED},
		{"port", func(m *model.Message) { m.Port++ }, i18n.ER_MAIL_PASSWORD_REQUIRED},
		{"ssl", func(m *model.Message) { m.Ssl = false }, i18n.ER_MAIL_PASSWORD_REQUIRED},
		{"sender", func(m *model.Message) { m.User = "new@example.invalid" }, i18n.ER_MAIL_PASSWORD_REQUIRED},
		{"url", func(m *model.Message) { m.WebHook += "/b" }, i18n.ER_WEBHOOK_KEY_REQUIRED},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channel, other := "mail", "ding"
			if tc.name == "url" {
				channel, other = other, channel
			}
			for _, mode := range []string{"", channel, other} {
				m := draft
				tc.change(&m)
				want := tc.key
				if mode == other {
					want = 0
				}
				if got := resolveNotificationSecrets(&m, saved, mode); got != want {
					t.Fatalf("mode=%q: got %d want %d", mode, got, want)
				}
				m.Key, m.Password = "new-key", "new-password"
				if resolveNotificationSecrets(&m, saved, mode) != 0 || m.Key != "new-key" || m.Password != "new-password" {
					t.Fatal("explicit values were not honored")
				}
			}
		})
	}
	if resolveNotificationSecrets(&draft, saved, "") != 0 || draft.Key != saved.Key || draft.Password != saved.Password {
		t.Fatal("unmodified targets lost their saved credentials")
	}
}

// Only loopback test servers are used. Exercise the real request binding and response codes.
func notificationRequest(t *testing.T, channel, mode string, saved model.Message, draft *model.Message, timeout time.Duration, want string) {
	t.Helper()
	i18n.MakeBuild(i18n.CN)
	before := saved
	old := model.GloMessage.Swap(&saved)
	defer model.GloMessage.Store(old)
	e := yee.New()
	e.PUT("/setting", SuperTestSetting)
	body, err := json.Marshal(map[string]any{"mode": mode, "message": draft})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, "PUT", "/setting?test="+channel, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	var result struct {
		Code    int
		Text    string
		Payload struct{ State string }
	}
	if json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Text == "" || strings.Contains(result.Text, "fixture") {
		t.Fatal("missing or unsafe feedback")
	}
	if model.GloMessage.Load() != &saved || saved != before {
		t.Fatal("test changed stored settings")
	}
	switch want {
	case "failed", "timeout":
		if result.Code == 1200 || result.Payload.State != "" || (result.Text == i18n.DefaultLang.Load(i18n.ER_NOTIFICATION_TIMEOUT)) != (want == "timeout") {
			t.Fatalf("unexpected response: %+v", result)
		}
	default:
		if result.Code != 1200 || result.Payload.State != want {
			t.Fatalf("want %s, got %+v", want, result)
		}
	}
}

func TestWebhookAcknowledgement(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"accepted", 200, `{"errcode":0}`, "accepted"},
		{"no content", 204, "", "accepted"},
		{"queued", 202, "", "queued"},
		{"provider queued", 200, `{"status":"queued"}`, "queued"},
		{"provider rejected despite 202", 202, `{"success":false}`, "failed"},
		{"rejected", 403, "fixture", "failed"},
		{"provider rejected", 200, `{"errcode":310000,"errmsg":"fixture"}`, "failed"},
		{"malformed", 200, `<html>fixture</html>`, "failed"},
		{"timeout", 0, "", "timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if r.Method != http.MethodPost || r.URL.Query().Get("sign") == "" || !json.Valid(body) || bytes.Contains(body, []byte("$WORKID")) {
					t.Error("invalid signed test notification")
				}
				if tc.status == 0 {
					<-r.Context().Done()
					return
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			cfg := model.Message{WebHook: srv.URL, Key: "hook-fixture"}
			timeout := 3 * time.Second
			if tc.status == 0 {
				timeout = 300 * time.Millisecond
			}
			notificationRequest(t, "ding", "saved", cfg, nil, timeout, tc.want)
			if tc.name == "accepted" {
				notificationRequest(t, "ding", "draft", cfg, &model.Message{WebHook: srv.URL}, timeout, "accepted")
				notificationRequest(t, "ding", "draft", cfg, &model.Message{WebHook: srv.URL + "/changed"}, timeout, "failed")
				notificationRequest(t, "ding", "saved", cfg, &model.Message{WebHook: srv.URL}, timeout, "failed")
				notificationRequest(t, "ding", "draft", cfg, nil, timeout, "failed")
			}
		})
	}
}

func TestMailAcknowledgement(t *testing.T) {
	for _, tc := range []struct{ scenario, want string }{
		{"accepted", "accepted"}, {"drop after acceptance", "accepted"}, {"failed", "failed"}, {"timeout", "timeout"},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			done := make(chan error, 1)
			go func() { done <- smtpReply(ln, tc.scenario) }()
			cfg := model.Message{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, User: "test@example.invalid", Password: "mail-fixture", ToUser: "recipient@example.invalid"}
			timeout := 3 * time.Second
			if tc.want == "timeout" {
				timeout = 300 * time.Millisecond
			}
			draft := cfg
			draft.Password = ""
			if tc.scenario == "drop after acceptance" {
				notificationRequest(t, "mail", "saved", cfg, nil, timeout, tc.want)
			} else {
				notificationRequest(t, "mail", "draft", cfg, &draft, timeout, tc.want)
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("SMTP connection was not closed")
			}
		})
	}
}

// A rejection or timeout after DATA must not be reported as a successful test.
func smtpReply(ln net.Listener, want string) error {
	c, err := ln.Accept()
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(4 * time.Second))
	r := textproto.NewReader(bufio.NewReader(c))
	fmt.Fprint(c, "220 localhost ready\r\n")
	received := false
	for {
		line, err := r.ReadLine()
		if err != nil {
			if received && err == io.EOF {
				return nil
			}
			return err
		}
		cmd, _, _ := strings.Cut(line, " ")
		switch cmd {
		case "EHLO":
			fmt.Fprint(c, "250-localhost\r\n250 AUTH PLAIN\r\n")
		case "AUTH":
			fmt.Fprint(c, "235 OK\r\n")
		case "MAIL", "RCPT", "NOOP", "RSET":
			fmt.Fprint(c, "250 OK\r\n")
		case "DATA":
			fmt.Fprint(c, "354 continue\r\n")
			if _, err := r.ReadDotBytes(); err != nil {
				return err
			}
			received = true
			switch want {
			case "accepted", "drop after acceptance":
				fmt.Fprint(c, "250 OK\r\n")
				if want == "drop after acceptance" {
					return nil
				}
			case "failed":
				fmt.Fprint(c, "550 fixture\r\n")
			}
		case "QUIT":
			fmt.Fprint(c, "221 bye\r\n")
			if !received {
				return fmt.Errorf("missing DATA")
			}
			return nil
		default:
			return fmt.Errorf("unexpected SMTP command")
		}
	}
}
