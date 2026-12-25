package dbengine

import (
	"testing"

	"Yearning-go/src/model"
)

func TestAutoTaskType(t *testing.T) {
	for _, tc := range []struct {
		db   int
		sql  string
		want int // -1 means manual review
	}{
		{0, "/* UPDATE */ insert into `app`.`events`(v) values (';DELETE'); INSERT INTO events(v) VALUES ('other')", 0},
		{0, "UPDATE events SET v=';INSERT' WHERE id=1; UPDATE app.events SET v='2' WHERE id=2;", 1},
		{0, "DELETE FROM events WHERE id=1", 2},
		{0, "DELETE FROM events WHERE id=1; INSERT INTO events(id) VALUES(1)", -1},
		{0, "DELETE FROM events WHERE id=1; DELETE FROM other WHERE id=2", -1},
		{0, "UPDATE other.events SET v=0 WHERE id=3", -1},
		{0, "UPDATE events e JOIN other b ON e.id=b.id SET b.v=1", -1},
		{0, "INSERT INTO events(id) VALUES (1) ON DUPLICATE KEY UPDATE id=2", taskUpsert},
		{0, "REPLACE INTO events(id) VALUES (1)", taskReplace},
		{0, "UPDATE", -1}, {0, "DROP TABLE events", -1}, {0, "", -1},
		{1, `UPDATE "app".events SET v=$$; DELETE$$ WHERE id=1`, 1},
		{1, `DELETE FROM "app"."events" WHERE id=1`, 2},
		{1, `INSERT INTO events(id) VALUES (1)`, 0},
		{1, `WITH gone AS (DELETE FROM events RETURNING id) INSERT INTO events SELECT id FROM gone`, -1},
		{1, `INSERT INTO events(id) VALUES(1) ON CONFLICT(id) DO UPDATE SET v=2`, taskUpsert},
		{1, "UPDATE wrong.events SET v=0 WHERE id=3", -1},
		{2, `{"insert":"events","documents":[{"id":1}]}`, 0},
		{2, `{"insert":"other","documents":[{"id":1}]}`, -1},
		{2, `{"delete":"events","deletes":[{"q":{"id":1},"limit":1}]}`, 2},
		{2, `{"update":"events","updates":[{"q":{"id":1},"u":{"$set":{"v":2}}}]}`, 1},
		{2, `{"update":"events","updates":[{"q":{"id":1},"u":{"$set":{"v":2}},"upsert":true}]}`, -1},
		{0, "INSERT INTO events(id) SELECT id FROM staging", taskInsertSelect},
		{0, "INSERT IGNORE INTO events(id) VALUES(1)", taskInsertIgnore},
		{0, "INSERT INTO events(id) VALUES(1); INSERT INTO events(id) SELECT id FROM staging", -1},
		{0, "INSERT INTO events(id) SELECT id FROM staging ON DUPLICATE KEY UPDATE id=2", -1},
		{1, "INSERT INTO events(id) SELECT id FROM staging", taskInsertSelect},
		{1, "INSERT INTO events(id) VALUES(1) ON CONFLICT DO NOTHING", taskConflictNothing},
		{1, "MERGE INTO app.events e USING staging s ON e.id=s.id WHEN MATCHED THEN UPDATE SET v=s.v", taskMerge},
		{3, "SET events data", taskSet}, {3, "HSET events k value", taskHSet}, {3, "EXPIRE events 60", taskExpire}, {3, "DEL events", taskDel}, {3, "DEL events other", -1},
		{4, "INSERT INTO events(id) VALUES (1)", -1},
	} {
		order := &model.CoreSqlOrder{Type: 1, DataBase: "app", Table: "events", SQL: tc.sql}
		order.ChangeOperation = "DELETE"
		got, ok := AutoTaskType(&model.CoreDataSource{DBType: tc.db}, order)
		if ok {
			op, exists := TaskOperationByID(got)
			if !exists || !op.Supports(tc.db) {
				t.Errorf("operation %d is not offered for engine %d", got, tc.db)
			}
		}
		if ok != (tc.want >= 0) || ok && got != tc.want {
			t.Errorf("db=%d, SQL=%q: got (%d,%v), want %d", tc.db, tc.sql, got, ok, tc.want)
		}
	}
}

func TestAutoTaskCatalog(t *testing.T) {
	seen := map[int]bool{}
	for _, op := range TaskOperations() {
		if seen[op.Value] || op.Label == "" || len(op.Engines) == 0 || op.Supports(model.DBTypeHBase) || op.Supports(model.DBTypeDoris) {
			t.Fatalf("invalid operation: %+v", op)
		}
		seen[op.Value] = true
	}
	for _, source := range []model.CoreDataSource{{IsProduction: true}, {IsQuery: 1}, {DBType: model.DBTypeDoris}, {DBType: model.DBTypeHBase}} {
		if AutoTaskSource(&source) {
			t.Fatal("ineligible source available for automation")
		}
	}
}
