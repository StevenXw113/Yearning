package assistant

import (
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"context"
)

// Only validator and index catalogs are exposed to the assistant; no document sampling.
func mongoCatalog(ctx context.Context, source *model.CoreDataSource, database, collection string) (tableMetadata, error) {
	out := tableMetadata{Name: collection, Fields: []dbengine.FieldInfo{}, Indexes: []dbengine.IndexInfo{}}
	var err error
	out.Fields, err = dbengine.CatalogFields(ctx, source, database, collection)
	if err != nil {
		return out, fail(6004)
	}
	out.Indexes, err = dbengine.For(source.DBType).TableIndexes(ctx, source, database, collection)
	if err != nil {
		return out, fail(6004)
	}
	return out, nil
}
