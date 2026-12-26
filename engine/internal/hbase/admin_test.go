package hbase

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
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
	for _, tc := range []struct{ op, fields, confirm, target, grant string }{
		{"drop_table", `"table":"events",`, "demo:events", "events", "HBaseAllowDropTable"},
		{"truncate_table", `"table":"events",`, "demo:events", "events", "HBaseAllowTruncateTable"},
		{"drop_family", `"table":"events","family":"cf",`, "demo:events:cf", "events", "HBaseAllowDropFamily"},
		{"modify_family", `"table":"events","family":"cf","max_versions":3,"ttl_seconds":3600,`, "demo:events:cf", "events", "HBaseAllowModifyFamily"},
		{"grant", `"table":"events","principal":"reader","action":"READ",`, "demo:events:reader:READ", "events", "HBaseAllowGrant"},
		{"revoke", `"table":"events","principal":"reader","action":"WRITE",`, "demo:events:reader:WRITE", "events", "HBaseAllowRevoke"},
		{"create_namespace", `"description":"created",`, "namespace:demo", "@namespace", "HBaseAllowCreateNamespace"},
		{"modify_namespace", `"description":"updated",`, "namespace:demo", "@namespace", "HBaseAllowModifyNamespace"},
		{"drop_namespace", "", "namespace:demo", "@namespace", "HBaseAllowDropNamespace"},
		{"set_balancer", `"enabled":true,`, "cluster:id", "@cluster", "HBaseAllowSetBalancer"},
		{"set_normalizer", `"enabled":false,`, "cluster:id", "@cluster", "HBaseAllowSetNormalizer"},
	} {
		text := fmt.Sprintf(`{"op":%q,%s"confirm":%q}`, tc.op, tc.fields, tc.confirm)
		cmd, target, err := parseAdmin(text, cfg, rules)
		if err != nil || target != tc.target {
			t.Fatal(text, err)
		}
		requireChangeBlock(t, "admin", text, api.HBaseRules{}, tc.grant)
		wrongConfirm := strings.Replace(text, tc.confirm, "other", 1)
		if _, _, err := parseAdmin(wrongConfirm, cfg, api.HBaseRules{}); err != errAdmin {
			t.Errorf("bad confirmation for %s: %v", tc.op, err)
		}
		outside := rules
		switch tc.target {
		case "@cluster":
			outside.AllowedClusters = "other"
			requireChangeBlock(t, "admin", text, outside, "HBaseAllowedClusters")
		case "@namespace":
			outside.AllowedNamespaces = "other"
			requireChangeBlock(t, "admin", text, outside, "HBaseAllowedNamespaces")
		default:
			outside.AllowedTables = "other"
			requireChangeBlock(t, "admin", text, outside, "HBaseAllowedTables")
			outside = rules
			if cmd.Family != "" {
				outside.AllowedFamilies = "other"
				requireChangeBlock(t, "admin", text, outside, "HBaseAllowedFamilies")
			}
			if cmd.Principal != "" {
				outside.AllowedPrincipals = "other"
				requireChangeBlock(t, "admin", text, outside, "HBaseAllowedPrincipals")
			}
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

func gatewayCredentials(t *testing.T) (tls.Certificate, secureProfile) {
	t.Helper()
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
	return pair, secureProfile{Access: "admin", Cluster: "c", Namespace: "demo", Auth: "kerberos", MinServers: 2, CA: cert, Cert: cert, Key: key}
}

func TestGatewayMTLSAndIdentity(t *testing.T) {
	pair, p := gatewayCredentials(t)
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

func TestHBaseAdminFamilyEvidence(t *testing.T) {
	// The gateway sees a second family after approval. Neither review nor
	// execution may silently extend the grant to cover it.
	pair, p := gatewayCredentials(t)
	p.Auth = "simple"
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, families := range [][]string{{"cf"}, {"cf", "hidden"}, {"cf", "hidden"}} {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.SetDeadline(time.Now().Add(3 * time.Second))
			s := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{pair}, ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS13})
			hello := map[string]any{"version": 1, "access": p.Access, "namespace": p.Namespace, "auth": p.Auth, "cluster": p.Cluster, "servers": 2, "distributed": true}
			var cmd adminCommand
			state := adminState{Digest: strings.Repeat("a", 64), Families: families}
			if writeFrame(s, hello) != nil || readFrame(s, &cmd) != nil || cmd.Op != "drop_table" || writeFrame(s, state) != nil {
				t.Error("unexpected admin exchange")
			}
			s.Close()
		}
	}()
	defer func() {
		ln.Close()
		<-done
	}()

	data, err := json.Marshal(map[string]secureProfile{ln.Addr().String(): p})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "gateways.json")
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENGINE_HBASE_GATEWAYS", file)
	t.Setenv("ENGINE_HBASE_TEST_ENABLED", "true")
	cfg := &api.HBaseConnectionConfig{Address: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Namespace: p.Namespace, ClusterID: p.Cluster, Access: p.Access, Transport: "mtls", Protocol: "admin-v1", AuthMode: p.Auth}
	src := &api.DataSource{Kind: "hbase", SourceID: "test", Connection: &api.ConnectionConfig{Kind: "hbase", HBase: cfg}}
	role := &api.AuditRole{HBaseRules: api.HBaseRules{AllowDropTable: true, AllowedTables: "events", AllowedFamilies: "cf"}}
	req := &api.CheckRequest{Source: src, Schema: p.Namespace, Sql: `{"op":"drop_table","table":"events","confirm":"demo:events"}`, Mode: "write", RuleSet: role}
	review := Preflight(t.Context(), req)
	hash := api.HBaseReviewHash(review.Records)
	if !review.Ok || hash == "" || review.Records[0].Findings[0].Version != "2" {
		t.Fatalf("missing HBaseTarget evidence: %+v", review)
	}
	blocked := Preflight(t.Context(), req)
	if blocked.Ok || !strings.HasPrefix(blocked.Error, "HBaseAllowedFamilies：") || strings.Contains(blocked.Error, "hidden") || api.HBaseReviewHash(blocked.Records) != "" {
		t.Fatalf("whole-table scope: %+v", blocked)
	}
	order := &api.Order{WorkId: "1", SourceId: src.SourceID, Username: "author", Sql: req.Sql, DataBase: p.Namespace}
	auth := &api.ExecutionAuthorization{ApprovedBy: "reviewer", ApprovedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour), ObjectsHash: hash, Digest: api.ApprovalDigest(order, src, role)}
	result := Execute(t.Context(), &api.ExecRequest{Order: order, Source: src, RuleSet: role, Authorization: auth})
	if result.Ok || result.ExecutionState != "not_started" || result.Error != blocked.Error {
		t.Fatalf("execution did not recheck scope: %+v", result)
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
