package server

import (
	"context"
	"engine/api"
	"testing"
)

func TestConnectMongoRejectsInvalidConfig(t *testing.T) {
	for _, ds := range []*api.DataSource{nil, {}, {Ip: "localhost", Password: "secret"}} {
		if client, err := connectMongo(context.Background(), ds); err == nil {
			if client != nil {
				t.Fatal("invalid configuration created client")
			}
			t.Fatal("invalid configuration accepted")
		}
	}
}
