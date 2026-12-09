package assistant

import (
	"context"
	"sort"

	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Collection validators and indexes are catalogs; sampling documents is forbidden.
func mongoCatalog(ctx context.Context, source *model.CoreDataSource, database, collection string) (tableMetadata, error) {
	out := tableMetadata{Name: collection, Fields: []dbengine.FieldInfo{}, Indexes: []dbengine.IndexInfo{}}
	client, err := source.ConnectMongo()
	if err != nil {
		return out, fail(6004)
	}
	defer client.Disconnect(context.Background())
	cur, err := client.Database(database).ListCollections(ctx, bson.D{{Key: "name", Value: collection}})
	if err != nil {
		return out, fail(6004)
	}
	defer cur.Close(ctx)
	var rows []struct {
		Options struct {
			Validator struct {
				Schema struct {
					Required   []string `bson:"required"`
					Properties map[string]struct {
						Type any `bson:"bsonType"`
					} `bson:"properties"`
				} `bson:"$jsonSchema"`
			} `bson:"validator"`
		} `bson:"options"`
	}
	if cur.All(ctx, &rows) != nil || len(rows) != 1 {
		return out, fail(6004)
	}
	schema := rows[0].Options.Validator.Schema
	if len(schema.Properties) > 500 {
		return out, fail(6004)
	}
	for name, property := range schema.Properties {
		kind, _ := property.Type.(string)
		if kind == "" {
			kind = "unknown"
		}
		nullable := "YES"
		for _, required := range schema.Required {
			if required == name {
				nullable = "NO"
			}
		}
		out.Fields = append(out.Fields, dbengine.FieldInfo{Field: name, Type: kind, Null: nullable, Collation: "utf8mb4_bin"})
	}
	sort.Slice(out.Fields, func(i, j int) bool { return out.Fields[i].Field < out.Fields[j].Field })
	out.Indexes, err = dbengine.For(source.DBType).TableIndexes(ctx, source, database, collection)
	if err != nil {
		return out, fail(6004)
	}
	return out, nil
}
