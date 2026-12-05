package db

import (
	"Yearning-go/src/lib/dbengine"
	"gorm.io/gorm"
)

// accordingToSourceAddress searches the address shown by the datasource list.
// MongoDB/Redis/PostgreSQL use the connection namespace; stale ip is never a fallback.
func accordingToSourceAddress(text string) func(*gorm.DB) *gorm.DB {
	return dbengine.SourceAddressFilter(text)
}
