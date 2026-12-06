package model

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestOrderAuthorizationIsInternal(t *testing.T) {
	for _, key := range []string{"execution_authorization", "ExecutionAuthorization"} {
		var order CoreSqlOrder
		payload := []byte(`{"sql":"SELECT 1","` + key + `":{"approved_by":"client"}}`)
		if err := json.Unmarshal(payload, &order); err != nil {
			t.Fatal(err)
		}
		if order.SQL != "SELECT 1" || len(order.ExecutionAuthorization) != 0 {
			t.Fatalf("client populated internal authorization: %+v", order)
		}
	}

	authorization := JSON(`{"approved_by":"reviewer"}`)
	order := CoreSqlOrder{SQL: "SELECT 1", ExecutionAuthorization: authorization}
	encoded, err := json.Marshal(order)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, []byte("execution_authorization")) || bytes.Contains(encoded, []byte("reviewer")) {
		t.Fatal("response exposed internal authorization")
	}
	stored, err := order.ExecutionAuthorization.Value()
	if err != nil {
		t.Fatal(err)
	}
	var loaded JSON
	if err := loaded.Scan([]byte(stored.(string))); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(loaded, authorization) {
		t.Fatal("internal authorization did not survive database serialization")
	}
}
