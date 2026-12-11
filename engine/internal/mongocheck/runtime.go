package mongocheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Evidence is a bounded observation, not an atomic snapshot or a write guarantee.
type Evidence struct {
	Version         string       `json:"version"`
	ObservedAt      string       `json:"observed_at"`
	Runtime         Topology     `json:"runtime"`
	CurrentMetadata []Collection `json:"current_metadata"`
	FinalMetadata   []Collection `json:"final_metadata"`
	Plans           []Plan       `json:"plans"`
}

type Topology struct {
	Status         string `json:"status"`
	Kind           string `json:"kind"`
	Writable       *bool  `json:"writable,omitempty"`
	SetName        string `json:"set_name,omitempty"`
	MaxWireVersion int32  `json:"max_wire_version,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

type Collection struct {
	Database    string            `json:"database"`
	Name        string            `json:"name"`
	Status      string            `json:"status"` // known / absent / unknown
	Type        string            `json:"type,omitempty"`
	Options     json.RawMessage   `json:"options,omitempty"`
	UUID        json.RawMessage   `json:"uuid,omitempty"`
	Indexes     []json.RawMessage `json:"indexes,omitempty"`
	IndexStatus string            `json:"index_status"`
	Reason      string            `json:"reason,omitempty"`
	Projected   bool              `json:"projected,omitempty"`
}

type Plan struct {
	Operation      int      `json:"operation"`
	Status         string   `json:"status"` // known / unknown / not_applicable
	Stages         []string `json:"stages,omitempty"`
	Indexes        []string `json:"indexes,omitempty"`
	CollectionScan bool     `json:"collection_scan"`
	BlockingSort   bool     `json:"blocking_sort"`
	Reason         string   `json:"reason,omitempty"`
}

func extJSON(v any) json.RawMessage {
	b, err := bson.MarshalExtJSON(v, true, false)
	if err != nil {
		return nil
	}
	return b
}

func unknownCollection(db, name, reason string) Collection {
	return Collection{Database: db, Name: name, Status: "unknown", IndexStatus: "unknown", Reason: reason}
}

func probeReason(err error) string {
	if err == nil {
		return ""
	}
	if mongo.IsTimeout(err) {
		return "TIMEOUT"
	}
	var commandErr mongo.CommandError
	if mongo.IsNetworkError(err) {
		return "NETWORK_ERROR"
	}
	if errors.As(err, &commandErr) {
		if commandErr.Code == 13 || commandErr.Code == 18 {
			return "PERMISSION_DENIED"
		}
		return fmt.Sprintf("COMMAND_ERROR_%d", commandErr.Code)
	}
	return "PROBE_FAILED"
}

// Probe never runs executionStats or explain-wrapped writes supplied by a caller.
// Only server queryPlanner is requested, with a single shared ten-second budget.
func Probe(ctx context.Context, client *mongo.Client, database string, cmd *Command) *Evidence {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	e := &Evidence{Version: "mongo.runtime.v1", ObservedAt: time.Now().UTC().Format(time.RFC3339Nano), Runtime: Topology{Status: "unknown", Kind: "unknown", Reason: "NOT_CONNECTED"}}
	if client != nil {
		var hello struct {
			Writable       *bool  `bson:"isWritablePrimary"`
			SetName        string `bson:"setName"`
			Msg            string `bson:"msg"`
			MaxWireVersion int32  `bson:"maxWireVersion"`
		}
		if err := client.Database("admin").RunCommand(ctx, bson.D{{Key: "hello", Value: 1}}).Decode(&hello); err != nil {
			e.Runtime.Reason = probeReason(err)
		} else if hello.Writable != nil {
			kind := "standalone"
			if hello.SetName != "" {
				kind = "replica_set"
			}
			if hello.Msg == "isdbgrid" {
				kind = "mongos"
			}
			e.Runtime = Topology{Status: "known", Kind: kind, Writable: hello.Writable, SetName: hello.SetName, MaxWireVersion: hello.MaxWireVersion}
		}
	}
	targets := [][2]string{}
	if cmd.Coll != "" {
		db, name := database, cmd.Coll
		if cmd.Name == "renamecollection" {
			db, name, _ = strings.Cut(cmd.Coll, ".")
		}
		targets = append(targets, [2]string{db, name})
	}
	if cmd.Name == "renamecollection" {
		to, _ := cmd.Lookup("to")
		if ns, ok := to.(string); ok {
			db, name, _ := strings.Cut(ns, ".")
			targets = append(targets, [2]string{db, name})
		}
	}
	for _, target := range targets {
		e.CurrentMetadata = append(e.CurrentMetadata, probeCollection(ctx, client, target[0], target[1]))
	}
	e.FinalMetadata = projectMetadata(cmd, e.CurrentMetadata)
	e.Plans = probePlans(ctx, client, database, cmd)
	return e
}

func probeCollection(ctx context.Context, client *mongo.Client, database, name string) Collection {
	out := unknownCollection(database, name, "NOT_CONNECTED")
	if client == nil {
		return out
	}
	db := client.Database(database)
	cur, err := db.ListCollections(ctx, bson.D{{Key: "name", Value: name}}, options.ListCollections().SetBatchSize(2))
	if err != nil {
		out.Reason = probeReason(err)
		return out
	}
	defer cur.Close(context.WithoutCancel(ctx))
	if !cur.Next(ctx) {
		if err := cur.Err(); err != nil {
			out.Reason = probeReason(err)
			return out
		}
		out.Status, out.IndexStatus, out.Reason = "absent", "not_applicable", ""
		return out
	}
	var entry struct {
		Name    string `bson:"name"`
		Type    string `bson:"type"`
		Options bson.D `bson:"options"`
		Info    struct {
			UUID bson.Binary `bson:"uuid"`
		} `bson:"info"`
	}
	if err := cur.Decode(&entry); err != nil {
		out.Reason = "INVALID_METADATA"
		return out
	}
	out.Status, out.Type, out.Options, out.Reason = "known", entry.Type, extJSON(entry.Options), ""
	if len(out.Options) > 64<<10 {
		out.Status = "unknown"
		out.Options = nil
		out.Reason = "METADATA_BUDGET_EXCEEDED"
		return out
	}
	if len(entry.Info.UUID.Data) > 0 {
		out.UUID = extJSON(bson.D{{Key: "uuid", Value: entry.Info.UUID}})
	}
	indexes, err := db.Collection(name).Indexes().List(ctx, options.ListIndexes().SetBatchSize(128))
	if err != nil {
		out.Reason = probeReason(err)
		return out
	}
	defer indexes.Close(context.WithoutCancel(ctx))
	indexBytes := 0
	for indexes.Next(ctx) {
		if len(out.Indexes) >= 128 {
			out.Reason = "METADATA_BUDGET_EXCEEDED"
			return out
		}
		var index bson.D
		if indexes.Decode(&index) != nil {
			out.Reason = "INVALID_INDEX_METADATA"
			return out
		}
		encoded := extJSON(index)
		indexBytes += len(encoded)
		if indexBytes > 128<<10 {
			out.Indexes = nil
			out.Reason = "METADATA_BUDGET_EXCEEDED"
			return out
		}
		out.Indexes = append(out.Indexes, encoded)
	}
	if err := indexes.Err(); err != nil {
		out.Reason = probeReason(err)
		return out
	}
	out.IndexStatus = "known"
	return out
}

func document(raw json.RawMessage) bson.D {
	var d bson.D
	_ = bson.UnmarshalExtJSON(raw, true, &d)
	return d
}

func field(d bson.D, key string) any {
	for _, v := range d {
		if v.Key == key {
			return v.Value
		}
	}
	return nil
}
func setField(d bson.D, key string, value any) bson.D {
	for i := range d {
		if d[i].Key == key {
			d[i].Value = value
			return d
		}
	}
	return append(d, bson.E{Key: key, Value: value})
}

func projectMetadata(cmd *Command, current []Collection) []Collection {
	out := append([]Collection(nil), current...)
	if len(out) == 0 {
		return out
	}
	c := &out[0]
	if c.Status == "absent" && (cmd.Name == "insert" || cmd.Name == "createindexes") {
		c.Projected = true
		c.Status = "known"
		c.Type = "collection"
		c.Options = extJSON(bson.D{})
		c.IndexStatus = "known"
		c.Indexes = []json.RawMessage{extJSON(bson.D{{Key: "name", Value: "_id_"}, {Key: "key", Value: bson.D{{Key: "_id", Value: 1}}}})}
	}
	if c.Status == "absent" && (cmd.Name == "update" || cmd.Name == "findandmodify") {
		upsert, _ := cmd.Lookup("upsert")
		for _, entry := range cmdEntries(cmd, "updates") {
			if field(entry, "upsert") == true {
				upsert = true
			}
		}
		if upsert == true {
			c.Projected = true
			c.Status = "unknown"
			c.Reason = "UPSERT_MAY_CREATE_COLLECTION"
		}
	}
	switch cmd.Name {
	case "create":
		c.Projected = true
		if c.Status != "absent" {
			c.Status = "unknown"
			c.Reason = "CREATE_REQUIRES_ABSENT_COLLECTION"
			break
		}
		c.Status, c.Type, c.IndexStatus = "known", "collection", "known"
		opts := bson.D{}
		for _, v := range cmd.bson[1:] {
			if v.Key != "writeConcern" && v.Key != "comment" && v.Key != "maxTimeMS" {
				opts = append(opts, v)
			}
		}
		if field(opts, "viewOn") != nil {
			c.Type = "view"
			c.IndexStatus = "not_applicable"
		} else {
			c.Indexes = []json.RawMessage{extJSON(bson.D{{Key: "name", Value: "_id_"}, {Key: "key", Value: bson.D{{Key: "_id", Value: 1}}}})}
		}
		c.Options = extJSON(opts)
		if field(opts, "timeseries") != nil || field(opts, "clusteredIndex") != nil {
			c.IndexStatus = "unknown"
			c.Reason = "SERVER_GENERATED_INDEXES"
		}
	case "drop":
		c.Projected = true
		c.Status = "absent"
		c.IndexStatus = "not_applicable"
		c.Indexes = nil
	case "renamecollection":
		for i := range out {
			out[i].Projected = true
		}
		if len(out) != 2 || c.Status != "known" {
			c.Status = "unknown"
			c.Reason = "RENAME_METADATA_UNAVAILABLE"
			break
		}
		source := *c
		dest := &out[1]
		dropTarget, _ := cmd.Lookup("dropTarget")
		if dest.Status != "absent" && !(dest.Status == "known" && dropTarget == true) {
			dest.Status = "unknown"
			dest.Reason = "RENAME_TARGET_CONFLICT"
			break
		}
		source.Database, source.Name = dest.Database, dest.Name
		*dest = source
		c.Status = "absent"
		c.IndexStatus = "not_applicable"
		c.Indexes = nil
	case "createindexes":
		c.Projected = true
		if c.Status != "known" || c.IndexStatus != "known" {
			c.IndexStatus = "unknown"
			c.Reason = "INDEX_BASELINE_UNAVAILABLE"
			break
		}
		arr, _ := field(cmd.bson, "indexes").(bson.A)
		c.Indexes = append([]json.RawMessage(nil), c.Indexes...)
		for _, v := range arr {
			index, ok := v.(bson.D)
			if !ok {
				c.IndexStatus = "unknown"
				break
			}
			name, nameOK := field(index, "name").(string)
			keys, keysOK := field(index, "key").(bson.D)
			if !nameOK || name == "" || !keysOK || len(keys) == 0 {
				c.IndexStatus = "unknown"
				c.Reason = "INVALID_INDEX_DEFINITION"
				break
			}
			duplicate := false
			for _, existing := range c.Indexes {
				existingName, _ := field(document(existing), "name").(string)
				if existingName == name {
					duplicate = true
					// Server equivalence includes options and ordered keys; do not guess it.
					c.IndexStatus = "unknown"
					c.Reason = "INDEX_NAME_ALREADY_EXISTS"
				}
			}
			if !duplicate {
				c.Indexes = append(c.Indexes, extJSON(index))
			}
		}
	case "dropindexes":
		c.Projected = true
		if c.IndexStatus != "known" {
			break
		}
		target := field(cmd.bson, "index")
		name, ok := target.(string)
		if !ok {
			c.IndexStatus = "unknown"
			c.Reason = "UNSUPPORTED_INDEX_SELECTOR"
			break
		}
		kept := []json.RawMessage{}
		found := name == "*"
		for _, index := range c.Indexes {
			n, _ := field(document(index), "name").(string)
			if n == name || name == "*" && n != "_id_" {
				found = true
				continue
			}
			kept = append(kept, index)
		}
		if !found || name == "_id_" {
			c.IndexStatus = "unknown"
			c.Reason = "INVALID_INDEX_SELECTOR"
			break
		}
		c.Indexes = kept
	case "collmod":
		c.Projected = true
		opts := document(c.Options)
		for _, v := range cmd.bson[1:] {
			switch v.Key {
			case "validator", "validationLevel", "validationAction", "expireAfterSeconds", "cappedSize", "cappedMax":
				opts = setField(opts, v.Key, v.Value)
			case "comment", "writeConcern", "maxTimeMS":
			default:
				c.Status = "unknown"
				c.Reason = "UNSUPPORTED_METADATA_PROJECTION"
			}
		}
		c.Options = extJSON(opts)
	case "converttocapped":
		c.Projected = true
		c.Options = extJSON(setField(document(c.Options), "capped", true))
	}
	return out
}

func cmdEntries(cmd *Command, key string) []bson.D {
	arr, _ := field(cmd.bson, key).(bson.A)
	out := make([]bson.D, 0, len(arr))
	for _, v := range arr {
		if d, ok := v.(bson.D); ok {
			out = append(out, d)
		}
	}
	return out
}

func probePlans(ctx context.Context, client *mongo.Client, database string, cmd *Command) []Plan {
	switch cmd.Name {
	case "find", "aggregate", "count", "distinct", "update", "delete", "findandmodify":
	default:
		return []Plan{{Status: "not_applicable", Reason: "COMMAND_HAS_NO_SELECTION_PLAN"}}
	}
	if client == nil {
		return []Plan{{Status: "unknown", Reason: "NOT_CONNECTED"}}
	}
	commands := []bson.D{cmd.bson}
	key := ""
	if cmd.Name == "update" {
		key = "updates"
	}
	if cmd.Name == "delete" {
		key = "deletes"
	}
	if key != "" {
		entries, _ := field(cmd.bson, key).(bson.A)
		if len(entries) == 0 || len(entries) > 32 {
			return []Plan{{Status: "unknown", Reason: "PLAN_OPERATION_BUDGET"}}
		}
		commands = nil
		for _, entry := range entries {
			commands = append(commands, setField(append(bson.D(nil), cmd.bson...), key, bson.A{entry}))
		}
	}
	plans := make([]Plan, 0, len(commands))
	for i, command := range commands {
		// writeConcern is not accepted by explain. Other semantic options stay intact.
		inner := bson.D{}
		for _, v := range command {
			if v.Key != "writeConcern" {
				inner = append(inner, v)
			}
		}
		var raw bson.M
		planCtx, stop := context.WithTimeout(ctx, 2*time.Second)
		err := client.Database(database).RunCommand(planCtx, bson.D{{Key: "explain", Value: inner}, {Key: "verbosity", Value: "queryPlanner"}}).Decode(&raw)
		stop()
		p := Plan{Operation: i, Status: "unknown"}
		if err != nil {
			p.Reason = probeReason(err)
		} else {
			p = analyzePlan(raw)
			p.Operation = i
		}
		plans = append(plans, p)
	}
	return plans
}

// Analyze only winning branches. Rejected plans, server diagnostics and filter
// literals cannot turn an indexed winner into a false COLLSCAN finding.
func analyzePlan(raw bson.M) Plan {
	p := Plan{Status: "unknown", Reason: "WINNING_PLAN_UNAVAILABLE"}
	stages, indexes := map[string]bool{}, map[string]bool{}
	planners := 0
	incomplete := false
	var winning func(any)
	winning = func(v any) {
		switch x := v.(type) {
		case bson.M:
			if x["stage"] == nil && x["queryPlan"] == nil && x["winningPlan"] == nil {
				incomplete = true
			}
			if s, ok := x["stage"].(string); ok {
				stages[s] = true
				switch s {
				case "COLLSCAN", "IXSCAN", "FETCH", "EOF", "IDHACK", "EXPRESS_IXSCAN", "EXPRESS_CLUSTERED_IXSCAN", "EXPRESS_UPDATE", "EXPRESS_DELETE", "CLUSTERED_IXSCAN", "LIMIT", "SKIP", "SORT", "SORT_KEY_GENERATOR", "SORT_MERGE", "COUNT", "COUNT_SCAN", "DISTINCT_SCAN", "OR", "AND_SORTED", "AND_HASH", "PROJECTION_DEFAULT", "PROJECTION_SIMPLE", "PROJECTION_COVERED", "SHARD_MERGE", "SHARD_MERGE_SORT", "SHARD_WRITE", "SINGLE_SHARD", "SHARDING_FILTER", "UPDATE", "DELETE", "TEXT_MATCH", "TEXT_OR", "TEXT", "GEO_NEAR_2D", "GEO_NEAR_2DSPHERE", "RETURN_KEY", "SUBPLAN", "CACHED_PLAN":
				default:
					incomplete = true
				}
			}
			if n, ok := x["indexName"].(string); ok {
				indexes[n] = true
			}
			for k, child := range x {
				switch k {
				case "inputStage", "inputStages", "outerStage", "innerStage", "queryPlan", "shards", "winningPlan":
					winning(child)
				}
			}
		case bson.A:
			if len(x) == 0 {
				incomplete = true
			}
			for _, child := range x {
				winning(child)
			}
		default:
			incomplete = true
		}
	}
	var scan func(any)
	scan = func(v any) {
		switch x := v.(type) {
		case bson.M:
			if planner, ok := x["queryPlanner"].(bson.M); ok {
				planners++
				if planner["winningPlan"] == nil {
					incomplete = true
				}
				winning(planner["winningPlan"])
			}
			if _, ok := x["$sort"]; ok {
				stages["SORT"] = true
			}
			for k, child := range x {
				switch k {
				case "shards":
					if shards, ok := child.(bson.M); ok {
						for _, shard := range shards {
							before := planners
							scan(shard)
							if planners == before {
								incomplete = true
							}
						}
					} else {
						scan(child)
					}
				case "stages", "$cursor", "$geoNearCursor", "splitPipeline", "shardsPart", "mergerPart":
					scan(child)
				}
			}
		case bson.A:
			for _, child := range x {
				scan(child)
			}
		}
	}
	scan(normalizePlan(raw))
	if len(stages) > 0 && planners > 0 && !incomplete {
		p.Status, p.Reason = "known", ""
	}
	for s := range stages {
		p.Stages = append(p.Stages, s)
		if s == "COLLSCAN" {
			p.CollectionScan = true
		}
		if s == "SORT" {
			p.BlockingSort = true
		}
	}
	for n := range indexes {
		p.Indexes = append(p.Indexes, n)
	}
	sort.Strings(p.Stages)
	sort.Strings(p.Indexes)
	return p
}

func normalizePlan(v any) any {
	switch x := v.(type) {
	case bson.D:
		m := bson.M{}
		for _, e := range x {
			m[e.Key] = normalizePlan(e.Value)
		}
		return m
	case bson.M:
		m := bson.M{}
		for k, v := range x {
			m[k] = normalizePlan(v)
		}
		return m
	case bson.A:
		a := make(bson.A, len(x))
		for i, v := range x {
			a[i] = normalizePlan(v)
		}
		return a
	}
	return v
}
