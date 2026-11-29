package model

import (
	"engine/api"
	"strings"
	"testing"
)

// 回归:无认证 MongoDB 数据源(空用户名)曾生成 mongodb://:@host 的非法 URI,
// mongo 驱动直接报 "username required if URI contains user info",连接测试永远失败。
func TestMongoURINoAuth(t *testing.T) {
	s := &CoreDataSource{Connection: mongoTestConnection("127.0.0.1", 27017, "admin")}
	uri := MongoURI(s, "")
	if strings.Contains(uri, "@") {
		t.Fatalf("空用户名不应携带 user info: %s", uri)
	}
	if !strings.Contains(uri, "mongodb://127.0.0.1:27017/") {
		t.Fatalf("URI 形态错误: %s", uri)
	}
}

func TestMongoURIWithAuth(t *testing.T) {
	s := &CoreDataSource{Connection: mongoTestConnection("127.0.0.1", 27017, "admin"), Username: "yrn"}
	uri := MongoURI(s, "pw")
	if !strings.Contains(uri, "yrn:pw@") {
		t.Fatalf("有用户名时应携带凭据: %s", uri)
	}
	if !strings.Contains(uri, "authSource=admin") {
		t.Fatalf("应带 authSource: %s", uri)
	}
}

func TestMongoURISeedList(t *testing.T) {
	s := &CoreDataSource{Connection: mongoTestConnection("mongo1:27017,mongo2:27018", 27019, "")}
	uri := MongoURI(s, "")
	if !strings.HasPrefix(uri, "mongodb://mongo1:27017,mongo2:27018/") {
		t.Fatalf("seed list changed: %s", uri)
	}
}

func TestMongoURICompleteAddress(t *testing.T) {
	s := &CoreDataSource{Connection: mongoTestConnection("mongodb://localhost/app?authSource=accounts&replicaSet=rs0", 0, "")}
	uri := MongoURI(s, "")
	if uri != s.Connection.MongoDB.Address {
		t.Fatalf("URI options changed: %s", uri)
	}
	s.Username, s.Connection.MongoDB.AuthDB = "new", "admin"
	uri = MongoURI(s, "new-pass")
	if !strings.Contains(uri, "new:new-pass@") || !strings.Contains(uri, "authSource=admin") || !strings.Contains(uri, "replicaSet=rs0") {
		t.Fatalf("structured override lost URI settings: %s", uri)
	}
}

func TestMongoURIInvalidReturnsEmpty(t *testing.T) {
	if uri := MongoURI(&CoreDataSource{Connection: mongoTestConnection("localhost", 27017, "")}, "password-only"); uri != "" {
		t.Fatal("invalid password-only config should not produce a URI")
	}
}

func mongoTestConnection(address string, port int, authDB string) *api.ConnectionConfig {
	return &api.ConnectionConfig{Version: 1, Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: address, Port: port, AuthDB: authDB}}
}
