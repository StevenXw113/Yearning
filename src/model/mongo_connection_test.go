package model

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestMongoConfigMapsConnectionFields(t *testing.T) {
	s := &CoreDataSource{Connection: mongoTestConnection("mongo1:27017,mongo2:27018", 27019, "accounts"), Username: "user", CAFile: "ca", Cert: "cert", KeyFile: "key"}
	cfg, err := s.mongoConfig("plain-password")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Address != s.Connection.MongoDB.Address || cfg.Port != s.Connection.MongoDB.Port || cfg.Username != s.Username || cfg.Password != "plain-password" || cfg.AuthDB != s.Connection.MongoDB.AuthDB || cfg.CA != s.CAFile || cfg.Cert != s.Cert || cfg.Key != s.KeyFile {
		t.Fatal("Mongo config fields not mapped")
	}
}

func TestMongoContextMethodsHonorCancellation(t *testing.T) {
	s := &CoreDataSource{Connection: mongoTestConnection("mongodb+srv://cluster.example.test/", 0, "")}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client, err := s.ConnectMongoContext(ctx)
	if client != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("ConnectMongoContext: %v", err)
	}
	client, err = s.ConnectMongoWithContext(ctx, "")
	if client != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("ConnectMongoWithContext: %v", err)
	}
	if _, err := s.MongoDatabasesContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("MongoDatabasesContext: %v", err)
	}
	if _, err := s.MongoCollectionsContext(ctx, "app"); !errors.Is(err, context.Canceled) {
		t.Fatalf("MongoCollectionsContext: %v", err)
	}
	if _, err := s.MongoCollectionSchemaContext(ctx, "app", []string{"users"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("MongoCollectionSchemaContext: %v", err)
	}
}

func TestMongoPasswordOnlyRejected(t *testing.T) {
	_, err := (&CoreDataSource{Connection: mongoTestConnection("localhost", 27017, "")}).ConnectMongoWith("SENTINEL-password")
	if err == nil || !strings.Contains(err.Error(), "username required") || strings.Contains(err.Error(), "SENTINEL-password") {
		t.Fatalf("error = %v", err)
	}
}

func TestMongoSampleFields(t *testing.T) {
	cur, err := mongo.NewCursorFromDocuments([]any{
		bson.M{"z": 1, "_id": 1}, bson.M{"a": 2, "z": 3},
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := mongoSampleFields(context.Background(), cur)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fields, []string{"_id", "a", "z"}) {
		t.Fatalf("fields = %v", fields)
	}
	if cur.ID() != 0 {
		t.Fatal("cursor was not closed")
	}
}

func TestMongoSampleFieldsCursorError(t *testing.T) {
	want := errors.New("cursor iteration failed")
	cur, err := mongo.NewCursorFromDocuments(nil, want, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mongoSampleFields(context.Background(), cur); !errors.Is(err, want) {
		t.Fatalf("error = %v", err)
	}
}

func TestMongoSampleFieldsCanceled(t *testing.T) {
	cur, err := mongo.NewCursorFromDocuments(nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := mongoSampleFields(ctx, cur); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
}

func TestMongoLegacyConnectionRefused(t *testing.T) {
	if _, err := (&CoreDataSource{IP: "localhost", Port: 27017}).mongoConfig(""); err == nil {
		t.Fatal("legacy Mongo configuration accepted")
	}
}

func TestMongoEncryptedPasswordFailureRefused(t *testing.T) {
	s := &CoreDataSource{Connection: mongoTestConnection("localhost", 27017, ""), Password: "invalid-encrypted-password"}
	if _, err := s.ConnectMongoContext(context.Background()); err == nil || !strings.Contains(err.Error(), "decryption failed") {
		t.Fatalf("expected decryption rejection: %v", err)
	}
}
