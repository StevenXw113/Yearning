package assistant

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"Yearning-go/src/model"
	"engine/mongodb"
	"engine/mongoguard"
	"engine/rediscommand"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func validMongoField(name string) bool {
	return name != "" && len(name) <= 256 && !strings.ContainsAny(name, "$\x00") && !isCredentialColumn(name)
}

func parseMongo(text string, meta []tableMetadata) (*nativeStatement, error) {
	cmd, err := mongoguard.Parse(text)
	if err != nil {
		return nil, fail(6004)
	}
	op := ""
	switch cmd[0].Key {
	case "find", "count", "distinct":
		op = "select"
		if _, err = mongoguard.ValidateQuery(cmd); err != nil {
			return nil, fail(6004)
		}
	case "insert":
		op = "insert"
	case "update":
		op = "update"
	case "delete":
		op = "delete"
	case "createIndexes":
		op = "ddl"
	default:
		return nil, fail(6001)
	}
	if op != "select" {
		if _, err = mongodb.Validate(cmd); err != nil {
			return nil, fail(6004)
		}
	}
	table := mongodb.CommandCollection(cmd)
	if table == "" || len(table) > 256 {
		return nil, fail(6004)
	}
	if meta != nil && (len(meta) != 1 || meta[0].Name != table) {
		return nil, fail(6002)
	}
	// Only these top-level command fields can influence this single collection.
	allowed := map[string][]string{
		"find":          {"filter", "projection", "sort", "limit", "skip", "batchSize", "singleBatch"},
		"count":         {"query", "limit", "skip"},
		"distinct":      {"key", "query"},
		"insert":        {"documents", "ordered"},
		"update":        {"updates", "ordered"},
		"delete":        {"deletes", "ordered"},
		"createIndexes": {"indexes"},
	}
	for _, e := range cmd[1:] {
		if !slices.Contains(allowed[cmd[0].Key], e.Key) {
			return nil, fail(6004)
		}
	}
	fieldExists := func(name string) bool {
		if !validMongoField(name) {
			return false
		}
		if meta == nil || len(meta[0].Fields) == 0 {
			return true
		}
		root := strings.Split(name, ".")[0]
		for _, f := range meta[0].Fields {
			if f.Field == root {
				return true
			}
		}
		return root == "_id"
	}
	// Data/field documents are visited separately from fixed command grammar.
	var validateData func(any) error
	validateData = func(value any) error {
		switch x := value.(type) {
		case bson.D:
			for _, e := range x {
				if strings.HasPrefix(e.Key, "$") {
					if !slices.Contains([]string{"$eq", "$ne", "$gt", "$gte", "$lt", "$lte", "$in", "$nin", "$exists", "$and", "$or", "$nor", "$not", "$set", "$unset", "$inc", "$min", "$max", "$push", "$pull", "$addToSet", "$each"}, e.Key) {
						return fail(6004)
					}
				} else if !fieldExists(e.Key) {
					return fail(6004)
				}
				if err := validateData(e.Value); err != nil {
					return err
				}
			}
		case bson.A:
			for _, v := range x {
				if err := validateData(v); err != nil {
					return err
				}
			}
		case string:
			if err := credentialCheck(x); err != nil {
				return err
			}
		case bson.JavaScript, bson.CodeWithScope:
			return fail(6001)
		}
		return nil
	}
	get := func(doc bson.D, key string) any {
		for _, e := range doc {
			if e.Key == key {
				return e.Value
			}
		}
		return nil
	}
	switch op {
	case "select":
		for _, key := range []string{"filter", "query", "projection", "sort"} {
			if v := get(cmd, key); v != nil {
				if _, ok := v.(bson.D); !ok {
					return nil, fail(6004)
				}
			}
			if err := validateData(get(cmd, key)); err != nil {
				return nil, err
			}
		}
		if key := get(cmd, "key"); key != nil {
			if name, ok := key.(string); !ok || !fieldExists(name) {
				return nil, fail(6004)
			}
		}
		if cmd[0].Key == "distinct" && get(cmd, "key") == nil {
			return nil, fail(6004)
		}
	case "insert":
		docs, ok := get(cmd, "documents").(bson.A)
		if !ok || len(docs) == 0 || len(docs) > 100 {
			return nil, fail(6004)
		}
		for _, v := range docs {
			doc, ok := v.(bson.D)
			if !ok || len(doc) == 0 {
				return nil, fail(6004)
			}
			if err := validateData(doc); err != nil {
				return nil, err
			}
			if meta != nil {
				if err := validateMongoValues(doc, meta[0]); err != nil {
					return nil, err
				}
			}
			if meta != nil {
				for _, f := range meta[0].Fields {
					if f.Null == "NO" && f.Field != "_id" && get(doc, f.Field) == nil {
						return nil, fail(6004)
					}
				}
			}
		}
	case "update", "delete":
		key := "updates"
		if op == "delete" {
			key = "deletes"
		}
		clauses, ok := get(cmd, key).(bson.A)
		if !ok || len(clauses) == 0 || len(clauses) > 100 {
			return nil, fail(6004)
		}
		for _, item := range clauses {
			doc, ok := item.(bson.D)
			if !ok {
				return nil, fail(6004)
			}
			for _, e := range doc {
				allowedClause := []string{"q", "u", "multi", "upsert"}
				if op == "delete" {
					allowedClause = []string{"q", "limit"}
				}
				if !slices.Contains(allowedClause, e.Key) {
					return nil, fail(6004)
				}
			}
			if err := validateData(get(doc, "q")); err != nil {
				return nil, err
			}
			if op == "update" {
				update, ok := get(doc, "u").(bson.D)
				if !ok || len(update) == 0 {
					return nil, fail(6004)
				}
				for _, e := range update {
					if !slices.Contains([]string{"$set", "$unset", "$inc"}, e.Key) {
						return nil, fail(6004)
					}
					fields, ok := e.Value.(bson.D)
					if !ok || len(fields) == 0 {
						return nil, fail(6004)
					}
					for _, field := range fields {
						if !validMongoField(field.Key) {
							return nil, fail(6004)
						}
					}
				}
				if err := validateData(update); err != nil {
					return nil, err
				}
				if meta != nil {
					for _, e := range update {
						if e.Key == "$set" {
							doc, ok := e.Value.(bson.D)
							if !ok {
								return nil, fail(6004)
							}
							if err := validateMongoValues(doc, meta[0]); err != nil {
								return nil, err
							}
						}
					}
				}
				if get(doc, "upsert") == true {
					return nil, fail(6004)
				}
			}
		}
	case "ddl":
		indexes, ok := get(cmd, "indexes").(bson.A)
		if !ok || len(indexes) == 0 {
			return nil, fail(6004)
		}
		for _, v := range indexes {
			doc, ok := v.(bson.D)
			if !ok {
				return nil, fail(6004)
			}
			for _, e := range doc {
				if e.Key != "key" && e.Key != "name" {
					return nil, fail(6004)
				}
			}
			keys, ok := get(doc, "key").(bson.D)
			if !ok || len(keys) == 0 {
				return nil, fail(6004)
			}
			if name, ok := get(doc, "name").(string); !ok || name == "" {
				return nil, fail(6004)
			}
			for _, e := range keys {
				if !fieldExists(e.Key) || e.Value != int32(1) && e.Value != int32(-1) && e.Value != int64(1) && e.Value != int64(-1) {
					return nil, fail(6004)
				}
			}
		}
	}
	canonical, err := bson.MarshalExtJSON(cmd, true, false)
	if err != nil {
		return nil, fail(6004)
	}
	// Context distinguishes command grammar from identically named business fields.
	next := 0
	columns := map[string]string{}
	if meta != nil {
		for i, f := range meta[0].Fields {
			columns[f.Field] = fmt.Sprintf("column_%d", i+1)
		}
	}
	var scrub func(any, string) any
	scrub = func(value any, role string) any {
		switch x := value.(type) {
		case bson.D:
			out := []any{}
			for _, e := range x {
				key, child := e.Key, "literal"
				switch role {
				case "command":
					switch key {
					case cmd[0].Key:
						child = "collection"
					case "filter", "query", "projection", "sort", "documents":
						child = "fields"
					case "updates", "deletes":
						child = "clauses"
					case "indexes":
						child = "indexes"
					case "key":
						child = "column"
					}
				case "clauses":
					switch key {
					case "q":
						child = "fields"
					case "u":
						child = "fields"
					}
				case "indexes":
					if key == "key" {
						child = "fields"
					}
				default:
					child = "fields"
					if !strings.HasPrefix(key, "$") {
						if _, ok := columns[key]; !ok {
							columns[key] = fmt.Sprintf("column_%d", len(columns)+1)
						}
						key = columns[key]
					}
				}
				out = append(out, []any{key, scrub(e.Value, child)})
			}
			return out
		case bson.A:
			out := []any{}
			for _, v := range x {
				out = append(out, scrub(v, role))
			}
			return out
		default:
			if role == "collection" {
				return "table_1"
			}
			if role == "column" {
				if name, ok := x.(string); ok {
					if _, ok := columns[name]; !ok {
						columns[name] = fmt.Sprintf("column_%d", len(columns)+1)
					}
					return columns[name]
				}
			}
			next++
			return map[string]any{"type": fmt.Sprintf("%T", x), "marker": fmt.Sprintf("__value_%d__", next)}
		}
	}
	anon, err := json.Marshal(map[string]any{"command": cmd[0].Key, "document": scrub(cmd, "command")})
	return &nativeStatement{text: string(canonical), operation: op, tables: []string{table}, anonymous: string(anon)}, err
}

func validateMongoValues(doc bson.D, meta tableMetadata) error {
	for _, e := range doc {
		if !validMongoField(e.Key) {
			return fail(6004)
		}
		for _, f := range meta.Fields {
			if f.Field != e.Key {
				continue
			}
			if e.Value == nil {
				if f.Null == "NO" {
					return fail(6004)
				}
				continue
			}
			valid := true
			switch f.Type {
			case "string":
				_, valid = e.Value.(string)
			case "int":
				_, valid = e.Value.(int32)
			case "long":
				_, valid = e.Value.(int64)
			case "double":
				_, valid = e.Value.(float64)
			case "bool":
				_, valid = e.Value.(bool)
			case "object":
				_, valid = e.Value.(bson.D)
			case "array":
				_, valid = e.Value.(bson.A)
			case "date":
				_, valid = e.Value.(bson.DateTime)
			case "objectId":
				_, valid = e.Value.(bson.ObjectID)
			case "decimal":
				_, valid = e.Value.(bson.Decimal128)
			case "unknown":
			default:
				valid = false
			}
			if !valid {
				return fail(6004)
			}
		}
	}
	return nil
}

func parseRedis(text string) (*nativeStatement, error) {
	c, err := rediscommand.Parse(text)
	if err != nil {
		return nil, fail(6004)
	}
	keys := append(append([]string{}, c.SourceKeys...), c.DestinationKeys...)
	keys = slices.Compact(keys)
	if len(keys) == 0 || len(keys) > 12 {
		return nil, fail(6001)
	}
	op := "update"
	if c.Kind == rediscommand.KindQuery {
		op = "select"
	} else if c.Name == "DEL" || c.Name == "UNLINK" {
		op = "delete"
	} else if c.Name == "SET" || c.Name == "SETNX" || c.Name == "HSET" {
		op = "insert"
	}
	anon := []string{c.Name}
	for i := 1; i < len(c.Args); i++ {
		anon = append(anon, fmt.Sprintf("__arg_%d__", i))
	}
	body, _ := json.Marshal(anon)
	sort.Strings(keys)
	keys = slices.Compact(keys)
	return &nativeStatement{text: rediscommand.CommandText(c.Args), operation: op, tables: keys, anonymous: string(body)}, nil
}

func redisSourceBoundary(source *model.CoreDataSource, database string, statement *nativeStatement) error {
	if _, err := rediscommand.ParseDB(database); err != nil {
		return fail(6004)
	}
	if source.Connection == nil || source.Connection.Redis == nil {
		return fail(6004)
	}
	cfg := source.Connection.Redis
	if cfg.Mode == "proxy" && statement.operation != "select" {
		return fail(6001)
	}
	// Cross-key writes require topology/slot validation outside the assistant.
	if cfg.Mode == "cluster" && (database != "db0" && database != "0" || statement.operation != "select" && len(statement.tables) > 1) {
		return fail(6004)
	}
	return nil
}
