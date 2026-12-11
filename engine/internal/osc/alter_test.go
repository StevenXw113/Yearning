package osc

import (
	"strings"
	"testing"

	"engine/api"
	model "engine/internal/sourceconn"
)

func TestOSCAlterArgumentsRejectValuesAndExpressions(t *testing.T) {
	for _, alter := range []string{
		"ADD COLUMN token VARCHAR(128) DEFAULT 'SECRET_CANARY'",
		"ADD COLUMN token INT DEFAULT 123456",
		"ADD COLUMN token VARBINARY(30) DEFAULT 0x534543524554",
		"ADD COLUMN token TEXT COMMENT 'SECRET_CANARY'",
		"ADD COLUMN token INT /* SECRET_CANARY */",
		"ADD COLUMN token INT -- SECRET_CANARY",
		"ADD COLUMN token INT # SECRET_CANARY",
		"ADD COLUMN token INT /*!80000 DEFAULT 123456 */",
		"ADD COLUMN token INT GENERATED ALWAYS AS (123456)",
		"ADD CONSTRAINT sensitive CHECK (token = 123456)",
		"PARTITION BY RANGE(token) (PARTITION sensitive VALUES LESS THAN (123456))",
		"ADD INDEX sensitive ((CAST('SECRET_CANARY' AS CHAR(20))))",
		"ADD COLUMN `SECRET_CANARY'` INT",
		"ADD COLUMN token INT; SELECT 'SECRET_CANARY'",
		"ADD COLUMN token INT\x00",
		"ADD COLUMN token INT\nCOMMENT 'SECRET_CANARY'",
		"ADD COLUMN token ENUM('SECRET_CANARY')",
		"ADD INDEX sensitive (token(123456789012345))",
		"ADD COLUMN token INT, ADD COLUMN hidden INT DEFAULT 123456",
		"",
	} {
		t.Run(strings.ReplaceAll(alter, "\x00", "NUL"), func(t *testing.T) {
			args, err := newOSCMigration(&api.Order{DataBase: "fixture"}, &model.CoreDataSource{}, "password", "fixture", alter, "")
			if err == nil || args != nil {
				t.Fatal("unsafe ALTER reached embedded migration")
			}
			if strings.Contains(err.Error(), "SECRET_CANARY") || strings.Contains(err.Error(), "123456") {
				t.Fatal("rejection exposed an ALTER value")
			}
			if args != nil {
				args.close()
			}
		})
	}
}

func TestOSCAlterArgumentsRetainOrdinaryColumnAndIndexDDL(t *testing.T) {
	for _, alter := range []string{
		"ADD COLUMN verified INT",
		"add column `verified` bigint unsigned not null",
		"ADD COLUMN label VARCHAR(255) NULL AFTER id",
		"ADD amount DECIMAL(12,2), DROP COLUMN old_amount",
		"MODIFY COLUMN created_at DATETIME(6) NULL FIRST",
		"CHANGE COLUMN old_name new_name VARBINARY(100)",
		"ADD INDEX idx_payload (payload(32), id DESC)",
		"ADD UNIQUE KEY idx_value (`verified`)",
		"ADD PRIMARY KEY (id)",
		"DROP INDEX idx_payload",
		"DROP PRIMARY KEY",
		"RENAME INDEX old_index TO new_index",
		"ALTER INDEX idx_payload INVISIBLE",
	} {
		t.Run(alter, func(t *testing.T) {
			args, err := newOSCMigration(&api.Order{DataBase: "fixture"}, &model.CoreDataSource{}, "password", "fixture", alter, "")
			if err != nil || args == nil {
				t.Fatalf("ordinary metadata-only ALTER rejected: %v", err)
			}
			if args != nil {
				args.close()
			}
		})
	}
}
