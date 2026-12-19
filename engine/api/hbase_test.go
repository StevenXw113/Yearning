package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestHBaseConnectionProfile(t *testing.T) {
	const cfg = `{"kind":"hbase","hbase":{"address":"localhost","port":9090,"namespace":"demo","probe_table":"events","transport":"buffered","protocol":"binary","auth_mode":"simple"}}`
	decode := func(text string) (*DataSource, error) {
		var c ConnectionConfig
		if err := json.Unmarshal([]byte(text), &c); err != nil {
			return nil, err
		}
		s := &DataSource{Kind: "hbase", Connection: &c}
		return s, s.ValidateHBase()
	}
	valid, err := decode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{`"kind"`, `"redis":null,"kind"`}, {`"port"`, `"port":1,"port"`}, {`"port"`, `"x":1,"port"`}, {"demo", "hbase"}, {"events", "demo:events"}, {"localhost", "http://host"}, {"9090", "65536"}, {"9090", "0"}, {"simple", "kerberos"}, {"buffered", "framed"}, {"binary", "compact"}} {
		if _, err := decode(strings.Replace(cfg, pair[0], pair[1], 1)); err == nil {
			t.Errorf("accepted %v", pair)
		}
	}
	for _, bad := range []DataSource{{Production: true}, {Ip: "host"}, {Port: 1}, {Username: "user"}, {Password: "pwd"}, {Ca: "CA"}, {Cert: "cert"}, {Key: "key"}, {AuthDb: "db"}} {
		bad.Kind = "hbase"
		bad.Connection = valid.Connection
		if bad.ValidateHBase() == nil {
			t.Error("accepted incompatible source")
		}
	}
	d, ok := EngineByKind("hbase")
	if !ok || d.DBType != 5 || !d.Query || !d.Check || d.Execute || d.ChangeTypes == nil || len(d.ChangeTypes) != 0 || d.Indexes {
		t.Fatalf("unexpected capabilities %+v", d)
	}
}
