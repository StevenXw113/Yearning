package model

import (
	"engine/api"
	"engine/redisconn"
	"testing"
)

// INFO keyspace 只返回有键的库：托管实例 databases 常配成 256，不能把空库也列进树里
func TestKeyspaceDatabases(t *testing.T) {
	info := "# Keyspace\r\ndb1:keys=2,expires=0,avg_ttl=0\r\ndb0:keys=3,expires=1,avg_ttl=0\r\n"
	got := keyspaceDatabases(info)
	if len(got) != 2 || got[0] != "db0" || got[1] != "db1" {
		t.Fatalf("应按库号排序返回 db0/db1, got %v", got)
	}
	if dbs := keyspaceDatabases("# Keyspace\r\n"); len(dbs) != 0 {
		t.Errorf("空 keyspace 不应返回库, got %v", dbs)
	}
}

func TestRedisSharedConfig(t *testing.T) {
	s := &CoreDataSource{Connection: &api.ConnectionConfig{Version: 1, Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "localhost", Port: 6379, Mode: "proxy"}}, Username: "app"}
	cfg, err := s.redisConfig("secret", 2)
	if err != nil {
		t.Fatal(err)
	}
	opts, err := redisconn.BuildOptions(cfg)
	if err != nil || opts.DB != 2 || opts.Username != "app" || opts.MaxRetries != -1 {
		t.Fatalf("%+v %v", opts, err)
	}
	s.Connection.Redis.Mode = "cluster"
	cfg, err = s.redisConfig("", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := redisconn.BuildOptions(cfg); err == nil {
		t.Fatal("cluster nonzero DB accepted")
	}
	if _, err := (&CoreDataSource{IP: "localhost", Port: 6379}).redisConfig("", 0); err == nil {
		t.Fatal("legacy Redis config accepted")
	}
}
