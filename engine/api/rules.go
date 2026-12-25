package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
)

// UnmarshalJSON keeps SQL fields permissive while checking engine namespaces.
func (r *AuditRole) UnmarshalJSON(data []byte) error {
	type plain AuditRole
	var next plain
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if err := DecodeRuleNamespaces(data, &next.MongoRules, &next.RedisRules, &next.PostgresRules, &next.HBaseRules); err != nil {
		return err
	}
	*r = AuditRole(next)
	return nil
}

// DecodeRuleNamespaces is shared by wire and persisted rules. Namespace fields use
// exact JSON tags.
func DecodeRuleNamespaces(data []byte, mongo, redis any, postgres *PostgresRules, hbase *HBaseRules) error {
	seen := map[string]bool{}
	return ruleObject(data, func(key string, raw json.RawMessage) error {
		name := strings.ToLower(key)
		var target any
		switch name {
		case "mongodb":
			target = mongo
		case "redis":
			target = redis
		case "postgres":
			target = postgres
		case "hbase":
			target = hbase
			if string(raw) == "null" {
				return fmt.Errorf("HBase 规则不能为 null")
			}
		default:
			if strings.HasPrefix(name, "hbase") {
				return fmt.Errorf("HBase 规则必须位于 hbase 命名空间")
			}
			return nil
		}
		if key != name || seen[name] {
			return fmt.Errorf("invalid or duplicate rule namespace %q", key)
		}
		seen[name] = true
		if err := decodeRuleNamespace(raw, target); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if cfg, ok := target.(*HBaseRules); ok {
			return cfg.Validate()
		}
		if cfg, ok := target.(*PostgresRules); ok {
			return ValidatePostgresRules(*cfg)
		}
		return nil
	})
}

func decodeRuleNamespace(data []byte, target any) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil
	}
	typ := reflect.TypeOf(target).Elem()
	fields, ruleNames, levelKey := ruleNamespaceSchema(typ)
	if typ == reflect.TypeOf(PostgresRules{}) {
		for _, r := range PostgresCatalog() {
			ruleNames[r.ID] = true
		}
	}
	seen := map[string]bool{}
	if err := ruleObject(data, func(key string, raw json.RawMessage) error {
		if !fields[key] || seen[key] {
			return fmt.Errorf("unknown or duplicate rule field %q", key)
		}
		seen[key] = true
		if _, ok := target.(*HBaseRules); ok && string(raw) == "null" {
			return fmt.Errorf("%s 不能为 null", key)
		}
		if (key != levelKey && key != "RuleEnabled") || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return nil
		}
		levels := map[string]bool{}
		return ruleObject(raw, func(name string, _ json.RawMessage) error {
			if !ruleNames[name] || levels[name] {
				return fmt.Errorf("unknown or duplicate rule level key %q", name)
			}
			levels[name] = true
			return nil
		})
	}); err != nil {
		return err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return err
	}
	return validateRuleNamespaceValue(reflect.ValueOf(target).Elem())
}

func ruleObject(data []byte, visit func(string, json.RawMessage) error) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	token, err := dec.Token()
	if err != nil {
		return err
	}
	if token != json.Delim('{') {
		return fmt.Errorf("rule configuration must be an object")
	}
	for dec.More() {
		token, err = dec.Token()
		if err != nil {
			return err
		}
		var raw json.RawMessage
		if err = dec.Decode(&raw); err != nil {
			return err
		}
		if err = visit(token.(string), raw); err != nil {
			return err
		}
	}
	if _, err = dec.Token(); err != nil {
		return err
	}
	if _, err = dec.Token(); err != io.EOF {
		return fmt.Errorf("rule configuration must contain one complete document")
	}
	return nil
}

func ruleNamespaceSchema(typ reflect.Type) (map[string]bool, map[string]bool, string) {
	fields := map[string]bool{}
	ruleNames := map[string]bool{}
	levelKey := ""
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		key := strings.Split(f.Tag.Get("json"), ",")[0]
		fields[key] = true
		if f.Type.Kind() == reflect.Map {
			levelKey = key
			continue
		}
		if typ == reflect.TypeOf(HBaseRules{}) {
			switch key {
			case "HBaseForbidScan", "HBaseRequireLimit", "HBaseMaxScanRows", "HBaseMinPrefixBytes", "HBaseMaxColumns":
				ruleNames[key] = true
			}
			continue
		}
		if f.Name == "MongoMaxAffectRows" {
			continue
		}
		// Persisted tags preserve canonical rule names (including Id/Ttl spelling).
		name := f.Name
		if strings.HasPrefix(key, "Mongo") || strings.HasPrefix(key, "Redis") {
			name = key
		}
		ruleNames[name] = true
	}

	return fields, ruleNames, levelKey
}

// ValidateRules 在连接数据源前校验运行期规则配置。
// 规则集为空一律拒绝：缺规则集意味着零配置放行，等同于关掉全部审核规则。
func ValidateRules(kind string, r *AuditRole) error {
	if r == nil {
		return fmt.Errorf("规则集为空，拒绝派发")
	}
	var namespace any
	switch kind {
	case "hbase":
		return r.HBaseRules.Validate()
	case "mongodb":
		namespace = r.MongoRules
	case "redis":
		namespace = r.RedisRules
	case "postgres":
		if err := ValidatePostgresRules(r.PostgresRules); err != nil {
			return err
		}
		namespace = r.PostgresRules
	default:
		return nil
	}
	return validateRuleNamespaceValue(reflect.ValueOf(namespace))
}

// Namespace limits use zero for the existing unset/unlimited semantics.
func validateRuleNamespaceValue(value reflect.Value) error {
	_, names, _ := ruleNamespaceSchema(value.Type())
	postgresIDs := map[string]bool{}
	if value.Type() == reflect.TypeOf(PostgresRules{}) {
		for _, r := range PostgresCatalog() {
			names[r.ID] = true
			postgresIDs[r.ID] = true
		}
	}
	for i := 0; i < value.NumField(); i++ {
		field, schema := value.Field(i), value.Type().Field(i)
		switch field.Kind() {
		case reflect.Int, reflect.Int32, reflect.Int64:
			if field.Int() < 0 {
				return fmt.Errorf("negative rule limit %s", schema.Tag.Get("json"))
			}
		case reflect.Map:
			levels := field.MapRange()
			for levels.Next() {
				if schema.Name == "RuleEnabled" {
					if !postgresIDs[levels.Key().String()] {
						return fmt.Errorf("unknown PostgreSQL rule %q", levels.Key().String())
					}
					continue
				}
				name, level := levels.Key().String(), levels.Value().String()
				if !names[name] {
					return fmt.Errorf("unknown rule level key %q", name)
				}
				switch level {
				case "error", "warn", "observe":
				default:
					return fmt.Errorf("invalid rule level %q for %s", level, name)
				}
			}
		}
	}
	return nil
}
