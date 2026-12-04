package dbengine

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"Yearning-go/src/lib/enc"
	"Yearning-go/src/model"
	"engine/api"
	"engine/mongoconn"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestMongoLiveMetadataAdapter(t *testing.T) {
	address := os.Getenv("YEARNING_MONGO_TEST_ADDRESS")
	if address == "" {
		t.Skip("set YEARNING_MONGO_TEST_ADDRESS to run real MongoDB adapter tests")
	}
	authDB := os.Getenv("YEARNING_MONGO_TEST_AUTH_DB")
	if authDB == "" {
		authDB = "admin"
	}
	password := os.Getenv("YEARNING_MONGO_TEST_PASSWORD")
	source := &model.CoreDataSource{DBType: model.DBTypeMongoDB, Username: os.Getenv("YEARNING_MONGO_TEST_USERNAME"), Connection: &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: address, AuthDB: authDB}}}
	if password != "" {
		source.Password = enc.Encrypt(model.C.General.SecretKey, password)
		if source.Password == "" {
			t.Fatal("credential encryption failed")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	e := For(model.DBTypeMongoDB)
	if err := e.TestConnection(ctx, source, password); err != nil {
		t.Fatalf("adapter connection: %v", err)
	}
	if os.Getenv("YEARNING_MONGO_TEST_WRITES") != "1" {
		return
	}
	client, err := source.ConnectMongoContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mongoconn.Close(context.Background(), client) })
	database := "yearning_it_" + bson.NewObjectID().Hex()
	db := client.Database(database)
	names, err := db.ListCollectionNames(ctx, bson.D{})
	if err != nil || len(names) != 0 {
		t.Fatalf("cannot establish empty adapter fixture: %v", err)
	}
	if err := db.CreateCollection(ctx, "metadata"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if os.Getenv("YEARNING_KEEP_TEST_DATA") == "1" {
			t.Log("retained isolated test fixture")
			return
		}
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if err := db.Drop(cleanup); err != nil {
			t.Errorf("adapter fixture cleanup failed: %v", err)
		} else {
			t.Logf("cleaned isolated adapter database=%s", database)
		}
	})
	if err := db.CreateCollection(ctx, "empty"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Collection("metadata").InsertMany(ctx, []any{
		bson.D{{Key: "_id", Value: 1}, {Key: "value", Value: int32(7)}, {Key: "group", Value: "a"}},
		bson.D{{Key: "_id", Value: 2}, {Key: "value", Value: "text"}, {Key: "group", Value: "b"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.RunCommand(ctx, bson.D{{Key: "createIndexes", Value: "metadata"}, {Key: "indexes", Value: bson.A{bson.D{{Key: "key", Value: bson.D{{Key: "group", Value: 1}, {Key: "value", Value: -1}}}, {Key: "name", Value: "group_value"}, {Key: "unique", Value: true}}}}}).Err(); err != nil {
		t.Fatal(err)
	}
	t.Run("FieldsAndEmptyCollection", func(t *testing.T) {
		fields, err := e.TableFields(ctx, source, database, "metadata")
		if err != nil || len(fields) != 3 {
			t.Fatalf("fields: %v %v", fields, err)
		}
		if fields[0].Field != "_id" || fields[0].Key != "PRI" || fields[0].Null != "NO" || fields[2].Field != "value" || fields[2].Type != "int | string" {
			t.Fatalf("heterogeneous field metadata: %v", fields)
		}
		fields, err = e.TableFields(ctx, source, database, "empty")
		if err != nil || fields == nil || len(fields) != 0 {
			t.Fatalf("empty collection fields: %v %v", fields, err)
		}
	})
	t.Run("CompoundUniqueIndexOrder", func(t *testing.T) {
		indexes, err := e.TableIndexes(ctx, source, database, "metadata")
		if err != nil || len(indexes) != 3 {
			t.Fatalf("indexes: %v %v", indexes, err)
		}
		var compound []IndexInfo
		for _, index := range indexes {
			if index.NonUnique != 0 {
				t.Fatalf("unique index flag lost: %v", index)
			}
			if index.IndexName == "group_value" {
				compound = append(compound, index)
			}
		}
		if len(compound) != 2 || compound[0].Seq != 1 || compound[0].ColumnName != "group" || compound[1].Seq != 2 || compound[1].ColumnName != "value" {
			t.Fatalf("compound order: %v", compound)
		}
	})
	t.Run("TreeAndAdvisor", func(t *testing.T) {
		nodes, err := e.QueryTreeCollections(ctx, source, database)
		if err != nil || len(nodes) != 2 {
			t.Fatalf("collection tree: %v %v", nodes, err)
		}
		for _, node := range nodes {
			if node["db_type"] != model.DBTypeMongoDB {
				t.Fatalf("tree dialect missing: %v", node)
			}
		}
		schema, err := e.AdvisorTables(ctx, source, database, []string{"metadata"})
		if err != nil || !slices.Contains(schema, "metadata(_id, group, value)") {
			t.Fatalf("advisor sampling: %v %v", schema, err)
		}
	})
}
