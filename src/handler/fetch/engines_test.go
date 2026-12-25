package fetch_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"Yearning-go/src/handler/fetch"
	"Yearning-go/src/model"
	"Yearning-go/src/router"
	"engine/api"

	"github.com/cookieY/yee"
	"github.com/golang-jwt/jwt/v5"
)

func TestFetchEnginesReturnsPublicCapabilities(t *testing.T) {
	e := yee.New()
	e.GET("/engines", fetch.FetchEngines)
	w := httptest.NewRecorder()
	e.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/engines", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var response struct {
		Code    int                    `json:"code"`
		Payload []api.EngineDescriptor `json:"payload"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Code != 1200 || !reflect.DeepEqual(response.Payload, api.Engines()) {
		t.Fatalf("unexpected engine catalog: %s", w.Body.String())
	}
	if len(response.Payload) != 6 || !response.Payload[5].Execute || response.Payload[5].Kind != "hbase" {
		t.Fatalf("expected six engines including HBase, got %d", len(response.Payload))
	}
	redis := response.Payload[3]
	if redis.Kind != "redis" || redis.Indexes || !reflect.DeepEqual(redis.ChangeTypes, []int32{1}) {
		t.Fatalf("incorrect Redis capabilities: %+v", redis)
	}
}

func TestEngineCatalogUsesExistingJWTFetchRoute(t *testing.T) {
	e := yee.New()
	router.AddRouter(e)
	sign := func(expires time.Time) string {
		t.Helper()
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"name": "catalog-reader", "exp": expires.Unix()}).SignedString(model.JwtSigningKey())
		if err != nil {
			t.Fatal(err)
		}
		return "Bearer " + token
	}
	for _, tc := range []struct {
		name, auth string
		status     int
	}{
		{"missing token", "", http.StatusBadRequest},
		{"invalid token", "Bearer invalid", http.StatusUnauthorized},
		{"expired token", sign(time.Now().Add(-time.Hour)), http.StatusUnauthorized},
		{"local token rejected", sign(time.Now().Add(time.Hour)), http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/v2/fetch/engines", nil)
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			e.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", w.Code, tc.status, w.Body.String())
			}
			if tc.status == http.StatusOK {
				var response struct {
					Payload []api.EngineDescriptor `json:"payload"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(response.Payload, api.Engines()) {
					t.Fatalf("unexpected catalog: %s", w.Body.String())
				}
			}
		})
	}
}
