package db

import (
	"Yearning-go/src/model"
	"engine/api"
	"testing"
)

func TestTargetEnvironmentIsolation(t *testing.T) {
	s := model.CoreDataSource{ID: 8, SourceId: "prod", EnvironmentTag: "production", IP: "localhost", Port: 6379, Password: "fixture"}
	sourceHarness(t, s)
	next := &model.CoreDataSource{DBType: 3, EnvironmentTag: "test", Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "other:6379,127.0.0.1:6379", Port: 6379}}}
	if validateTarget(nil, next, &sourceMutation{}) == nil {
		t.Fatal("production member copied to test")
	}
	next.Connection.Redis.Address = "other:6379"
	if err := validateTarget(nil, next, &sourceMutation{}); err != nil {
		t.Fatal(err)
	}
	if validateTarget(&s, next, &sourceMutation{}) == nil {
		t.Fatal("production downgrade")
	}
	moved := s
	moved.IP = "new.invalid"
	moved.Password = ""
	if validateTarget(&s, &moved, &sourceMutation{}) == nil {
		t.Fatal("production password reused on another target")
	}
}
