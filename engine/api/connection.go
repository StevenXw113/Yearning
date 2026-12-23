package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
)

// ConnectionConfig isolates engine settings. Credentials use the encrypted common fields.
type ConnectionConfig struct {
	HBase    *HBaseConnectionConfig    `json:"hbase,omitempty"`
	Kind     string                    `json:"kind"`
	MongoDB  *MongoConnectionConfig    `json:"mongodb,omitempty"`
	Redis    *RedisConnectionConfig    `json:"redis,omitempty"`
	Postgres *PostgresConnectionConfig `json:"postgres,omitempty"`
}
type PostgresConnectionConfig struct {
	Address  string `json:"address"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	SSLMode  string `json:"ssl_mode"`
}
type MongoConnectionConfig struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	AuthDB  string `json:"auth_db"`
}
type RedisConnectionConfig struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	Mode    string `json:"mode"`
}

func (c *ConnectionConfig) Validate(kind string) error {
	if c == nil || c.Kind != kind {
		return fmt.Errorf("invalid %s connection configuration; reconfigure the datasource", kind)
	}
	branches := 0
	for _, present := range []bool{c.MongoDB != nil, c.Postgres != nil, c.Redis != nil, c.HBase != nil} {
		if present {
			branches++
		}
	}
	if branches != 1 {
		return errors.New("expected one connection namespace")
	}
	var address string
	var port int
	switch kind {
	case "hbase":
		if c.HBase == nil || !c.HBase.valid() {
			return errors.New("HBase 命名空间、用途、探测表或安全网关参数不匹配")
		}
		address, port = c.HBase.Address, c.HBase.Port
	case "mongodb":
		if c.MongoDB == nil {
			return fmt.Errorf("invalid MongoDB connection namespace")
		}
		address, port = c.MongoDB.Address, c.MongoDB.Port
	case "redis":
		if c.Redis == nil {
			return fmt.Errorf("invalid Redis connection namespace")
		}
		address, port = c.Redis.Address, c.Redis.Port
		switch c.Redis.Mode {
		case "standalone", "cluster", "proxy":
		default:
			return fmt.Errorf("explicit Redis mode required")
		}
	case "postgres":
		if c.Postgres == nil {
			return fmt.Errorf("invalid PostgreSQL connection namespace")
		}
		p := c.Postgres
		address, port = p.Address, p.Port
		if strings.TrimSpace(p.Database) == "" || strings.ContainsRune(p.Database, 0) || port < 1 || strings.ContainsAny(address, " /\\@?=#\t\r\n") || strings.Contains(address, "://") {
			return fmt.Errorf("PostgreSQL requires a host, port and explicit database")
		}
		switch p.SSLMode {
		case "disable", "require", "verify-full":
		default:
			return fmt.Errorf("explicit PostgreSQL ssl_mode required (disable, require, verify-full)")
		}
	default:
		return fmt.Errorf("unsupported connection kind %q", kind)
	}
	if strings.TrimSpace(address) == "" || port < 0 || port > 65535 {
		return fmt.Errorf("invalid connection address or port")
	}
	if strings.Contains(address, "@") {
		return fmt.Errorf("connection address must not contain credentials; use username/password fields")
	}
	if strings.Contains(address, "://") {
		parsed, err := url.Parse(address)
		if err != nil || parsed.User != nil {
			return fmt.Errorf("connection URI must not contain credentials; use username/password fields")
		}
		query, err := url.ParseQuery(parsed.RawQuery)
		if err != nil {
			return fmt.Errorf("invalid connection URI query")
		}
		for key := range query {
			normalized := strings.ToLower(key)
			if strings.Contains(normalized, "password") || strings.Contains(normalized, "secret") || strings.Contains(normalized, "token") || strings.Contains(normalized, "credential") || normalized == "authmechanismproperties" {
				return fmt.Errorf("connection URI credentials must use dedicated encrypted fields")
			}
		}
	}
	return nil
}

// UnmarshalJSON enforces the namespace at every JSON boundary, including
// engine HTTP requests and persisted sources. It never echoes secret input.
func (c *ConnectionConfig) UnmarshalJSON(data []byte) error {
	if err := checkConnectionObject(data, map[string]bool{"kind": true, "hbase": true, "mongodb": true, "redis": true, "postgres": true}, true); err != nil {
		return err
	}
	type plain ConnectionConfig
	var next plain
	if err := json.Unmarshal(data, &next); err != nil {
		return errors.New("invalid connection configuration")
	}
	*c = ConnectionConfig(next)
	return nil
}
func checkConnectionObject(data []byte, allowed map[string]bool, root bool) error {
	invalid := func() error {
		return errors.New("invalid connection configuration: unknown, duplicate or invalid field")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return invalid()
	}
	seen := map[string]bool{}
	for dec.More() {
		token, err = dec.Token()
		if err != nil {
			return invalid()
		}
		key, ok := token.(string)
		if !ok || !allowed[key] || seen[key] {
			return invalid()
		}
		seen[key] = true
		var raw json.RawMessage
		if dec.Decode(&raw) != nil {
			return invalid()
		}
		if root && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			var fields map[string]bool
			switch key {
			case "hbase":
				fields = map[string]bool{"address": true, "port": true, "namespace": true, "access": true, "cluster_id": true, "probe_table": true, "transport": true, "protocol": true, "auth_mode": true}
			case "mongodb":
				fields = map[string]bool{"address": true, "port": true, "auth_db": true}
			case "redis":
				fields = map[string]bool{"address": true, "port": true, "mode": true}
			case "postgres":
				fields = map[string]bool{"address": true, "port": true, "database": true, "ssl_mode": true}
			}
			if fields != nil {
				if err := checkConnectionObject(raw, fields, false); err != nil {
					return err
				}
			}
		}
	}
	if root && seen["hbase"] && len(seen) != 2 {
		return invalid()
	}
	if _, err = dec.Token(); err != nil {
		return invalid()
	}
	if _, err = dec.Token(); err != io.EOF {
		return invalid()
	}
	return nil
}
