package service

import (
	"Yearning-go/src/model"
	"errors"
	"gorm.io/gorm"
)

func migrateLegacyTaskDatabase(db *gorm.DB) error {
	m := db.Migrator()
	if !m.HasTable(&model.CoreAutoTask{}) || !m.HasColumn(&model.CoreAutoTask{}, "base") {
		return nil
	}
	if !m.HasColumn(&model.CoreAutoTask{}, "data_base") {
		return m.RenameColumn(&model.CoreAutoTask{}, "base", "data_base")
	}
	// A previous partial upgrade may have both columns. Conflicting values need
	// operator reconciliation; never erase one while choosing the other silently.
	var conflicts int64
	if err := db.Table("core_auto_tasks").Where("COALESCE(base,'') <> '' AND COALESCE(data_base,'') <> '' AND BINARY base <> BINARY data_base").Count(&conflicts).Error; err != nil {
		return err
	}
	if conflicts > 0 {
		return errors.New("core_auto_tasks.base 与 data_base 值冲突，请核对后重新升级；原值已保留")
	}
	if err := db.Exec("UPDATE core_auto_tasks SET data_base=base WHERE COALESCE(data_base,'')='' AND COALESCE(base,'')<>''").Error; err != nil {
		return err
	}
	return m.DropColumn(&model.CoreAutoTask{}, "base")
}
