package assistant

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"Yearning-go/src/lib/dbengine"
	"engine/rediscommand"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func nativeSeed(kind string, req *turnRequest, meta tableMetadata) (string, []string, error) {
	switch kind {
	case "postgres":
		fillNaturalValues(req, meta)
		q := func(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
		literal := func(f dbengine.FieldInfo, v *string) (string, error) {
			if err := validatePGValue(f, v); err != nil {
				return "", err
			}
			if v == nil {
				return "NULL", nil
			}
			if f.Type == "boolean" || decimalValuePattern.MatchString(*v) && strings.Contains(" smallint integer bigint numeric real double precision ", " "+f.Type+" ") {
				return *v, nil
			}
			return "'" + strings.ReplaceAll(*v, "'", "''") + "'", nil
		}
		return seedSQLWith(req, meta, q, literal)
	case "mongodb":
		fillNaturalValues(req, meta)
		values, err := mongoBindings(req.Values, meta)
		if err != nil {
			return "", nil, err
		}
		filters, err := mongoBindings(req.Filters, meta)
		if err != nil {
			return "", nil, err
		}
		var cmd bson.D
		switch req.Operation {
		case "select":
			cmd = bson.D{{Key: "find", Value: meta.Name}, {Key: "filter", Value: filters}, {Key: "limit", Value: int32(100)}}
			if len(req.SelectColumns) > 0 {
				p := bson.D{}
				for _, c := range req.SelectColumns {
					p = append(p, bson.E{Key: c, Value: int32(1)})
				}
				cmd = append(cmd, bson.E{Key: "projection", Value: p})
			}
		case "insert":
			missing := []string{}
			for _, f := range meta.Fields {
				if f.Field != "_id" && f.Null == "NO" {
					if _, ok := req.Values[f.Field]; !ok {
						missing = append(missing, f.Field)
					}
				}
			}
			if len(missing) > 0 {
				return "", missing, nil
			}
			if len(values) == 0 {
				return "", []string{"提供写入字段；无字段校验规则时可粘贴完整 MongoDB JSON 命令"}, nil
			}
			cmd = bson.D{{Key: "insert", Value: meta.Name}, {Key: "documents", Value: bson.A{values}}}
		case "update":
			if len(values) == 0 || len(filters) == 0 {
				return "", []string{"提供写入字段及非空筛选条件"}, nil
			}
			cmd = bson.D{{Key: "update", Value: meta.Name}, {Key: "updates", Value: bson.A{bson.D{{Key: "q", Value: filters}, {Key: "u", Value: bson.D{{Key: "$set", Value: values}}}, {Key: "multi", Value: false}}}}}
		case "delete":
			if len(filters) == 0 {
				return "", []string{"提供非空删除筛选条件"}, nil
			}
			cmd = bson.D{{Key: "delete", Value: meta.Name}, {Key: "deletes", Value: bson.A{bson.D{{Key: "q", Value: filters}, {Key: "limit", Value: int32(1)}}}}}
		case "ddl":
			if len(req.SelectColumns) == 0 {
				return "", []string{"按顺序选择普通索引字段"}, nil
			}
			keys := bson.D{}
			for _, c := range req.SelectColumns {
				keys = append(keys, bson.E{Key: c, Value: int32(1)})
			}
			cmd = bson.D{{Key: "createIndexes", Value: meta.Name}, {Key: "indexes", Value: bson.A{bson.D{{Key: "key", Value: keys}, {Key: "name", Value: "idx_assistant_" + strings.Join(req.SelectColumns, "_")}}}}}
		default:
			return "", nil, fail(6001)
		}
		text, err := bson.MarshalExtJSON(cmd, true, false)
		return string(text), nil, err
	case "redis":
		fillNaturalValues(req, tableMetadata{Fields: []dbengine.FieldInfo{{Field: "value"}}})
		args := []string{}
		switch req.Operation {
		case "select":
			args = []string{"GET", meta.Name}
		case "delete":
			args = []string{"DEL", meta.Name}
		case "insert", "update":
			value, ok := req.Values["value"]
			if !ok || value == nil {
				return "", []string{"提供 value:值；Hash、列表等操作可粘贴明确的 Redis 原生命令"}, nil
			}
			args = []string{"SET", meta.Name, *value}
		default:
			return "", nil, fail(6001)
		}
		return rediscommand.CommandText(args), nil, nil
	}
	return "", nil, fail(6004)
}

func mongoBindings(values map[string]*string, meta tableMetadata) (bson.D, error) {
	out := bson.D{}
	keys := []string{}
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !validMongoField(k) {
			return nil, fail(6004)
		}
		var f *dbengine.FieldInfo
		for i := range meta.Fields {
			if meta.Fields[i].Field == k {
				f = &meta.Fields[i]
			}
		}
		if f == nil && len(meta.Fields) > 0 {
			return nil, fail(6004)
		}
		var value any
		if values[k] != nil {
			value = *values[k]
			if f != nil {
				switch f.Type {
				case "int", "long":
					n, err := strconv.ParseInt(*values[k], 10, 64)
					if err != nil {
						return nil, fail(6004)
					}
					value = n
					if f.Type == "int" {
						if !integerWithin(*values[k], 32, false) {
							return nil, fail(6004)
						}
						value = int32(n)
					}
				case "double":
					n, err := strconv.ParseFloat(*values[k], 64)
					if err != nil {
						return nil, fail(6004)
					}
					value = n
				case "bool":
					if *values[k] != "true" && *values[k] != "false" {
						return nil, fail(6004)
					}
					value = *values[k] == "true"
				case "object", "array":
					return nil, fail(6004)
				case "string", "unknown":
				default:
					return nil, fail(6004)
				}
			}
		} else if f != nil && f.Null == "NO" {
			return nil, fail(6004)
		}
		out = append(out, bson.E{Key: k, Value: value})
	}
	return out, nil
}

// JSON validation here keeps the optional command editor separate from prose.
func looksNativeCommand(kind, text string) bool {
	if kind == "mongodb" {
		return strings.HasPrefix(strings.TrimSpace(text), "{") && json.Valid([]byte(text))
	}
	if kind == "redis" {
		args, err := rediscommand.Split(text)
		return err == nil && len(args) > 0 && rediscommand.KnownCommand(args[0])
	}
	return false
}
