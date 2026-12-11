package acceptance_test

import (
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/model"
	"context"
	"encoding/json"
	"engine/api"
	"os"
	"testing"
	"time"
)

func TestEngineHistoryInventory(t *testing.T) {
	config, path := os.Getenv("YEARNING_HISTORY_CONFIG"), os.Getenv("YEARNING_HISTORY_INVENTORY")
	if config == "" || path == "" {
		t.Skip("set dedicated history inventory configuration")
	}
	model.DBNew(config)
	client, err := calls.Client()
	if err != nil {
		t.Fatal(err)
	}
	var sources []model.CoreDataSource
	if err := model.DB().Order("db_type,id").Find(&sources).Error; err != nil {
		t.Fatal(err)
	}
	inventory := map[string]map[string][]string{}
	seen := map[int]bool{}
	for i := range sources {
		s := &sources[i]
		if seen[s.DBType] && s.SourceId != "a65695f0" {
			continue
		}
		seen[s.DBType] = true
		wire, err := calls.DataSourceToAPI(s)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		rep, err := client.Source(ctx, &api.SourceRequest{Version: 1, Operation: api.SourceDatabases, Source: wire})
		if err != nil || !rep.Ok {
			t.Fatal(rep, err)
		}
		inventory[s.SourceId] = map[string][]string{}
		for _, database := range rep.Names {
			objects, err := client.Source(ctx, &api.SourceRequest{Version: 1, Operation: api.SourceCollections, Source: wire, Database: database})
			if err != nil || !objects.Ok {
				t.Fatal(database, objects, err)
			}
			inventory[s.SourceId][database] = objects.Names
		}
	}
	b, _ := json.MarshalIndent(inventory, "", "  ")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log(string(b))
}
