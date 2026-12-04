package server

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPInternalErrorsAndPanicsDoNotExposeContent(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	for _, panicCase := range []bool{false, true} {
		for i := 0; i < 3; i++ {
			h := timed("Exec", func(w http.ResponseWriter, _ *http.Request) {
				if panicCase {
					panic("password=SENTINEL SELECT private")
				}
				reply(w, nil, errors.New("password=SENTINEL SELECT private"))
			})
			w := httptest.NewRecorder()
			h(w, httptest.NewRequest(http.MethodPost, "/v1/exec", nil))
			if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "SENTINEL") {
				t.Fatalf("unsafe internal error response: %d %s", w.Code, w.Body.String())
			}
		}
	}
	if strings.Contains(logs.String(), "SENTINEL") || strings.Contains(logs.String(), "SELECT") {
		t.Fatal("internal error logged sensitive content")
	}
	if strings.Count(logs.String(), "engine request failed") != 6 {
		t.Fatal("failure logs missing")
	}
}
