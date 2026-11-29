package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
)

const RulesVersion = 1

// UnmarshalJSON keeps legacy SQL fields permissive while checking engine namespaces.
func (r *AuditRole) UnmarshalJSON(data []byte) error {
	type plain AuditRole
	var next plain
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if err := DecodeRuleNamespaces(data, &next.MongoRules, &next.RedisRules); err != nil {
		return err
	}
	*r = AuditRole(next)
	return nil
}

// DecodeRuleNamespaces is shared by wire and persisted rules. Namespace fields use
// exact JSON tags; SQL's historical top-level decoder remains unchanged.
func DecodeRuleNamespaces(data []byte, mongo, redis any) error {
	seen := map[string]bool{}
	return ruleObject(data, func(key string, raw json.RawMessage) error {
		name := strings.ToLower(key)
		var target any
		switch name {
		case "mongodb":
			target = mongo
		case "redis":
			target = redis
		default:
			return nil
		}
		if key != name || seen[name] {
			return fmt.Errorf("invalid or duplicate rule namespace %q", key)
		}
		seen[name] = true
		if err := decodeRuleNamespace(raw, target); err != nil {
			return fmt.Errorf("%s: %w", name, err)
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
	seen := map[string]bool{}
	if err := ruleObject(data, func(key string, raw json.RawMessage) error {
		if !fields[key] || seen[key] {
			return fmt.Errorf("unknown or duplicate rule field %q", key)
		}
		seen[key] = true
		if key != levelKey || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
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
	value := reflect.ValueOf(target).Elem()
	if err := validateRuleNamespaceValue(value); err != nil {
		return err
	}
	version := value.FieldByName("Version").Int()
	if version == RulesVersion {
		return nil
	}
	if version != 0 {
		return fmt.Errorf("unsupported rules version %d", version)
	}
	for i := 0; i < value.NumField(); i++ {
		v := value.Field(i)
		if v.Kind() == reflect.Map && v.Len() == 0 {
			continue
		}
		if !v.IsZero() {
			return fmt.Errorf("nonempty rules require version %d", RulesVersion)
		}
	}
	return nil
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
		if f.Name == "Version" || f.Name == "MongoMaxAffectRows" {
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

// ValidateRules rejects unsupported operational configurations before any connection.
// SQL rule compatibility is unchanged.
func ValidateRules(kind string, r *AuditRole) error {
	var namespace any
	switch kind {
	case "mongodb":
		if r == nil || r.MongoRules.Version != RulesVersion {
			return fmt.Errorf("MongoDB rules version %d required", RulesVersion)
		}
		namespace = r.MongoRules
	case "redis":
		if r == nil || r.RedisRules.Version != RulesVersion {
			return fmt.Errorf("Redis rules version %d required", RulesVersion)
		}
		namespace = r.RedisRules
	default:
		return nil
	}
	return validateRuleNamespaceValue(reflect.ValueOf(namespace))
}

// Namespace limits use zero for the existing unset/unlimited semantics.
func validateRuleNamespaceValue(value reflect.Value) error {
	_, names, _ := ruleNamespaceSchema(value.Type())
	for i := 0; i < value.NumField(); i++ {
		field, schema := value.Field(i), value.Type().Field(i)
		if schema.Name == "Version" {
			continue
		}
		switch field.Kind() {
		case reflect.Int, reflect.Int32, reflect.Int64:
			if field.Int() < 0 {
				return fmt.Errorf("negative rule limit %s", schema.Tag.Get("json"))
			}
		case reflect.Map:
			levels := field.MapRange()
			for levels.Next() {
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
