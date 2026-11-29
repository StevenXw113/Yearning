package db

import (
	"Yearning-go/src/model"
	"gorm.io/gorm"
)

// accordingToSourceAddress searches the address shown by the datasource list.
// MongoDB/Redis require their versioned namespace; stale ip is never a fallback.
func accordingToSourceAddress(text string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if text == "" {
			return db
		}
		return db.Where(`CASE db_type
   WHEN ? THEN CASE
    WHEN JSON_EXTRACT(connection, '$.version') = 1
     AND JSON_UNQUOTE(JSON_EXTRACT(connection, '$.kind')) = 'mongodb'
    THEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.mongodb.address')) END
   WHEN ? THEN CASE
    WHEN JSON_EXTRACT(connection, '$.version') = 1
     AND JSON_UNQUOTE(JSON_EXTRACT(connection, '$.kind')) = 'redis'
    THEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.redis.address')) END
   ELSE ip END LIKE ?`, model.DBTypeMongoDB, model.DBTypeRedis, "%"+text+"%")
	}
}
