package model

import (
	"Yearning-go/src/lib/enc"
	"context"
	"database/sql"
	"engine/postgresconn"
	"errors"
	pgdrive "gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const PostgreSQLTimeout = postgresconn.Timeout

func (s *CoreDataSource) ConnectPostgreSQLWith(ctx context.Context, password, schema string) (*sql.DB, error) {
	if s == nil {
		return nil, errors.New("PostgreSQL datasource is required")
	}
	if err := s.Connection.Validate("postgres"); err != nil {
		return nil, err
	}
	c := s.Connection.Postgres
	return postgresconn.Open(ctx, postgresconn.Config{Address: c.Address, Port: c.Port, Database: c.Database, SSLMode: c.SSLMode, Username: s.Username, Password: password, Schema: schema, CA: s.CAFile, Cert: s.Cert, Key: s.KeyFile})
}

func (s *CoreDataSource) ConnectPostgreSQL(ctx context.Context, schema string) (*sql.DB, error) {
	if s == nil {
		return nil, errors.New("PostgreSQL datasource is required")
	}
	password := ""
	if s.Password != "" {
		password = enc.Decrypt(C.General.SecretKey, s.Password)
		if password == "" {
			return nil, errors.New("PostgreSQL password decryption failed")
		}
	}
	return s.ConnectPostgreSQLWith(ctx, password, schema)
}

func (s *CoreDataSource) PostgreSQLGorm(ctx context.Context, schema string) (*gorm.DB, error) {
	pool, err := s.ConnectPostgreSQL(ctx, schema)
	if err != nil {
		return nil, err
	}
	db, err := gorm.Open(pgdrive.New(pgdrive.Config{Conn: pool}), &gorm.Config{Logger: newSafeGormLogger()})
	if err != nil {
		pool.Close()
		return nil, err
	}
	return db.WithContext(ctx), nil
}
