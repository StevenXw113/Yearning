package mongodb_test

import (
	"context"
	"testing"

	"engine/internal/mongocheck"
	"engine/mongodb"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/drivertest"
)

func TestUpdateRecoveryPassesImmutableIDRule(t *testing.T) {
	opts := options.Client()
	opts.Deployment = drivertest.NewMockDeployment(
		bson.D{{Key: "ok", Value: 1}, {Key: "cursor", Value: bson.D{
			{Key: "id", Value: int64(0)}, {Key: "ns", Value: "db.users"},
			{Key: "firstBatch", Value: bson.A{bson.D{{Key: "_id", Value: int64(42)}, {Key: "value", Value: int64(10)}}}},
		}}},
		bson.D{{Key: "ok", Value: 1}, {Key: "n", Value: 1}, {Key: "nModified", Value: 1}},
	)
	client, err := mongo.Connect(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	command, err := mongodb.ParseCommand(`{"update":"users","updates":[{"q":{"_id":42},"u":{"$set":{"value":20}}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := mongodb.Execute(context.Background(), client, "db", command, 1)
	if err != nil || len(out.Rollback) != 1 {
		t.Fatalf("recovery candidates = %v, err=%v", out.Rollback, err)
	}
	_, findings, err := mongocheck.Check(out.Rollback[0], mongocheck.Config{ForbidImmutableID: true})
	if err != nil {
		t.Fatal(err)
	}
	if blocked := mongocheck.Blocked(findings); blocked != nil {
		t.Fatalf("recovery blocked by immutable ID protection: %+v", blocked)
	}
}
