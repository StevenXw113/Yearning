package hbase

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engine/api"
)

func TestAdminScopeAndPreconditions(t *testing.T) {
	cfg := &api.HBaseConnectionConfig{Namespace: "demo", ClusterID: "id"}
	rules := api.HBaseRules{AllowedTables: "events", AllowedFamilies: "cf,extra", AllowedPrincipals: "reader", AllowedNamespaces: "demo", AllowedClusters: "id", AllowDropTable: true, AllowTruncateTable: true, AllowDropFamily: true, AllowModifyFamily: true, AllowGrant: true, AllowRevoke: true, AllowCreateNamespace: true, AllowModifyNamespace: true, AllowDropNamespace: true, AllowSetBalancer: true, AllowSetNormalizer: true}
	if err := rules.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ op, fields, confirm, target string }{
		{"drop_table", `"table":"events",`, "demo:events", "events"},
		{"truncate_table", `"table":"events",`, "demo:events", "events"},
		{"drop_family", `"table":"events","family":"cf",`, "demo:events:cf", "events"},
		{"modify_family", `"table":"events","family":"cf","max_versions":3,"ttl_seconds":3600,`, "demo:events:cf", "events"},
		{"grant", `"table":"events","principal":"reader","action":"READ",`, "demo:events:reader:READ", "events"},
		{"revoke", `"table":"events","principal":"reader","action":"WRITE",`, "demo:events:reader:WRITE", "events"},
		{"create_namespace", `"description":"created",`, "namespace:demo", "@namespace"},
		{"modify_namespace", `"description":"updated",`, "namespace:demo", "@namespace"},
		{"drop_namespace", "", "namespace:demo", "@namespace"},
		{"set_balancer", `"enabled":true,`, "cluster:id", "@cluster"},
		{"set_normalizer", `"enabled":false,`, "cluster:id", "@cluster"},
	} {
		text := fmt.Sprintf(`{"op":%q,%s"confirm":%q}`, tc.op, tc.fields, tc.confirm)
		cmd, target, err := parseAdmin(text, cfg, rules)
		if err != nil || target != tc.target {
			t.Fatal(text, err)
		}
		if _, _, err := parseAdmin(text, cfg, api.HBaseRules{}); err == nil {
			t.Fatal("missing permission accepted", text)
		}
		for _, bad := range []string{strings.Replace(text, tc.confirm, "other", 1), `{"enabled":false,` + text[1:], `{"ttl_seconds":null,` + text[1:], `{"extra":0,` + text[1:], strings.ReplaceAll(text, "events", "other"), strings.ReplaceAll(text, "reader", "root"), strings.ReplaceAll(text, "READ", "ADMIN"), strings.ReplaceAll(text, "3600", "59")} {
			if bad != text {
				if _, _, err := parseAdmin(bad, cfg, rules); err == nil {
					t.Fatal("unexpected acceptance", bad)
				}
			}
		}
		state := adminState{Digest: strings.Repeat("a", 64), Families: []string{"cf", "extra"}}
		if err := state.validate(cmd, rules); err != nil {
			t.Fatal(err)
		}
		if cmd.Table != "" {
			state.Families = []string{"hidden"}
			if state.validate(cmd, rules) == nil {
				t.Fatal("missing or unauthorized family", text)
			}
			if cmd.Op == "drop_family" {
				state.Families = []string{"cf"}
				if state.validate(cmd, rules) == nil {
					t.Fatal("last family")
				}
			}
		}
	}
}

func TestGatewayFrames(t *testing.T) {
	var state adminState
	for _, frame := range []string{"", "\xff\xff\xff\xff", "\x00\x00\x00\x02{", "\x00\x00\x00\x04null"} {
		if readFrame(strings.NewReader(frame), &state) == nil {
			t.Fatal("bad frame")
		}
	}
	if writeFrame(&bytes.Buffer{}, strings.Repeat("x", maxFrame)) == nil {
		t.Fatal("large frame")
	}
}

func TestGatewayMTLSAndIdentity(t *testing.T) {
	// httptest supplies a short-lived test-only certificate for loopback.
	sample := httptest.NewTLSServer(nil)
	defer sample.Close()
	pair := sample.TLS.Certificates[0]
	root := t.TempDir()
	file := func(name, typ string, b []byte) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: b}), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	b, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	cert := file("cert", "CERTIFICATE", pair.Certificate[0])
	key := file("key", "PRIVATE KEY", b)
	p := secureProfile{Access: "admin", Cluster: "c", Namespace: "demo", Auth: "kerberos", MinServers: 2, CA: cert, Cert: cert, Key: key}
	for _, tc := range []struct {
		host, cluster   string
		servers         int
		distributed, ok bool
	}{
		{"127.0.0.1", "c", 2, true, true}, {"wrong.invalid", "c", 2, true, false}, {"127.0.0.1", "other", 2, true, false}, {"127.0.0.1", "c", 1, true, false}, {"127.0.0.1", "c", 2, false, false},
	} {
		client, server := net.Pipe()
		deadline := time.Now().Add(3 * time.Second)
		client.SetDeadline(deadline)
		server.SetDeadline(deadline)
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer server.Close()
			s := tls.Server(server, &tls.Config{Certificates: []tls.Certificate{pair}, ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS13})
			if s.Handshake() != nil {
				return
			}
			_ = writeFrame(s, map[string]any{"version": 1, "access": "admin", "namespace": "demo", "auth": "kerberos", "cluster": tc.cluster, "servers": tc.servers, "distributed": tc.distributed})
		}()
		_, err := p.connect(context.Background(), client, &api.HBaseConnectionConfig{Address: tc.host})
		client.Close()
		<-done
		if (err == nil) != tc.ok {
			t.Fatal(tc, err)
		}
	}
}

func TestHBaseProductionGatewayPolicy(t *testing.T) {
	endpoint := "admin.example:9443"
	cfg := &api.HBaseConnectionConfig{Address: "admin.example", Port: 9443, Namespace: "demo", ClusterID: "id", Transport: "mtls", Protocol: "admin-v1", Access: "admin", AuthMode: "kerberos"}
	file := filepath.Join(t.TempDir(), "gateways.json")
	t.Setenv("ENGINE_HBASE_GATEWAYS", file)
	t.Setenv("ENGINE_HBASE_TEST_ENABLED", "true")
	t.Setenv("ENGINE_HBASE_PRODUCTION_ENABLED", "false")
	if err := ProbeAdmin(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "生产网关未启用") {
		t.Fatal(err)
	}
	const good = `{"admin.example:9443":{"auth":"kerberos","cluster":"id","namespace":"demo","access":"admin","min_servers":2,"ca":"ca","cert":"cert","key":"key"}}`
	for _, raw := range []string{good, strings.Replace(good, "demo", "other", 1), strings.Replace(good, "kerberos", "simple", 1), strings.Replace(good, "id", "other", 1), strings.Replace(good, `"admin"`, `"ddl"`, 1), strings.Replace(good, ":2", ":1", 1), strings.Replace(good, "9443", "9444", 1), strings.Replace(good, `"auth":`, `"auth":"kerberos","auth":`, 1)} {
		if err := os.WriteFile(file, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadProfile(endpoint, cfg); (err == nil) != (raw == good) {
			t.Fatalf("wrong profile decision: %s: %v", raw, err)
		}
	}
}
