package db

import (
	"testing"

	"Yearning-go/src/model"
)

func TestValidateRuleSetBinding(t *testing.T) {
	mongoSource := &model.CoreDataSource{DBType: model.DBTypeMongoDB, RuleId: 1}
	mysqlSource := &model.CoreDataSource{DBType: 0, RuleId: 1}

	cases := []struct {
		name    string
		source  *model.CoreDataSource
		rule    *model.CoreRules
		wantErr bool
	}{
		{"Mongo 拒绝非法定义", mongoSource, &model.CoreRules{Dialect: "mongodb", Definition: []byte(`{}`)}, true},
		{
			"Mongo 绑定有效定义",
			mongoSource,
			&model.CoreRules{Dialect: "mongodb", Definition: []byte(`{
				"dialect": "mongodb",
				"dialects": ["mongodb"],
				"scope": "data_source",
				"settings": {},
				"rules": [
					{"id":"mongo.collection.drop","enabled":true,"level":"error"},
					{"id":"mongo.collection.rename","enabled":true,"level":"error"},
					{"id":"mongo.account.privilege","enabled":true,"level":"error"}
				]
			}`)},
			false,
		},
		{"Mongo 拒绝 MySQL 方言", mongoSource, &model.CoreRules{Dialect: "mysql"}, true},
		{"MongoDB 方言规则集可直接绑定", mongoSource, &model.CoreRules{Dialect: "mongodb"}, false},
		{"MySQL 绑定无方言规则集", mysqlSource, &model.CoreRules{}, false},
		{"MySQL 拒绝 Mongo 方言", mysqlSource, &model.CoreRules{Dialect: "mongodb"}, true},
		{"MySQL 拒绝 Redis 方言", mysqlSource, &model.CoreRules{Dialect: "redis"}, true},
		{"非 Mongo 拒绝 Definition", mysqlSource, &model.CoreRules{Dialect: "mysql", Definition: []byte(`{}`)}, true},
		{"nil 规则集放行", mysqlSource, nil, false},
		{"无绑定放行", &model.CoreDataSource{DBType: 0, RuleId: 0}, &model.CoreRules{Dialect: "mongodb"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validateRuleSetBinding(c.source, c.rule)
			if (err != nil) != c.wantErr {
				t.Fatalf("validateRuleSetBinding() error = %v, wantErr %v", err, c.wantErr)
			}
		})
	}
}
