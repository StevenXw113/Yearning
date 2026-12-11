package sourceconn

import (
	"context"
	"engine/postgresconn"
	"engine/sqlpool"
	"errors"
	pgdrive "gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const PostgreSQLTimeout = postgresconn.Timeout

func (s *CoreDataSource) ConnectPostgreSQLWith(ctx context.Context, password, schema string) (*sqlpool.Lease, error) {
	if s == nil {
		return nil, errors.New("PostgreSQL datasource is required")
	}
	if err := s.Connection.Validate("postgres"); err != nil {
		return nil, err
	}
	c := s.Connection.Postgres
	return postgresconn.Acquire(ctx, postgresconn.Config{Address: c.Address, Port: c.Port, Database: c.Database, SSLMode: c.SSLMode, Username: s.Username, Password: password, Schema: schema, CA: s.CAFile, Cert: s.Cert, Key: s.KeyFile})
}

func (s *CoreDataSource) ConnectPostgreSQL(ctx context.Context, schema string) (*sqlpool.Lease, error) {
	if s == nil {
		return nil, errors.New("PostgreSQL datasource is required")
	}
	password := s.Password
	return s.ConnectPostgreSQLWith(ctx, password, schema)
}

func (s *CoreDataSource) PostgreSQLGorm(ctx context.Context, schema string) (*gorm.DB, error) {
	pool, err := s.ConnectPostgreSQL(ctx, schema)
	if err != nil {
		return nil, err
	}
	db, err := gorm.Open(pgdrive.New(pgdrive.Config{Conn: pool.DB}), &gorm.Config{Logger: newSafeGormLogger()})
	if err != nil {
		pool.Close()
		return nil, err
	}
	return db.WithContext(ctx).Set("engine_pool_release", pool.Close), nil
}
