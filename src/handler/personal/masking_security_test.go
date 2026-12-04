package personal

import (
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"encoding/json"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestSQLMaskingCannotBeBypassedByResultAlias(t *testing.T) {
	i18n.MakeBuild(i18n.CN)
	runner := &MultiSQLRunner{SQL: "SELECT email AS id", InsulateWordList: factory.MapOn(lowerList([]string{"email"}))}
	db := runTestDB(&runFixture{stage: "ok"})
	defer db.Close()
	result, err := runner.Run(db, "public", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 1 || result.Data[0]["id"] != i18n.DefaultLang.Load(i18n.INFO_SENSITIVE_FIELD) {
		t.Fatal("configured sensitive source returned plaintext under an alias")
	}
}

func TestMongoMaskingHidesRenamedNestedAndDynamicKeys(t *testing.T) {
	i18n.MakeBuild(i18n.CN)
	secret := "masking-canary@example.test"
	for _, row := range []bson.M{
		{"alias": secret},
		{"document": bson.M{"nested": []any{secret}}},
		{secret: "value"},
	} {
		raw := bson.M{"cursor": bson.M{"firstBatch": bson.A{row}}}
		result := mongoQueryResult(raw, 100, "email")
		encoded, err := json.Marshal(result)
		if err != nil || strings.Contains(string(encoded), secret) || len(result.Field) != 1 || result.Data[0]["result"] != i18n.DefaultLang.Load(i18n.INFO_SENSITIVE_FIELD) {
			t.Fatal("renamed, nested or dynamic-key MongoDB value bypassed masking")
		}
	}
	unmasked := mongoQueryResult(bson.M{"cursor": bson.M{"firstBatch": bson.A{bson.M{"id": int64(1)}}}}, 100, " , ")
	if len(unmasked.Data) != 1 || unmasked.Data[0]["id"] != int64(1) {
		t.Fatal("source without a masking policy changed behavior")
	}
}
