package model

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

// CreateAccount commits the account and its empty permission membership together.
func CreateAccount(account *CoreAccount) error {
	if account == nil || strings.TrimSpace(account.Username) == "" || account.Password == "" {
		return errors.New("用户名和密码不能为空")
	}
	return DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(account).Error; err != nil {
			return err
		}
		return tx.Create(&CoreGrained{Username: account.Username, Group: JSON(`[]`)}).Error
	})
}
