package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"engine/api"
	"engine/internal/datasource"
	"engine/internal/sourceconn"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Root credentials are accepted only through an opt-in private loopback fixture.
// Every created user, database and key belongs to this run and is removed.
func TestOtherObjectWorkspacesLive(t *testing.T) {
	path := os.Getenv("YEARNING_PV003_OBJECTS")
	if path == "" {
		t.Skip("set the private loopback workspace fixture")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var sources map[string]*api.DataSource
	if err := json.Unmarshal(data, &sources); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("pv3_%x", time.Now().UnixNano())
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	password := hex.EncodeToString(secret)
	engine := NewEngine()
	inspect := func(t *testing.T, source *api.DataSource, database, object, tab, sql, cursor string) *api.SourceReply {
		t.Helper()
		operation := api.SourceInspect
		if tab == "preview" {
			operation = api.SourcePreview
		}
		return engine.Source(t.Context(), &api.SourceRequest{Version: api.DataSourceContractVersion, Operation: operation, Source: source, Actor: name, RuleSet: &api.AuditRole{}, Inspect: api.ObjectRequest{Database: database, Object: object, Tab: tab, SQL: sql, Cursor: cursor}})
	}
	for _, kind := range []string{"mongodb", "redis", "doris"} {
		t.Run(kind, func(t *testing.T) {
			wire := sources[kind]
			if wire == nil {
				t.Fatal("missing fixture kind")
			}
			address := wire.Ip
			if kind == "mongodb" {
				address = wire.Connection.MongoDB.Address
			}
			if kind == "redis" {
				address = wire.Connection.Redis.Address
			}
			if address != "127.0.0.1" {
				t.Fatal("literal loopback fixture required")
			}
			root := sourceconn.FromAPI(wire)
			source := *wire
			source.Username, source.Password = name, password
			database, object := name, "allowed"
			deniedDatabase, deniedObject := name, "denied"
			switch kind {
			case "mongodb":
				client, err := root.ConnectMongoContext(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer client.Disconnect(context.Background())
				db := client.Database(database)
				defer db.Drop(context.Background())
				if _, err := db.Collection(object).InsertOne(t.Context(), bson.M{"id": 1, "v": "fixture"}); err != nil {
					t.Fatal(err)
				}
				if err := db.RunCommand(t.Context(), bson.D{{Key: "createUser", Value: name}, {Key: "pwd", Value: password}, {Key: "roles", Value: bson.A{bson.M{"role": "read", "db": database}}}}).Err(); err != nil {
					t.Fatal("create disposable MongoDB reader failed")
				}
				defer db.RunCommand(context.Background(), bson.D{{Key: "dropUser", Value: name}})
				connection := *wire.Connection
				mongo := *connection.MongoDB
				mongo.AuthDB = database
				connection.MongoDB = &mongo
				source.Connection = &connection
				deniedDatabase = "admin"
			case "redis":
				database, object, deniedObject = "db0", name+":allowed:string", name+":denied"
				client, err := root.ConnectRedisContext(t.Context(), 0)
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				defer client.Del(context.Background(), object, deniedObject)
				if err := client.Set(t.Context(), object, strings.Repeat("x", 5000), 0).Err(); err != nil {
					t.Fatal(err)
				}
				if err := client.Set(t.Context(), deniedObject, "private", 0).Err(); err != nil {
					t.Fatal(err)
				}
				if err := client.ACLSetUser(t.Context(), name, "reset", "on", ">"+password, "~"+name+":allowed:*", "+@read", "+ping", "+select", "+client|setinfo").Err(); err != nil {
					t.Fatal("create disposable Redis reader failed")
				}
				defer client.ACLDelUser(context.Background(), name)
				for _, cursor := range []string{"", "4096"} {
					rep := inspect(t, &source, database, object, "preview", "", cursor)
					if !rep.Ok || rep.Detail == nil || len(rep.Detail.Rows) != 1 || rep.Detail.More != (cursor == "") {
						t.Fatalf("bounded preview failed: %s", rep.Error)
					}
					encoded, _ := json.Marshal(rep.Detail.Rows)
					if (cursor == "" && !strings.Contains(string(encoded), strings.Repeat("x", 4096))) || (cursor != "" && !strings.Contains(string(encoded), strings.Repeat("x", 904))) {
						t.Fatal("preview page length changed")
					}
				}
				masked := source
				masked.InsulateWordList = name
				if rep := inspect(t, &masked, database, object, "preview", "", ""); !rep.Ok || strings.Contains(fmt.Sprint(rep.Detail.Rows), "xxxx") {
					t.Fatal("protected preview leaked values")
				}
				deniedDatabase = database
			case "doris":
				pool, err := datasource.For(4).OpenSQLQuery(t.Context(), root)
				if err != nil {
					t.Fatal(err)
				}
				defer pool.Close()
				exec := func(sql string) {
					t.Helper()
					if _, err := pool.ExecContext(t.Context(), sql); err != nil {
						t.Fatal(err)
					}
				}
				exec("CREATE DATABASE " + database)
				defer pool.ExecContext(context.Background(), "DROP DATABASE "+database+" FORCE")
				for _, table := range []string{object, deniedObject} {
					exec("CREATE TABLE " + database + "." + table + "(id INT,v INT) UNIQUE KEY(id) DISTRIBUTED BY HASH(id) BUCKETS 1 PROPERTIES(\"replication_num\"=\"1\")")
				}
				exec("CREATE USER '" + name + "' IDENTIFIED BY '" + password + "'")
				defer pool.ExecContext(context.Background(), "DROP USER '"+name+"'")
				exec("GRANT SELECT_PRIV ON " + database + "." + object + " TO '" + name + "'")
			}
			descriptor, _ := api.EngineByKind(kind)
			for _, tab := range datasource.For(descriptor.DBType).ObjectTabs() {
				if tab == "preview" {
					continue
				}
				rep := inspect(t, &source, database, object, tab, "", "")
				if !rep.Ok || rep.Detail == nil {
					t.Errorf("reader tab %s failed: %s", tab, rep.Error)
				}
			}
			rep := inspect(t, &source, deniedDatabase, deniedObject, "fields", "", "")
			if kind == "redis" {
				rep = inspect(t, &source, deniedDatabase, deniedObject, "key", "", "")
			}
			if rep.Ok && rep.Detail != nil && len(rep.Detail.Rows) > 0 {
				t.Fatal("reader accessed an unauthorized object")
			}
			if kind == "doris" {
				for _, sql := range []string{"SELECT id FROM " + database + "." + object, "UPDATE " + database + "." + object + " SET v=9", "SELECT 1; SELECT 2"} {
					rep := inspect(t, &source, database, object, "plan", sql, "")
					if rep.Ok != strings.HasPrefix(sql, "SELECT id") {
						t.Errorf("plan safety: %s: %s", sql, rep.Error)
					}
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			tab := "fields"
			if kind == "redis" {
				tab = "key"
			}
			if rep := engine.Source(ctx, &api.SourceRequest{Version: api.DataSourceContractVersion, Operation: api.SourceInspect, Source: &source, Inspect: api.ObjectRequest{Database: database, Object: object, Tab: tab}}); rep.Ok {
				t.Fatal("canceled inspection succeeded")
			}
		})
	}
}
