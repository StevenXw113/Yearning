package model

// CoreSqlRevision retains submitted examples and every DBA revision, including after archival.
type CoreSqlRevision struct {
	ChangeReview `gorm:"embedded"`
	ID           uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	WorkId       string `gorm:"type:varchar(50);not null;uniqueIndex:idx_sql_revision,priority:1" json:"work_id"`
	Version      uint   `gorm:"not null;uniqueIndex:idx_sql_revision,priority:2" json:"version"`
	SQL          string `gorm:"type:longtext;not null" json:"sql"`
	Username     string `gorm:"type:varchar(50);not null" json:"username"`
	Reason       string `gorm:"type:longtext;not null" json:"reason"`
	Time         string `gorm:"type:varchar(30);not null" json:"time"`
}
