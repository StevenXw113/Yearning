package datasource

import (
	"encoding/json"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestSQLMaskingCannotBeBypassedByResultAlias(t *testing.T) {

	runner := &MultiSQLRunner{SQL: "SELECT email AS id", InsulateWordList: wordMap(lowerList([]string{"email"}))}
	db := runTestDB(&runFixture{stage: "ok"})
	defer db.Close()
	result, err := runner.Run(db, "public", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 1 || result.Data[0]["id"] != "******" {
		t.Fatal("configured sensitive source returned plaintext under an alias")
	}
}

func TestMongoMaskingHidesRenamedNestedAndDynamicKeys(t *testing.T) {

	secret := "masking-canary@example.test"
	for _, row := range []bson.M{
		{"alias": secret},
		{"document": bson.M{"nested": []any{secret}}},
		{secret: "value"},
	} {
		raw := bson.M{"cursor": bson.M{"firstBatch": bson.A{row}}}
		result := mongoQueryResult(raw, 100, "email")
		encoded, err := json.Marshal(result)
		if err != nil || strings.Contains(string(encoded), secret) || len(result.Field) != 1 || result.Data[0]["result"] != "******" {
			t.Fatal("renamed, nested or dynamic-key MongoDB value bypassed masking")
		}
	}
	unmasked := mongoQueryResult(bson.M{"cursor": bson.M{"firstBatch": bson.A{bson.M{"id": int64(1)}}}}, 100, " , ")
	if len(unmasked.Data) != 1 || unmasked.Data[0]["id"] != int64(1) {
		t.Fatal("source without a masking policy changed behavior")
	}
}
