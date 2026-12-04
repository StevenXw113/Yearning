package model

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/lib/enc"
	"engine/api"
	"engine/mongoconn"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestMongoLiveMetadata(t *testing.T) {
	address := os.Getenv("YEARNING_MONGO_TEST_ADDRESS")
	if address == "" {
		t.Skip("set YEARNING_MONGO_TEST_ADDRESS to run real MongoDB metadata tests")
	}
	authDB := os.Getenv("YEARNING_MONGO_TEST_AUTH_DB")
	if authDB == "" {
		authDB = "admin"
	}
	source := &CoreDataSource{DBType: DBTypeMongoDB,
		Username:   os.Getenv("YEARNING_MONGO_TEST_USERNAME"),
		Connection: &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: address, AuthDB: authDB}},
	}
	if password := os.Getenv("YEARNING_MONGO_TEST_PASSWORD"); password != "" {
		source.Password = enc.Encrypt(C.General.SecretKey, password)
		if source.Password == "" {
			t.Fatal("could not encrypt in-memory test credential")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client, err := source.ConnectMongoContext(ctx)
	if err != nil {
		t.Fatalf("model connection using encrypted credential failed: %v", err)
	}
	t.Cleanup(func() { _ = mongoconn.Close(context.Background(), client) })
	if os.Getenv("YEARNING_MONGO_TEST_WRITES") != "1" {
		t.Log("encrypted model connection passed; metadata fixtures require YEARNING_MONGO_TEST_WRITES=1")
		return
	}
	database := "yearning_it_" + bson.NewObjectID().Hex()
	db := client.Database(database)
	names, err := db.ListCollectionNames(ctx, bson.D{})
	if err != nil || len(names) != 0 {
		t.Fatalf("cannot establish empty isolated metadata database: %v", err)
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
		if !strings.HasPrefix(database, "yearning_it_") || len(database) != len("yearning_it_")+24 {
			t.Error("refused invalid metadata database cleanup")
			return
		}
		if err := db.Drop(cleanup); err != nil {
			t.Errorf("metadata fixture cleanup failed: %v", err)
		} else {
			t.Logf("cleaned isolated metadata database=%s", database)
		}
	})
	if _, err := db.Collection("metadata").InsertOne(ctx, bson.D{{Key: "_id", Value: 1}, {Key: "name", Value: "fixture"}, {Key: "count", Value: 2}}); err != nil {
		t.Fatal(err)
	}
	names, err = source.MongoDatabasesContext(ctx)
	if err != nil || !slices.Contains(names, database) {
		t.Fatalf("metadata database missing: %v", err)
	}
	for name := range MongoSystemDB {
		if slices.Contains(names, name) {
			t.Fatalf("system database %s leaked into metadata", name)
		}
	}
	collections, err := source.MongoCollectionsContext(ctx, database)
	if err != nil || !slices.Contains(collections, "metadata") {
		t.Fatalf("metadata collection missing: %v", err)
	}
	schema, err := source.MongoCollectionSchemaContext(ctx, database, []string{"metadata"})
	if err != nil || len(schema) != 1 || schema[0] != "metadata(_id, count, name)" {
		t.Fatalf("field sampling mismatch: %v %v", schema, err)
	}
	source.ExcludeDbList = database
	names, err = source.MongoDatabasesContext(ctx)
	if err != nil || slices.Contains(names, database) {
		t.Fatalf("excluded database still visible: %v", err)
	}
}
