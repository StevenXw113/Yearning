package service

import (
	"Yearning-go/src/lib/governance"
	"Yearning-go/src/model"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

type governanceUpgrade struct {
	Version   uint `gorm:"primaryKey;autoIncrement:false"`
	AppliedAt time.Time
}

func (governanceUpgrade) TableName() string { return "v4_schema_migrations" }

// prepareGovernance initializes the current flow model on the existing MySQL 8 database.
func prepareGovernance(db *gorm.DB) error {
	if db == nil {
		return errors.New("governance database is unavailable")
	}
	if !db.Migrator().HasColumn(&model.CoreAccount{}, "role") {
		if err := db.Migrator().AddColumn(&model.CoreAccount{}, "Role"); err != nil {
			return fmt.Errorf("add management role: %w", err)
		}
	}
	for _, schema := range append(governance.Models(), &governanceUpgrade{}) {
		if err := db.AutoMigrate(schema); err != nil {
			return fmt.Errorf("prepare governance schema: %w", err)
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var applied governanceUpgrade
		err := tx.First(&applied, "version = ?", 1).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Create(&governanceUpgrade{Version: 1, AppliedAt: time.Now().UTC()}).Error; err != nil {
			return err
		}
		// Bootstrap once. Later role revocations survive restarts and config changes.
		names := []string{"admin"}
		for _, name := range strings.Split(model.C.General.SuperUsers, ",") {
			if name = strings.TrimSpace(name); name != "" {
				names = append(names, name)
			}
		}
		var accounts []model.CoreAccount
		if err := tx.Select("id, username").Where("username IN ?", names).Find(&accounts).Error; err != nil {
			return err
		}
		var ids []uint
		for _, account := range accounts {
			for _, name := range names {
				if account.Username == name {
					ids = append(ids, account.ID)
					break
				}
			}
		}
		if len(ids) > 0 {
			if err := tx.Model(&model.CoreAccount{}).Where("id IN ?", ids).Update("role", model.RoleAdmin).Error; err != nil {
				return err
			}
		}
		var administrators int64
		if err := tx.Model(&model.CoreAccount{}).Where("role = ?", model.RoleAdmin).Count(&administrators).Error; err != nil {
			return err
		}
		if administrators == 0 {
			return errors.New("no initial administrator found; configure an existing account in SuperUsers before first startup")
		}
		return nil
	})
}
