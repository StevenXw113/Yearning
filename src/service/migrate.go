package service

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"gorm.io/gorm"
)

var coreModels = []any{
	&model.CoreAccount{}, &model.CoreDataSource{},
	&model.CoreGlobalConfiguration{}, &model.CoreRules{},
}

// UpdateData prepares only the tables used by the current API. Historical tables stay untouched.
func UpdateData() error {
	for _, schema := range coreModels {
		if err := model.DB().AutoMigrate(schema); err != nil {
			return fmt.Errorf("prepare metadata schema: %w", err)
		}
	}
	// Existing metadata databases may retain required source columns no longer written by the model.
	for _, column := range []struct{ name, definition string }{
		{"id_c", "varchar(50) NOT NULL DEFAULT ''"},
		{"allow_diag_commands", "tinyint NOT NULL DEFAULT 0"},
		{"redis_mode", "varchar(20) NOT NULL DEFAULT ''"},
		{"mongo_replica_set", "varchar(128) NOT NULL DEFAULT ''"},
		{"mongo_auth_mechanism", "varchar(32) NOT NULL DEFAULT ''"},
	} {
		if model.DB().Migrator().HasColumn(&model.CoreDataSource{}, column.name) {
			if err := model.DB().Exec("ALTER TABLE core_data_sources MODIFY " + column.name + " " + column.definition).Error; err != nil {
				return fmt.Errorf("prepare source column %s: %w", column.name, err)
			}
		}
	}
	return nil
}

func confirm(question string) bool {
	fmt.Printf("%s [y/N]: ", question)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	default:
		return false
	}
}

func Migrate() error {
	if model.DB().Migrator().HasTable(&model.CoreAccount{}) {
		return fmt.Errorf("数据库已经初始化，请直接运行 Yearning run")
	}
	if os.Getenv("IS_DOCKER") == "" && !confirm("是否已将数据库字符集设置为 UTF8MB4？") {
		return fmt.Errorf("已取消初始化")
	}
	if err := UpdateData(); err != nil {
		return err
	}
	err := model.DB().Transaction(func(tx *gorm.DB) error {
		account := model.CoreAccount{
			Username: "admin", Role: model.RoleAdmin, RealName: "管理员",
			Password:   factory.DjangoEncrypt("Yearning_admin", string(factory.GetRandom())),
			Department: "DBA", IsRecorder: 2,
		}
		if err := tx.Create(&account).Error; err != nil {
			return err
		}
		audit, err := json.Marshal(engine.AuditRole{})
		if err != nil {
			return err
		}
		other, err := json.Marshal(model.Other{Limit: 1000})
		if err != nil {
			return err
		}
		return tx.Create(&model.CoreGlobalConfiguration{
			Authorization: "global", AuditRole: audit, Other: other,
			Message: model.JSON(`{}`), AI: model.JSON(`{}`),
		}).Error
	})
	if err != nil {
		return fmt.Errorf("initialize metadata: %w", err)
	}
	if err := prepareGovernance(model.DB()); err != nil {
		return err
	}
	fmt.Println("初始化完成。默认账号 admin / Yearning_admin，请在账号管理中修改密码。")
	return nil
}
