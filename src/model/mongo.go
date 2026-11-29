package model

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"Yearning-go/src/lib/enc"
	"engine/mongoconn"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// DBTypeMongoDB 数据源类型：0 mysql（默认）、1 PostgreSQL、2 mongodb（另见 postgresql.go / redis.go）
const DBTypeMongoDB = 2

// MongoTimeout 建立连接与探活的超时
const MongoTimeout = mongoconn.Timeout

// MongoSystemDB 系统库，不对用户暴露
var MongoSystemDB = map[string]struct{}{"admin": {}, "config": {}, "local": {}}

func (s *CoreDataSource) mongoConfig(password string) (mongoconn.Config, error) {
	if err := s.Connection.Validate("mongodb"); err != nil {
		return mongoconn.Config{}, err
	}
	c := s.Connection.MongoDB
	return mongoconn.Config{
		Address: c.Address, Port: c.Port, Username: s.Username, Password: password,
		AuthDB: c.AuthDB, CA: s.CAFile, Cert: s.Cert, Key: s.KeyFile,
	}, nil
}

// MongoURI 返回共享配置生成的连接串；无效配置返回空字符串。
// 连接串包含明文凭据，不应写入日志。建连入口会返回具体的配置错误。
func MongoURI(s *CoreDataSource, password string) string {
	cfg, err := s.mongoConfig(password)
	if err != nil {
		return ""
	}
	uri, _ := mongoconn.URI(cfg)
	return uri
}

// ConnectMongo 为现有无 context 的调用方保留入口；调用方负责 Disconnect。
func (s *CoreDataSource) ConnectMongo() (*mongo.Client, error) {
	return s.ConnectMongoContext(context.Background())
}

// ConnectMongoContext 解密数据源口令，在调用方 context 内建连和探活。
func (s *CoreDataSource) ConnectMongoContext(ctx context.Context) (*mongo.Client, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	password := ""
	if s.Password != "" {
		password = enc.Decrypt(C.General.SecretKey, s.Password)
		if password == "" {
			return nil, fmt.Errorf("MongoDB password decryption failed")
		}
	}
	return s.ConnectMongoWithContext(ctx, password)
}

// ConnectMongoWith 为已解密明文口令的现有调用方保留入口。
func (s *CoreDataSource) ConnectMongoWith(password string) (*mongo.Client, error) {
	return s.ConnectMongoWithContext(context.Background(), password)
}

// ConnectMongoWithContext 接收明文口令，避免数据源检测时重复解密。
func (s *CoreDataSource) ConnectMongoWithContext(ctx context.Context, password string) (*mongo.Client, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg, err := s.mongoConfig(password)
	if err != nil {
		return nil, err
	}
	return mongoconn.Open(ctx, cfg)
}

// MongoDatabases 列出业务库，过滤系统库与 ExcludeDbList。
func (s *CoreDataSource) MongoDatabases() ([]string, error) {
	return s.MongoDatabasesContext(context.Background())
}

func (s *CoreDataSource) MongoDatabasesContext(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, MongoTimeout)
	defer cancel()
	client, err := s.ConnectMongoContext(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = mongoconn.Close(ctx, client) }()
	names, err := client.ListDatabaseNames(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	exclude := map[string]struct{}{}
	for _, n := range strings.Split(s.ExcludeDbList, ",") {
		if n = strings.TrimSpace(n); n != "" {
			exclude[n] = struct{}{}
		}
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if _, ok := MongoSystemDB[n]; ok {
			continue
		}
		if _, ok := exclude[n]; ok {
			continue
		}
		out = append(out, n)
	}
	return out, nil
}

// MongoCollections 列出指定库下的集合。
func (s *CoreDataSource) MongoCollections(database string) ([]string, error) {
	return s.MongoCollectionsContext(context.Background(), database)
}

func (s *CoreDataSource) MongoCollectionsContext(ctx context.Context, database string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if database == "" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, MongoTimeout)
	defer cancel()
	client, err := s.ConnectMongoContext(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = mongoconn.Close(ctx, client) }()
	return client.Database(database).ListCollectionNames(ctx, bson.M{})
}

// MongoSampleSize 每个集合取样推断字段的文档数。
const MongoSampleSize = 50

// MongoMaxSampleCollections 未指定集合时，最多取样多少个集合。
const MongoMaxSampleCollections = 10

// MongoCollectionSchema 对集合取样，输出如 "users(_id, name, email)"。
// 只取字段名、不取字段值，供 AI 建议感知数据结构。
func (s *CoreDataSource) MongoCollectionSchema(database string, collections []string) ([]string, error) {
	return s.MongoCollectionSchemaContext(context.Background(), database, collections)
}

func (s *CoreDataSource) MongoCollectionSchemaContext(ctx context.Context, database string, collections []string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if database == "" || len(collections) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, MongoTimeout*2)
	defer cancel()
	client, err := s.ConnectMongoContext(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = mongoconn.Close(ctx, client) }()
	out := make([]string, 0, len(collections))
	for _, name := range collections {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if name == "" {
			continue
		}
		cur, err := client.Database(database).Collection(name).Aggregate(ctx, bson.A{
			bson.D{{Key: "$sample", Value: bson.D{{Key: "size", Value: MongoSampleSize}}}},
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			out = append(out, fmt.Sprintf("%s(取样失败: %v)", name, err))
			continue
		}
		fields, err := mongoSampleFields(ctx, cur)
		if err != nil {
			return nil, fmt.Errorf("sample mongodb collection: %w", err)
		}
		out = append(out, fmt.Sprintf("%s(%s)", name, strings.Join(fields, ", ")))
	}
	return out, nil
}

func mongoSampleFields(ctx context.Context, cur *mongo.Cursor) ([]string, error) {
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), mongoconn.CleanupTimeout)
		defer cancel()
		_ = cur.Close(cleanup)
	}()
	seen := map[string]struct{}{}
	for cur.Next(ctx) {
		var doc bson.M
		if err := cur.Decode(&doc); err != nil {
			return nil, err
		}
		for k := range doc {
			seen[k] = struct{}{}
		}
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fields := make([]string, 0, len(seen))
	for k := range seen {
		fields = append(fields, k)
	}
	sort.Strings(fields)
	return fields, nil
}
