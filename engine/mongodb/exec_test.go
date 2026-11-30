package mongodb

import (
	"bytes"
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/event"
	driver "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/drivertest"
)

// The mock deployment speaks the driver's wire protocol entirely in memory.
func execMock(t *testing.T, responses ...bson.D) (*driver.Client, *[]string) {
	t.Helper()
	sent := new([]string)
	opts := options.Client().SetRetryReads(false).SetRetryWrites(false).
		SetMonitor(&event.CommandMonitor{Started: func(_ context.Context, e *event.CommandStartedEvent) {
			*sent = append(*sent, e.CommandName)
		}})
	opts.Deployment = drivertest.NewMockDeployment(responses...)
	client, err := driver.Connect(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	return client, sent
}

func TestExecuteWriteFailuresPreserveCountWithoutRollback(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		count       int64
		ordered     bool
	}{
		{"ordered partial insert", `{"ok":1,"n":1,"writeErrors":[{"index":1,"code":11000,"errmsg":"duplicate key"}]}`, 1, true},
		{"unordered partial insert", `{"ok":1,"n":1,"writeErrors":[{"index":0,"code":11000,"errmsg":"duplicate key"}]}`, 1, false},
		{"write concern timeout", `{"ok":1,"n":2,"writeConcernError":{"code":64,"errmsg":"waiting for replication timed out"}}`, 2, true},
		{"nothing inserted", `{"ok":1,"n":0,"writeErrors":[{"index":0,"code":11000,"errmsg":"duplicate key"}]}`, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := execMock(t, cmd(tc.reply))
			command := cmd(`{"insert":"users","ordered":true,"documents":[{"_id":1},{"_id":2}]}`)
			command[1].Value = tc.ordered
			out, err := Execute(context.Background(), client, "db", command, 0)
			state := StatePartial
			if tc.name == "write concern timeout" {
				state = StateUncertain
			}
			if out.State != state || !out.AffectedKnown {
				t.Errorf("state=%s known=%v", out.State, out.AffectedKnown)
			}
			if err == nil {
				t.Errorf("write failure reported success: %+v", out)
			}
			if out.Affected != tc.count {
				t.Errorf("Affected = %d, want confirmed %d", out.Affected, tc.count)
			}
			if len(out.Rollback) != 0 {
				t.Errorf("failure must not undo unconfirmed inserts: %v", out.Rollback)
			}
		})
	}
}

func TestExecuteInsertBudgetsBeforeWrite(t *testing.T) {
	many := make(bson.A, 1001)
	for i := range many {
		many[i] = bson.D{{Key: "_id", Value: i}}
	}
	for _, tc := range []struct {
		name    string
		command bson.D
		max     int
	}{
		{"rule count", cmd(`{"insert":"users","documents":[{"_id":1},{"_id":2}]}`), 1},
		{"snapshot count", bson.D{{Key: "insert", Value: "users"}, {Key: "documents", Value: many}}, 0},
		{"snapshot bytes", bson.D{{Key: "insert", Value: "users"}, {Key: "documents", Value: bson.A{bson.D{{Key: "_id", Value: 1}, {Key: "payload", Value: strings.Repeat("x", 16<<20)}}}}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, sent := execMock(t, cmd(`{"ok":1,"n":2}`))
			out, err := Execute(context.Background(), client, "db", tc.command, tc.max)
			if err == nil {
				t.Errorf("over-budget insert accepted: %+v", out)
			}
			if len(*sent) != 0 {
				t.Errorf("over-budget insert sent commands: %v", *sent)
			}
			if out.State != StateNotExecuted || !out.AffectedKnown || out.Affected != 0 || len(out.Rollback) != 0 {
				t.Errorf("refusal outcome = %+v", out)
			}
		})
	}
}

func execCursor(docs ...bson.D) bson.D {
	batch := make(bson.A, len(docs))
	for i, d := range docs {
		batch[i] = d
	}
	return bson.D{{Key: "ok", Value: 1}, {Key: "cursor", Value: bson.D{
		{Key: "id", Value: int64(0)}, {Key: "ns", Value: "db.users"}, {Key: "firstBatch", Value: batch},
	}}}
}

func TestExecuteCaptureKeepsDistinctBSONIDs(t *testing.T) {
	client, _ := execMock(t, execCursor(cmd(`{"_id":1,"v":"a"}`), cmd(`{"_id":"1","v":"b"}`)), cmd(`{"ok":1,"n":2,"nModified":2}`))
	out, err := Execute(context.Background(), client, "db", cmd(`{"update":"users","updates":[{"q":{"v":{"$exists":true}},"u":{"$set":{"v":"c"}},"multi":true}]}`), 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Rollback) != 2 {
		t.Fatalf("rollback count = %d", len(out.Rollback))
	}
	for i, candidate := range out.Rollback {
		value, _ := lookup(cmd(candidate), "updates")
		updates, _ := toArray(value)
		if len(updates) != 1 {
			t.Fatalf("candidate must contain one update: %s", candidate)
		}
		update, _ := toDoc(updates[0])
		value, _ = lookup(update, "q")
		filter, _ := toDoc(value)
		id, _ := lookup(filter, "_id")
		if _, isString := id.(string); isString != (i == 1) {
			t.Errorf("BSON integer/string ID type lost: %s", candidate)
		}
	}
}

func TestExecuteRecoveryPreservesBSONTypes(t *testing.T) {
	decimal, err := bson.ParseDecimal128("12345.6700")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []struct {
		name  string
		value any
	}{
		{"int32 ID", int32(42)},
		{"small int64 ID", int64(42)},
		{"double ID", float64(42)},
		{"embedded ID", bson.D{{Key: "b", Value: int64(42)}, {Key: "a", Value: int32(1)}}},
	} {
		before := bson.D{
			{Key: "_id", Value: id.value},
			{Key: "v", Value: "before"},
			{Key: "int32", Value: int32(42)},
			{Key: "long", Value: int64(42)},
			{Key: "double", Value: float64(42)},
			{Key: "date", Value: bson.DateTime(1700000000123)},
			{Key: "beforeEpoch", Value: bson.DateTime(-1)},
			{Key: "decimal", Value: decimal},
			{Key: "binary", Value: bson.Binary{Subtype: 0x80, Data: []byte{0, 1, 254, 255}}},
			{Key: "objectID", Value: bson.ObjectID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}},
			{Key: "bool", Value: true},
			{Key: "null", Value: nil},
			{Key: "embedded", Value: bson.D{{Key: "b", Value: int64(42)}, {Key: "a", Value: int32(1)}}},
			{Key: "array", Value: bson.A{int32(42), int64(42), float64(42), bson.DateTime(1700000000123), decimal}},
		}
		encoded, err := bson.Marshal(before)
		if err != nil {
			t.Fatal(err)
		}
		want := bson.Raw(encoded)
		for _, tc := range []struct {
			name         string
			command      bson.D
			responses    []bson.D
			idPath       []string
			documentPath []string
		}{
			{
				name:         "update",
				command:      cmd(`{"update":"users","updates":[{"q":{"v":"before"},"u":{"$set":{"v":"after"}}}]}`),
				responses:    []bson.D{execCursor(before), cmd(`{"ok":1,"n":1,"nModified":1}`)},
				idPath:       []string{"updates", "0", "q", "_id"},
				documentPath: []string{"updates", "0", "u"},
			},
			{
				name:         "delete",
				command:      cmd(`{"delete":"users","deletes":[{"q":{"v":"before"},"limit":1}]}`),
				responses:    []bson.D{execCursor(before), cmd(`{"ok":1,"n":1}`)},
				documentPath: []string{"documents", "0"},
			},
			{
				name:      "insert",
				command:   bson.D{{Key: "insert", Value: "users"}, {Key: "documents", Value: bson.A{before}}},
				responses: []bson.D{cmd(`{"ok":1,"n":1}`)},
				idPath:    []string{"deletes", "0", "q", "_id", "$in", "0"},
			},
		} {
			t.Run(id.name+"/"+tc.name, func(t *testing.T) {
				client, _ := execMock(t, tc.responses...)
				out, err := Execute(context.Background(), client, "db", tc.command, 1)
				if err != nil || out.State != StateSucceeded || len(out.Rollback) != 1 {
					t.Fatalf("recovery outcome = %+v, err=%v", out, err)
				}
				recovery, err := ParseCommand(out.Rollback[0])
				if err != nil {
					t.Fatalf("parse recovery candidate: %v", err)
				}
				if err := checkExecution(recovery); err != nil {
					t.Fatalf("invalid recovery candidate: %v", err)
				}
				encoded, err := bson.Marshal(recovery)
				if err != nil {
					t.Fatal(err)
				}
				raw := bson.Raw(encoded)
				if tc.idPath != nil {
					gotID, wantID := raw.Lookup(tc.idPath...), want.Lookup("_id")
					if !gotID.Equal(wantID) {
						t.Errorf("recovery filter _id = %v (%s), want %v (%s)", gotID, gotID.Type, wantID, wantID.Type)
					}
				}
				if tc.documentPath != nil {
					restored := raw.Lookup(tc.documentPath...).Document()
					// Compare fields individually because snapshot maps may reorder top-level keys.
					for _, field := range before {
						if tc.name == "update" && field.Key == "_id" {
							if _, err := restored.LookupErr("_id"); err == nil {
								t.Error("update recovery must preserve _id through the selector")
							}
							continue
						}
						gotValue, wantValue := restored.Lookup(field.Key), want.Lookup(field.Key)
						if !gotValue.Equal(wantValue) {
							t.Errorf("restored field %q = %v (%s), want %v (%s)", field.Key, gotValue, gotValue.Type, wantValue, wantValue.Type)
						}
					}
				}
			})
		}
	}
}

func TestExecuteRefusesAmbiguousSingleWrites(t *testing.T) {
	for _, command := range []string{
		`{"update":"users","updates":[{"q":{"v":1},"u":{"$set":{"v":2}}}]}`,
		`{"update":"users","updates":[{"q":{"v":1},"u":{"$set":{"v":2}},"multi":false}]}`,
		`{"delete":"users","deletes":[{"q":{"v":1},"limit":1}]}`,
	} {
		t.Run(command, func(t *testing.T) {
			client, sent := execMock(t, execCursor(cmd(`{"_id":1,"v":1}`), cmd(`{"_id":2,"v":1}`)), cmd(`{"ok":1,"n":1}`))
			out, err := Execute(context.Background(), client, "db", cmd(command), 0)
			if err == nil || out.State != StateNotExecuted || len(out.Rollback) != 0 {
				t.Errorf("ambiguous single write accepted: state=%s err=%v", out.State, err)
			}
			for _, name := range *sent {
				if name != "find" {
					t.Errorf("unexpected write %s", name)
				}
			}
		})
	}
}

func TestExecuteSnapshotBudgetsBeforeWrite(t *testing.T) {
	many := make([]bson.D, 1001)
	for i := range many {
		many[i] = bson.D{{Key: "_id", Value: i}}
	}
	large := strings.Repeat("x", 9<<20)
	for _, tc := range []struct {
		name string
		docs []bson.D
		max  int
	}{
		{"rule count", many[:2], 1},
		{"snapshot count", many, 0},
		{"snapshot bytes", []bson.D{{{Key: "_id", Value: 1}, {Key: "v", Value: large}}, {{Key: "_id", Value: 2}, {Key: "v", Value: large}}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, sent := execMock(t, execCursor(tc.docs...), cmd(`{"ok":1,"n":2}`))
			out, err := Execute(context.Background(), client, "db", cmd(`{"delete":"users","deletes":[{"q":{"v":1},"limit":0}]}`), tc.max)
			if err == nil || out.State != StateNotExecuted || len(out.Rollback) != 0 {
				t.Errorf("over-budget snapshot accepted: state=%s err=%v", out.State, err)
			}
			for _, name := range *sent {
				if name != "find" {
					t.Errorf("unexpected write %s", name)
				}
			}
		})
	}
}

func TestExecuteRejectsUnsupportedFormsBeforeCommands(t *testing.T) {
	for _, command := range []string{
		`{"update":"users","updates":[{"q":{"_id":1},"u":{"$set":{"v":1}},"upsert":true}]}`,
		`{"update":"users","updates":[{"q":{"_id":1},"u":{"$set":{"v":1}}},{"q":{"_id":2},"u":{"$set":{"v":2}}}]}`,
		`{"delete":"users","deletes":[{"q":{"_id":1},"limit":0},{"q":{"_id":2},"limit":0}]}`,
		`{"delete":"users","deletes":[{"q":{"_id":1},"limit":2}]}`,
		`{"update":"users","updates":[{"q":{"_id":1},"u":{"$set":{"v":1}},"multi":"false"}]}`,
		`{"update":"users","updates":[{"q":{"v":"A"},"u":{"$set":{"v":1}},"collation":{"locale":"en","strength":2}}]}`,
		`{"update":"users","updates":[{"q":{"_id":1},"u":{"$set":{"v":1}},"sort":{"v":1}}]}`,
		`{"update":"users","let":{"value":1},"updates":[{"q":{"$expr":{"$eq":["$v","$$value"]}},"u":{"$set":{"v":1}}}]}`,
		`{"findAndModify":"users","query":{"_id":1},"update":{"$set":{"v":1}}}`,
		`{"insert":"users","documents":[{"_id":1}],"writeConcern":{"w":0}}`,
		`{"insert":"users","documents":[{"_id":1}],"documents":[{"_id":2}]}`,
	} {
		t.Run(command, func(t *testing.T) {
			client, sent := execMock(t, execCursor(cmd(`{"_id":1}`)), cmd(`{"ok":1,"n":1}`))
			out, err := Execute(context.Background(), client, "db", cmd(command), 0)
			if err == nil || out.State != StateNotExecuted || len(out.Rollback) != 0 {
				t.Errorf("unsupported form accepted: state=%s err=%v", out.State, err)
			}
			if len(*sent) != 0 {
				t.Errorf("unsupported form sent commands: %v", *sent)
			}
		})
	}
}

func TestExecuteIncompleteRepliesNeverOfferFullRollback(t *testing.T) {
	for _, tc := range []struct {
		name, command, reply string
		pre                  []bson.D
		known                bool
		count                int64
	}{
		{"short insert", `{"insert":"users","documents":[{"_id":1},{"_id":2}]}`, `{"ok":1,"n":1}`, nil, true, 1},
		{"missing insert count", `{"insert":"users","documents":[{"_id":1}]}`, `{"ok":1}`, nil, false, 0},
		{"fractional count", `{"insert":"users","documents":[{"_id":1}]}`, `{"ok":1,"n":1.5}`, nil, false, 0},
		{"short delete", `{"delete":"users","deletes":[{"q":{"v":1},"limit":0}]}`, `{"ok":1,"n":1}`, []bson.D{cmd(`{"_id":1,"v":1}`), cmd(`{"_id":2,"v":1}`)}, true, 1},
		{"more updates than captured", `{"update":"users","updates":[{"q":{"v":1},"u":{"$set":{"v":2}},"multi":true}]}`, `{"ok":1,"n":2}`, []bson.D{cmd(`{"_id":1,"v":1}`)}, true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			responses := []bson.D{cmd(tc.reply)}
			if tc.pre != nil {
				responses = append([]bson.D{execCursor(tc.pre...)}, responses...)
			}
			client, _ := execMock(t, responses...)
			out, err := Execute(context.Background(), client, "db", cmd(tc.command), 0)
			if err == nil || out.State != StateUncertain || out.AffectedKnown != tc.known || out.Affected != tc.count || len(out.Rollback) != 0 {
				t.Errorf("incomplete outcome: state=%s known=%v affected=%d rollback=%d err=%v", out.State, out.AffectedKnown, out.Affected, len(out.Rollback), err)
			}
		})
	}
}

func TestExecuteGeneratedIDsNeverOfferPartialRollback(t *testing.T) {
	for _, command := range []string{
		`{"insert":"users","documents":[{"v":1}]}`,
		`{"insert":"users","documents":[{"_id":1},{"v":2}]}`,
		`{"insert":"users","documents":[{"_ID":1}]}`,
	} {
		t.Run(command, func(t *testing.T) {
			count := int32(1)
			if strings.Contains(command, `"v":2`) {
				count = 2
			}
			client, _ := execMock(t, bson.D{{Key: "ok", Value: 1}, {Key: "n", Value: count}})
			out, err := Execute(context.Background(), client, "db", cmd(command), 0)
			if err != nil || out.State != StateSucceeded || !out.AffectedKnown || out.Affected != int64(count) || len(out.Rollback) != 0 || out.Warning == "" {
				t.Errorf("generated ID outcome: state=%s known=%v rollback=%v warning=%q err=%v", out.State, out.AffectedKnown, out.Rollback, out.Warning, err)
			}
			if got := insertRollback("users", cmd(command)); len(got) != 0 {
				t.Errorf("generated ID helper offered partial rollback: %v", got)
			}
		})
	}
}

func TestExecuteUncertainTransportNeverOffersRollback(t *testing.T) {
	client, _ := execMock(t) // no response simulates a failure after the mock accepted the write
	out, err := Execute(context.Background(), client, "db", cmd(`{"insert":"users","documents":[{"_id":1}]}`), 0)
	if err == nil || out.State != StateUncertain || out.AffectedKnown || out.Affected != 0 || len(out.Rollback) != 0 || out.Warning == "" {
		t.Errorf("transport outcome = %+v, err=%v", out, err)
	}
}

func TestExecuteZeroAffectedDoesNotRestoreSnapshots(t *testing.T) {
	client, _ := execMock(t, execCursor(cmd(`{"_id":1,"v":1}`)), cmd(`{"ok":1,"n":0}`))
	out, err := Execute(context.Background(), client, "db", cmd(`{"delete":"users","deletes":[{"q":{"v":1},"limit":0}]}`), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Rollback) != 0 || out.Affected != 0 || !out.AffectedKnown {
		t.Errorf("zero writes offered rollback: %+v", out)
	}
}

func TestExecuteUpdateCompensationNeverUpserts(t *testing.T) {
	client, _ := execMock(t, execCursor(cmd(`{"_id":1,"v":1}`)), cmd(`{"ok":1,"n":1,"nModified":1}`))
	out, err := Execute(context.Background(), client, "db", cmd(`{"update":"users","updates":[{"q":{"_id":1},"u":{"$set":{"v":2}}}]}`), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Rollback) != 1 {
		t.Fatalf("rollback count = %d", len(out.Rollback))
	}
	rollback := cmd(out.Rollback[0])
	value, _ := lookup(rollback, "updates")
	updates, _ := toArray(value)
	for _, value := range updates {
		update, _ := toDoc(value)
		if upsert, ok := lookup(update, "upsert"); ok && upsert != false {
			t.Errorf("rollback must not recreate a missing target: %s", out.Rollback[0])
		}
	}
}

func TestExecuteUnexpectedUpsertReplyCannotRestoreOldData(t *testing.T) {
	client, _ := execMock(t, execCursor(cmd(`{"_id":1,"v":1}`)), cmd(`{"ok":1,"n":1,"upserted":[{"index":0,"_id":2}]}`))
	out, err := Execute(context.Background(), client, "db", cmd(`{"update":"users","updates":[{"q":{"_id":1},"u":{"$set":{"v":2}}}]}`), 0)
	if err == nil || out.State != StateUncertain || out.Affected != 1 || !out.AffectedKnown || len(out.Rollback) != 0 {
		t.Errorf("unexpected upsert result: %+v err=%v", out, err)
	}
}

func TestAffectedCountRejectsInvalidNumbers(t *testing.T) {
	for _, value := range []interface{}{float64(1.5), float64(1 << 63), math.NaN(), math.Inf(1), int32(-1), bson.D{{Key: "inserted", Value: int64(math.MaxInt64)}, {Key: "updated", Value: int32(1)}}, bson.D{{Key: "inserted", Value: "1"}}} {
		if n, known := affectedCount("insert", bson.M{"n": value}); known || n != 0 {
			t.Errorf("invalid count %v became %d known=%v", value, n, known)
		}
	}
	if n, known := affectedCount("findandmodify", bson.M{"value": nil}); !known || n != 0 {
		t.Errorf("null findAndModify value = %d known=%v", n, known)
	}
}

func TestExecuteSnapshotPreservesEmbeddedIDOrder(t *testing.T) {
	first := cmd(`{"_id":{"a":1,"b":2},"v":1}`)
	second := cmd(`{"_id":{"b":2,"a":1},"v":1}`)
	client, _ := execMock(t, execCursor(first, second), cmd(`{"ok":1,"n":2}`))
	out, err := Execute(context.Background(), client, "db", cmd(`{"delete":"users","deletes":[{"q":{"v":1},"limit":0}]}`), 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Rollback) != 1 {
		t.Fatalf("rollback count = %d", len(out.Rollback))
	}
	rollback := cmd(out.Rollback[0])
	value, _ := lookup(rollback, "documents")
	docs, _ := toArray(value)
	if len(docs) != 2 {
		t.Fatalf("embedded IDs merged: %s", out.Rollback[0])
	}
	for i, want := range []bson.D{first, second} {
		document, _ := toDoc(docs[i])
		gotID, _ := lookup(document, "_id")
		wantID, _ := lookup(want, "_id")
		gotRaw, _ := bson.Marshal(gotID)
		wantRaw, _ := bson.Marshal(wantID)
		if !bytes.Equal(gotRaw, wantRaw) {
			t.Errorf("embedded ID order changed: got %v want %v", gotID, wantID)
		}
	}
}

func TestExecuteConfirmedSuccess(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		pre           []bson.D
		count         int64
	}{
		{"explicit insert", `{"insert":"users","documents":[{"_id":1},{"_id":2}]}`, nil, 2},
		{"single update", `{"update":"users","updates":[{"q":{"_id":1},"u":{"$set":{"v":2}}}]}`, []bson.D{cmd(`{"_id":1,"v":1}`)}, 1},
		{"multi update", `{"update":"users","updates":[{"q":{"v":1},"u":{"$set":{"v":2}},"multi":true}]}`, []bson.D{cmd(`{"_id":1,"v":1}`), cmd(`{"_id":2,"v":1}`)}, 2},
		{"single delete", `{"delete":"users","deletes":[{"q":{"_id":1},"limit":1}]}`, []bson.D{cmd(`{"_id":1}`)}, 1},
		{"multi delete", `{"delete":"users","deletes":[{"q":{"v":1},"limit":0}]}`, []bson.D{cmd(`{"_id":1,"v":1}`), cmd(`{"_id":2,"v":1}`)}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			responses := []bson.D{}
			if tc.pre != nil {
				responses = append(responses, execCursor(tc.pre...))
			}
			reply := bson.D{{Key: "ok", Value: 1}, {Key: "n", Value: tc.count}}
			candidates := 1
			if CommandName(cmd(tc.command)) == "update" {
				reply = append(reply, bson.E{Key: "nModified", Value: tc.count})
				candidates = len(tc.pre)
			}
			responses = append(responses, reply)
			client, _ := execMock(t, responses...)
			out, err := Execute(context.Background(), client, "db", cmd(tc.command), int(tc.count))
			if err != nil {
				t.Fatal(err)
			}
			if out.State != StateSucceeded || !out.AffectedKnown || out.Affected != tc.count || len(out.Rollback) != candidates || out.Warning != "" {
				t.Errorf("success outcome = %+v", out)
			}
			for _, candidate := range out.Rollback {
				if err := checkExecution(cmd(candidate)); err != nil {
					t.Errorf("invalid recovery candidate: %v", err)
				}
			}
		})
	}
}

func TestExecuteCapturedWriteFailuresCannotRestoreUnchangedDocuments(t *testing.T) {
	for _, command := range []string{
		`{"update":"users","updates":[{"q":{"v":1},"u":{"$set":{"v":2}},"multi":true}]}`,
		`{"delete":"users","deletes":[{"q":{"v":1},"limit":0}]}`,
	} {
		for _, tc := range []struct {
			reply string
			state ExecutionState
		}{
			{`{"ok":1,"n":1,"writeErrors":[{"index":0,"code":121,"errmsg":"validation failed after partial write"}]}`, StatePartial},
			{`{"ok":1,"n":1,"writeConcernError":{"code":64,"errmsg":"timeout"}}`, StateUncertain},
		} {
			t.Run(command+tc.reply, func(t *testing.T) {
				client, _ := execMock(t, execCursor(cmd(`{"_id":1,"v":1}`), cmd(`{"_id":2,"v":1}`)), cmd(tc.reply))
				out, err := Execute(context.Background(), client, "db", cmd(command), 2)
				if err == nil || out.State != tc.state || out.Affected != 1 || !out.AffectedKnown || len(out.Rollback) != 0 || out.Warning == "" {
					t.Errorf("partial write outcome = %+v err=%v", out, err)
				}
				var serverError driver.WriteException
				if !errors.As(err, &serverError) {
					t.Errorf("driver write error lost: %T %v", err, err)
				}
			})
		}
	}
}

func TestExecuteCaptureCursorFailureDoesNotWrite(t *testing.T) {
	first := execCursor(cmd(`{"_id":1,"v":1}`))
	cursor, _ := toDoc(first[1].Value)
	cursor[0].Value = int64(99)
	first[1].Value = cursor
	client, sent := execMock(t, first, cmd(`{"ok":0,"code":43,"errmsg":"cursor disappeared"}`), cmd(`{"ok":1,"cursorsKilled":[99]}`))
	out, err := Execute(context.Background(), client, "db", cmd(`{"delete":"users","deletes":[{"q":{"v":1},"limit":0}]}`), 0)
	if err == nil || out.State != StateNotExecuted || !out.AffectedKnown || out.Affected != 0 || len(out.Rollback) != 0 {
		t.Errorf("cursor failure outcome = %+v err=%v", out, err)
	}
	for _, name := range *sent {
		if name == "delete" {
			t.Error("write sent after incomplete snapshot")
		}
	}
}

func TestInsertBudgetExactByteBoundary(t *testing.T) {
	empty := bson.D{{Key: "_id", Value: 1}, {Key: "v", Value: ""}}
	encoded, err := bson.Marshal(empty)
	if err != nil {
		t.Fatal(err)
	}
	empty[1].Value = strings.Repeat("x", MaxSnapshotBytes-len(encoded))
	command := bson.D{{Key: "insert", Value: "users"}, {Key: "documents", Value: bson.A{empty}}}
	if err := checkInsertBudget(command, 1); err != nil {
		t.Fatalf("exact budget must be accepted: %v", err)
	}
	command[1].Value = bson.A{empty, bson.D{{Key: "_id", Value: 2}}}
	if err := checkInsertBudget(command, 2); err == nil {
		t.Error("aggregate BSON budget exceeded by second document")
	}
}

func TestExecuteDropIndexesIncompleteSnapshotDoesNotWrite(t *testing.T) {
	first := execCursor(cmd(`{"name":"v_1","key":{"v":1}}`))
	cursor, _ := toDoc(first[1].Value)
	cursor[0].Value = int64(99)
	first[1].Value = cursor
	client, sent := execMock(t, first, cmd(`{"ok":0,"code":43,"errmsg":"cursor disappeared"}`), cmd(`{"ok":1}`))
	out, err := Execute(context.Background(), client, "db", cmd(`{"dropIndexes":"users","index":"v_1"}`), 0)
	if err == nil || out.State != StateNotExecuted || out.Affected != 0 || len(out.Rollback) != 0 {
		t.Errorf("incomplete index snapshot outcome = %+v err=%v", out, err)
	}
	for _, name := range *sent {
		if name == "dropIndexes" {
			t.Error("index write sent after incomplete snapshot")
		}
	}
}

func TestExecuteUpdateNoChangesDoesNotOfferRollback(t *testing.T) {
	client, _ := execMock(t, execCursor(cmd(`{"_id":1,"v":1}`)), cmd(`{"ok":1,"n":1,"nModified":0}`))
	out, err := Execute(context.Background(), client, "db", cmd(`{"update":"users","updates":[{"q":{"_id":1},"u":{"$set":{"v":1}}}]}`), 1)
	if err != nil || out.State != StateSucceeded || out.Affected != 1 || !out.AffectedKnown || len(out.Rollback) != 0 {
		t.Errorf("unmodified outcome = %+v err=%v", out, err)
	}
}

func TestExecuteIndexChangesDoNotOfferUnprovenCompensation(t *testing.T) {
	for _, tc := range []struct {
		command   string
		responses []bson.D
	}{
		{`{"createIndexes":"users","indexes":[{"name":"v_1","key":{"v":1}}]}`, []bson.D{cmd(`{"ok":1,"numIndexesBefore":2,"numIndexesAfter":2}`)}},
		{`{"createIndexes":"users","indexes":[{"name":"v_1","key":{"v":1}}]}`, []bson.D{cmd(`{"ok":1,"numIndexesBefore":1,"numIndexesAfter":2}`)}},
		{`{"dropIndexes":"users","index":"v_1"}`, []bson.D{execCursor(cmd(`{"name":"v_1","key":{"v":1}}`)), cmd(`{"ok":1}`)}},
	} {
		t.Run(tc.command+mustJSON(tc.responses[len(tc.responses)-1]), func(t *testing.T) {
			client, _ := execMock(t, tc.responses...)
			out, err := Execute(context.Background(), client, "db", cmd(tc.command), 0)
			if err != nil || out.State != StateSucceeded || len(out.Rollback) != 0 || out.Warning == "" {
				t.Fatalf("unproven index compensation: %+v err=%v", out, err)
			}
		})
	}
}

func TestExecuteUpdateRequiresModificationAcknowledgement(t *testing.T) {
	for _, reply := range []string{`{"ok":1,"n":1}`, `{"ok":1,"n":0}`, `{"ok":1,"n":1,"nModified":null}`, `{"ok":1,"n":1,"nModified":-1}`, `{"ok":1,"n":1,"nModified":2}`} {
		t.Run(reply, func(t *testing.T) {
			client, _ := execMock(t, execCursor(cmd(`{"_id":1,"v":1}`)), cmd(reply))
			out, err := Execute(context.Background(), client, "db", cmd(`{"update":"users","updates":[{"q":{"_id":1},"u":{"$set":{"v":2}}}]}`), 1)
			if err == nil || out.State != StateUncertain || !out.AffectedKnown || len(out.Rollback) != 0 || out.Warning == "" {
				t.Fatalf("incomplete update acknowledgement: %+v err=%v", out, err)
			}
		})
	}
}

func TestExecuteDuplicateSnapshotIDsRejectBeforeWriteAndCountBudgets(t *testing.T) {
	large := strings.Repeat("x", 9<<20)
	for _, command := range []string{
		`{"update":"users","updates":[{"q":{"v":{"$exists":true}},"u":{"$set":{"v":2}},"multi":true}]}`,
		`{"delete":"users","deletes":[{"q":{"v":{"$exists":true}},"limit":0}]}`,
	} {
		for _, tc := range []struct {
			name    string
			docs    []bson.D
			max     int
			message string
		}{
			{"ambiguous ID", []bson.D{cmd(`{"_id":1,"v":1}`), cmd(`{"_id":1,"v":2}`)}, 2, "duplicate _id"},
			{"count includes duplicate", []bson.D{cmd(`{"_id":1,"v":1}`), cmd(`{"_id":1,"v":2}`)}, 1, "document limit"},
			{"bytes include duplicate", []bson.D{{{Key: "_id", Value: 1}, {Key: "v", Value: large}}, {{Key: "_id", Value: 1}, {Key: "v", Value: large}}}, 2, "byte limit"},
		} {
			t.Run(command+tc.name, func(t *testing.T) {
				client, sent := execMock(t, execCursor(tc.docs...), cmd(`{"ok":1,"n":1,"nModified":1}`))
				out, err := Execute(context.Background(), client, "db", cmd(command), tc.max)
				if err == nil || !strings.Contains(err.Error(), tc.message) || out.State != StateNotExecuted || !out.AffectedKnown || out.Affected != 0 || len(out.Rollback) != 0 {
					t.Fatalf("duplicate snapshot: state=%s affected=%d known=%t candidates=%d err=%v", out.State, out.Affected, out.AffectedKnown, len(out.Rollback), err)
				}
				for _, name := range *sent {
					if name != "find" {
						t.Errorf("sent command after unsafe snapshot: %s", name)
					}
				}
			})
		}
	}
}

func TestExecuteUpdateCompensationUsesIndividuallyAcceptedCommands(t *testing.T) {
	before := []bson.D{cmd(`{"_id":1,"v":1}`), cmd(`{"_id":2,"v":1}`)}
	client, _ := execMock(t, execCursor(before...), cmd(`{"ok":1,"n":2,"nModified":2}`))
	out, err := Execute(context.Background(), client, "db", cmd(`{"update":"users","updates":[{"q":{"v":1},"u":{"$set":{"v":2}},"multi":true}]}`), 2)
	if err != nil || len(out.Rollback) != 2 {
		t.Fatalf("multi update compensation: %+v err=%v", out, err)
	}
	// Exercise each manual-review candidate through the same execution entrypoint.
	for i, candidate := range out.Rollback {
		client, _ := execMock(t, execCursor(before[i]), cmd(`{"ok":1,"n":1,"nModified":1}`))
		restored, err := Execute(context.Background(), client, "db", cmd(candidate), 1)
		if err != nil || restored.State != StateSucceeded {
			t.Fatalf("candidate rejected by execution: %s: %+v err=%v", candidate, restored, err)
		}
	}
}

func TestExecuteUnstableFiltersRejectBeforeCommands(t *testing.T) {
	for _, filter := range []string{
		`{"$sampleRate":0.5}`, `{"$and":[{"v":1},{"$sampleRate":0.5}]}`,
		`{"$where":"return Math.random() > 0.5"}`,
		`{"$expr":{"$gt":[{"$rand":{}},0.5]}}`,
		`{"$expr":{"$lt":["$ts","$$NOW"]}}`,
		`{"$expr":{"$eq":["$ts","$$CLUSTER_TIME"]}}`,
		`{"$expr":{"$let":{"vars":{"clock":"$$NOW"},"in":{"$lt":["$ts","$$clock"]}}}}`,
	} {
		for _, command := range []string{
			`{"update":"users","updates":[{"q":` + filter + `,"u":{"$set":{"v":2}},"multi":true}]}`,
			`{"delete":"users","deletes":[{"q":` + filter + `,"limit":0}]}`,
		} {
			t.Run(command, func(t *testing.T) {
				client, sent := execMock(t, execCursor(cmd(`{"_id":1,"v":1}`)), cmd(`{"ok":1,"n":1,"nModified":1}`))
				out, err := Execute(context.Background(), client, "db", cmd(command), 1)
				if err == nil || out.State != StateNotExecuted || len(out.Rollback) != 0 || len(*sent) != 0 {
					t.Fatalf("unstable selection executed: %+v err=%v commands=%v", out, err, *sent)
				}
			})
		}
	}
}

func TestExecuteStableFilterLiteralsRemainAccepted(t *testing.T) {
	for _, filter := range []string{
		`{"v":"$$NOW"}`,
		`{"$expr":{"$eq":["$v",{"$literal":"$$NOW"}]}}`,
		`{"$expr":{"$eq":["$v",{"$const":{"$rand":{}}}]}}`,
		`{"$expr":{"$eq":["$v",1]}}`,
	} {
		client, _ := execMock(t, execCursor(cmd(`{"_id":1,"v":1}`)), cmd(`{"ok":1,"n":1}`))
		out, err := Execute(context.Background(), client, "db", cmd(`{"delete":"users","deletes":[{"q":`+filter+`,"limit":0}]}`), 1)
		if err != nil || out.State != StateSucceeded {
			t.Errorf("stable filter %s refused: %+v err=%v", filter, out, err)
		}
	}
}
