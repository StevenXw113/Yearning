package datasource

import (
	"context"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"time"
)

const maxMongoQueryBytes = 16 << 20

func mongoBudgetValue(v interface{}, ceiling int64) int64 {
	var n int64
	switch x := v.(type) {
	case int32:
		n = int64(x)
	case int64:
		n = x
	case int:
		n = int64(x)
	}
	if n <= 0 || n > ceiling {
		return ceiling
	}
	return n
}
func mongoField(cmd bson.D, key string) interface{} {
	for _, e := range cmd {
		if e.Key == key {
			return e.Value
		}
	}
	return nil
}
func mongoSet(cmd bson.D, key string, value interface{}) bson.D {
	for i := range cmd {
		if cmd[i].Key == key {
			cmd[i].Value = value
			return cmd
		}
	}
	return append(cmd, bson.E{Key: key, Value: value})
}

// boundedMongoQuery limits server batches before reading a reply. The BSON wire
// response still has MongoDB's document size bound; byte checks below are acceptance limits.
func boundedMongoQuery(cmd bson.D, rows int64) bson.D {
	if rows <= 0 || rows > 1000 {
		rows = 1000
	}
	cmd = append(bson.D(nil), cmd...)
	if len(cmd) == 0 {
		return cmd
	}
	switch cmd[0].Key {
	case "find":
		cmd = mongoSet(cmd, "limit", mongoBudgetValue(mongoField(cmd, "limit"), rows))
		cmd = mongoSet(cmd, "batchSize", mongoBudgetValue(mongoField(cmd, "batchSize"), rows))
		cmd = mongoSet(cmd, "singleBatch", true)
	case "aggregate":
		if p, ok := mongoField(cmd, "pipeline").(bson.A); ok {
			p = append(append(bson.A(nil), p...), bson.D{{Key: "$limit", Value: rows}})
			cmd = mongoSet(cmd, "pipeline", p)
		}
		cmd = mongoSet(cmd, "cursor", bson.D{{Key: "batchSize", Value: rows}})
	case "listCollections", "listIndexes":
		cmd = mongoSet(cmd, "cursor", bson.D{{Key: "batchSize", Value: rows}})
	case "count", "distinct":
	default:
		return cmd
	}
	return mongoSet(cmd, "maxTimeMS", mongoBudgetValue(mongoField(cmd, "maxTimeMS"), int64(mongoCommandTimeout/time.Millisecond)))
}

// RunCommand does not own a driver cursor, so close a remaining server cursor explicitly.
func closeMongoQueryCursor(client *mongo.Client, schema string, raw bson.M) {
	cur, ok := asMap(raw["cursor"])
	if !ok {
		return
	}
	id, ok := cur["id"].(int64)
	if !ok || id == 0 {
		return
	}
	ns, ok := cur["ns"].(string)
	if !ok || len(ns) <= len(schema)+1 || ns[:len(schema)+1] != schema+"." {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = client.Database(schema).RunCommand(ctx, bson.D{{Key: "killCursors", Value: ns[len(schema)+1:]}, {Key: "cursors", Value: bson.A{id}}}).Err()
}
