package datasource

import (
	"go.mongodb.org/mongo-driver/v2/bson"
	"testing"
)

func TestMongoQueryBudgetBeforeDispatch(t *testing.T) {
	find := boundedMongoQuery(bson.D{{Key: "find", Value: "c"}, {Key: "limit", Value: int64(999999)}, {Key: "batchSize", Value: int32(99999)}}, 100)
	if mongoField(find, "limit") != int64(100) || mongoField(find, "batchSize") != int64(100) || mongoField(find, "singleBatch") != true || mongoField(find, "maxTimeMS") != int64(60000) {
		t.Fatalf("find unbounded: %+v", find)
	}
	agg := boundedMongoQuery(bson.D{{Key: "aggregate", Value: "c"}, {Key: "pipeline", Value: bson.A{}}}, 100)
	p := mongoField(agg, "pipeline").(bson.A)
	if len(p) != 1 || p[0].(bson.D)[0].Value != int64(100) {
		t.Fatalf("aggregate unbounded: %+v", agg)
	}
	small := boundedMongoQuery(bson.D{{Key: "find", Value: "c"}, {Key: "limit", Value: int32(5)}, {Key: "maxTimeMS", Value: int64(20)}}, 100)
	if mongoField(small, "limit") != int64(5) || mongoField(small, "maxTimeMS") != int64(20) {
		t.Fatalf("smaller user limit lost: %+v", small)
	}
}
