package server

import (
	"context"
	"testing"

	"engine/api"
)

func TestQuerySplitAndInsulate(t *testing.T) {
	src := nativeTestSource(t, "mysql")
	rep, err := NewEngine().Query(context.Background(), &api.QueryRequest{Kind: "mysql",

		Sql:    "SELECT 1; SELECT 2",
		Source: src, Schema: "native_audit",
		InsulateWordList: "phone, email",
	})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !rep.Ok {
		t.Fatalf("ok=false: %s", rep.Error)
	}
	if len(rep.Records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(rep.Records))
	}
	for _, r := range rep.Records {
		if r.Error != "" {
			t.Fatalf("unexpected error: %s", r.Error)
		}
		if len(r.InsulateWordList) != 2 {
			t.Fatalf("expected 2 insulate words, got %v", r.InsulateWordList)
		}
	}
}

func TestQueryMissingSourceRejected(t *testing.T) {
	rep, _ := NewEngine().Query(context.Background(), &api.QueryRequest{Kind: "mysql",
		Sql: "SELECT * FORM t"})
	if !rep.Ok {
		// 整段语法失败，返回 Ok=false。
		return
	}
	// 若被拆出记录，则其中应有 error 标记。
	if len(rep.Records) == 0 {
		t.Fatalf("expected records or ok=false")
	}
	for _, r := range rep.Records {
		if r.Error != "" {
			return
		}
	}
	t.Fatalf("expected some syntax error signal, got %+v", rep.Records)
}

func TestQueryEmpty(t *testing.T) {
	rep, _ := NewEngine().Query(context.Background(), &api.QueryRequest{Kind: "mysql",
		Sql: ""})
	if rep.Ok {
		t.Fatalf("expected ok=false for empty")
	}
}
