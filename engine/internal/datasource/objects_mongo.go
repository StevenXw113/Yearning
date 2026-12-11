package datasource

import (
	"context"
	model "engine/internal/sourceconn"
	"engine/mongoconn"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func (mongoEngine) ObjectTabs() []string { return []string{"fields", "indexes", "options", "overview"} }

func (e mongoEngine) InspectObject(ctx context.Context, src *model.CoreDataSource, r ObjectRequest) (*ObjectDetail, error) {
	if err := objectSupported(e, r); err != nil {
		return nil, err
	}
	if r.Tab == "fields" || r.Tab == "indexes" {
		detail, err := objectStructure(ctx, e, src, r)
		if err == nil && r.Tab == "fields" {
			detail.Sampled = model.MongoSampleSize
		}
		return detail, err
	}
	client, err := src.ConnectMongo()
	if err != nil {
		return nil, err
	}
	defer mongoconn.Close(ctx, client)
	db := client.Database(r.Database)
	if r.Tab == "options" {
		cur, err := db.ListCollections(ctx, bson.D{{Key: "name", Value: r.Object}})
		if err != nil {
			return nil, err
		}
		defer cur.Close(ctx)
		var rows []bson.M
		if err := cur.All(ctx, &rows); err != nil {
			return nil, err
		}
		return objectRows(rows)
	}
	var result bson.M
	if err := db.RunCommand(ctx, bson.D{{Key: "collStats", Value: r.Object}, {Key: "scale", Value: 1}}).Decode(&result); err != nil {
		return nil, err
	}
	// Keep stats useful and compact; omit internal storage-engine diagnostics.
	row := map[string]any{}
	for _, key := range []string{"ns", "count", "size", "avgObjSize", "storageSize", "totalIndexSize", "nindexes", "capped", "max", "maxSize", "sharded"} {
		if v, ok := result[key]; ok {
			row[key] = v
		}
	}
	return &ObjectDetail{Rows: []map[string]any{row}}, nil
}
