package ruleset

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"strings"
)

// DecodeStrict rejects duplicate or misspelled keys before binding into Go zero
// values. An omitted enabled flag is not equivalent to intentionally disabling a rule.
func DecodeStrict(data []byte) (Definition, error) {
	var wire struct {
		Dialect  Dialect `json:"dialect"`
		Scope    Scope   `json:"scope"`
		Settings struct {
			MaxAffectRows *int `json:"max_affect_rows"`
		} `json:"settings"`
		Rules []struct {
			Rule
			Enabled *bool `json:"enabled"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(data, &wire, json.RejectUnknownMembers(true)); err != nil {
		return Definition{}, fmt.Errorf("规则定义格式错误: %w", err)
	}
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for dec.PeekKind() != 0 {
		tok, err := dec.ReadToken()
		if err != nil {
			return Definition{}, err
		}
		if tok.Kind() == 'n' {
			return Definition{}, fmt.Errorf("规则定义 %s 不能为 null", dec.StackPointer())
		}
	}
	d := Definition{Dialect: wire.Dialect, Scope: wire.Scope}
	if n := wire.Settings.MaxAffectRows; n != nil {
		if wire.Dialect != DialectMongoDB {
			return Definition{}, fmt.Errorf("%s 不支持 max_affect_rows", wire.Dialect)
		}
		d.Settings.MaxAffectRows = *n
	}
	if wire.Rules == nil {
		return Definition{}, fmt.Errorf("缺少 rules 数组")
	}
	d.Rules = make([]Rule, 0, len(wire.Rules))
	for _, entry := range wire.Rules {
		if entry.Enabled == nil {
			return Definition{}, fmt.Errorf("%s 缺少 enabled", entry.ID)
		}
		entry.Rule.Enabled = *entry.Enabled
		d.Rules = append(d.Rules, entry.Rule)
	}
	return d, nil
}

func (m ManifestRule) value(r Rule) (any, error) {
	if m.ParamType == ParamTypeNone {
		if len(r.Params) != 0 {
			return nil, fmt.Errorf("%s 不接受参数", m.ID)
		}
		return true, nil
	}
	if len(r.Params) == 0 && !r.Enabled {
		return nil, nil
	}
	var params map[string]jsontext.Value
	if err := json.Unmarshal(r.Params, &params); err != nil || len(params) != 1 || params[m.ParamKey] == nil {
		return nil, fmt.Errorf("%s 仅接受参数 %s", m.ID, m.ParamKey)
	}
	raw := params[m.ParamKey]
	if raw.Kind() == 'n' {
		return nil, fmt.Errorf("%s.%s 不能为 null", m.ID, m.ParamKey)
	}
	switch m.ParamType {
	case ParamTypeInt:
		var v int
		if json.Unmarshal(raw, &v) != nil || v < m.Min || v > m.Max {
			return nil, fmt.Errorf("%s.%s 必须是 %d–%d 的整数", m.ID, m.ParamKey, m.Min, m.Max)
		}
		return v, nil
	case ParamTypeString:
		var v string
		if json.Unmarshal(raw, &v) != nil || strings.TrimSpace(v) == "" {
			return nil, fmt.Errorf("%s.%s 需要非空字符串", m.ID, m.ParamKey)
		}
		return v, nil
	default:
		return nil, fmt.Errorf("%s 参数类型无效", m.ID)
	}
}
