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

const ConnectionVersion = 1

// ConnectionConfig isolates engine settings. Credentials use the encrypted common fields.
type ConnectionConfig struct {
	Version int                    `json:"version"`
	Kind    string                 `json:"kind"`
	MongoDB *MongoConnectionConfig `json:"mongodb,omitempty"`
	Redis   *RedisConnectionConfig `json:"redis,omitempty"`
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
	if c == nil || c.Version != ConnectionVersion || c.Kind != kind {
		return fmt.Errorf("%s connection configuration version 1 required; reconfigure the datasource", kind)
	}
	var address string
	var port int
	switch kind {
	case "mongodb":
		if c.MongoDB == nil || c.Redis != nil {
			return fmt.Errorf("invalid MongoDB connection namespace")
		}
		address, port = c.MongoDB.Address, c.MongoDB.Port
	case "redis":
		if c.Redis == nil || c.MongoDB != nil {
			return fmt.Errorf("invalid Redis connection namespace")
		}
		address, port = c.Redis.Address, c.Redis.Port
		switch c.Redis.Mode {
		case "standalone", "cluster", "proxy":
		default:
			return fmt.Errorf("explicit Redis mode required")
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

// UnmarshalJSON enforces the versioned namespace at every JSON boundary, including
// engine HTTP requests and persisted sources. It never echoes secret input.
func (c *ConnectionConfig) UnmarshalJSON(data []byte) error {
	if err := checkConnectionObject(data, map[string]bool{"version": true, "kind": true, "mongodb": true, "redis": true}, true); err != nil {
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
			case "mongodb":
				fields = map[string]bool{"address": true, "port": true, "auth_db": true}
			case "redis":
				fields = map[string]bool{"address": true, "port": true, "mode": true}
			}
			if fields != nil {
				if err := checkConnectionObject(raw, fields, false); err != nil {
					return err
				}
			}
		}
	}
	if _, err = dec.Token(); err != nil {
		return invalid()
	}
	if _, err = dec.Token(); err != io.EOF {
		return invalid()
	}
	return nil
}
