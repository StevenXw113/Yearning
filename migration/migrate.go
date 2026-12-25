package main

import (
	"Yearning-go/src/model"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"strconv"
)

// 仅用于早期版本结构升级，当前版本不要重复执行。

type originOther struct {
	Limit string   `json:"limit"`
	IDC   []string `json:"idc"`
	Query bool     `json:"query"`

	Export      bool `json:"export"`
	ExQueryTime int  `json:"ex_query_time"`
}

func main() {
	model.DBNew("./conf.toml")
	var s []model.CoreDataSource
	model.DB().AutoMigrate(model.CoreDataSource{})
	model.DB().Model(model.CoreDataSource{}).Find(&s)
	for _, i := range s {
		if i.SourceId == "" {
			model.DB().Model(model.CoreDataSource{}).Where("id =?", i.ID).Updates(&model.CoreDataSource{SourceId: uuid.New().String()})
		}
	}
	model.DB().Exec("alter table core_query_orders change COLUMN query_per status tinyint(2) not null")
	model.DB().Migrator().DropColumn(model.CoreQueryOrder{}, "id_c")
	model.DB().Migrator().DropColumn(model.CoreQueryOrder{}, "ex_date")
	model.DB().Exec("alter table core_query_records change COLUMN base_name `schema` varchar(50) not null")
	model.DB().Migrator().DropColumn(model.CoreSqlOrder{}, "percent")
	model.DB().Migrator().DropColumn(model.CoreSqlOrder{}, "current")
	model.DB().Migrator().DropColumn(model.CoreSqlOrder{}, "executor")
	model.DB().Exec("alter table core_query_orders change COLUMN realname `real_name` varchar(50) not null")

	var conf model.CoreGlobalConfiguration
	model.DB().Model(model.CoreGlobalConfiguration{}).First(&conf)
	var o originOther
	_ = json.Unmarshal(conf.Other, &o)
	num, _ := strconv.Atoi(o.Limit)
	other := model.Other{
		Limit:       uint64(num),
		IDC:         o.IDC,
		ExQueryTime: o.ExQueryTime,

		Export: o.Export,
		Query:  o.Query,
	}
	b, _ := json.Marshal(other)
	model.DB().Model(model.CoreGlobalConfiguration{}).Where("1=1").Updates(&model.CoreGlobalConfiguration{Other: b})
	fmt.Println("迁移完成！")
}
