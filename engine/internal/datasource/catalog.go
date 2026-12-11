package datasource

import (
	"context"
	model "engine/internal/sourceconn"
	"engine/mongoconn"
	"errors"
	"go.mongodb.org/mongo-driver/v2/bson"
	"sort"
)

// Collection validators and indexes are catalogs; sampling documents is forbidden.
func (mongoEngine) CatalogFields(ctx context.Context, source *model.CoreDataSource, database, collection string) ([]FieldInfo, error) {
	out := struct{ Fields []FieldInfo }{Fields: []FieldInfo{}}
	client, err := source.ConnectMongoContext(ctx)
	if err != nil {
		return nil, errors.New("MongoDB 集合目录读取失败")
	}
	defer mongoconn.Close(ctx, client)
	cur, err := client.Database(database).ListCollections(ctx, bson.D{{Key: "name", Value: collection}})
	if err != nil {
		return nil, errors.New("MongoDB 集合目录读取失败")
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
		return nil, errors.New("MongoDB 集合目录读取失败")
	}
	schema := rows[0].Options.Validator.Schema
	if len(schema.Properties) > 500 {
		return nil, errors.New("MongoDB 集合目录读取失败")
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
		out.Fields = append(out.Fields, FieldInfo{Field: name, Type: kind, Null: nullable, Collation: "utf8mb4_bin"})
	}
	sort.Slice(out.Fields, func(i, j int) bool { return out.Fields[i].Field < out.Fields[j].Field })
	return out.Fields, nil
}
