package model

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"Yearning-go/src/lib/enc"
	"engine/redisconn"

	"github.com/redis/go-redis/v9"
)

// DBTypeRedis 数据源类型：0 mysql（默认）、1 PostgreSQL、2 mongodb、3 redis、4 doris
const DBTypeRedis = 3

// RedisTimeout 建立连接与探活的超时
const RedisTimeout = 15 * time.Second

// RedisDefaultDatabases Redis 默认的逻辑库数量（redis.conf 的 databases，默认 16）
const RedisDefaultDatabases = 16

// RedisScanLimit 列键名时单次抽样的上限。
// 查询页只需展示一批键名，取够就停，避免在大实例上长时间游标遍历。
const RedisScanLimit = 200

// RedisConn 统一单机与集群客户端：*redis.Client、*redis.ClusterClient 都实现该接口
type RedisConn = redis.UniversalClient

// IsRedisCluster reports the explicitly configured client topology.
func IsRedisCluster(c RedisConn) bool { _, ok := c.(*redis.ClusterClient); return ok }

func (s *CoreDataSource) redisConfig(password string, db int) (redisconn.Config, error) {
	if err := s.Connection.Validate("redis"); err != nil {
		return redisconn.Config{}, err
	}
	c := s.Connection.Redis
	return redisconn.Config{Address: c.Address, Port: c.Port, Mode: c.Mode, DB: db, Username: s.Username, Password: password, CA: s.CAFile, Cert: s.Cert, Key: s.KeyFile}, nil
}

func (s *CoreDataSource) ConnectRedis() (RedisConn, error) {
	return s.ConnectRedisContext(context.Background(), 0)
}
func (s *CoreDataSource) ConnectRedisWith(password string) (RedisConn, error) {
	return s.ConnectRedisWithContext(context.Background(), password, 0)
}
func (s *CoreDataSource) ConnectRedisDB(db int) (RedisConn, error) {
	return s.ConnectRedisContext(context.Background(), db)
}
func (s *CoreDataSource) ConnectRedisContext(ctx context.Context, db int) (RedisConn, error) {
	password := ""
	if s.Password != "" {
		password = enc.Decrypt(C.General.SecretKey, s.Password)
		if password == "" {
			return nil, fmt.Errorf("Redis password decryption failed")
		}
	}
	return s.ConnectRedisWithContext(ctx, password, db)
}
func (s *CoreDataSource) ConnectRedisWithContext(ctx context.Context, password string, db int) (RedisConn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg, err := s.redisConfig(password, db)
	if err != nil {
		return nil, err
	}
	return redisconn.Open(ctx, cfg)
}

// RedisMetadataResult describes a bounded, best-effort view, not a snapshot.
// Truncated is also true for database lists inferred from keyspace or defaults.
type RedisMetadataResult struct {
	Names        []string `json:"names"`
	Source       string   `json:"source"`
	Truncated    bool     `json:"truncated"`
	NodesTotal   int      `json:"nodes_total"`
	NodesScanned int      `json:"nodes_scanned"`
}

const (
	redisMetadataMaxBytes = 1 << 20
	redisMetadataMaxCalls = 100
)

func (s *CoreDataSource) RedisDatabases() ([]string, error) {
	result, err := s.RedisDatabasesResult(context.Background())
	return result.Names, err
}

// RedisDatabasesResult bounds connection and metadata work by the caller's context.
func (s *CoreDataSource) RedisDatabasesResult(ctx context.Context) (RedisMetadataResult, error) {
	ctx, cancel := context.WithTimeout(ctx, RedisTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return RedisMetadataResult{}, err
	}
	client, err := s.ConnectRedisContext(ctx, 0)
	if err != nil {
		return RedisMetadataResult{}, err
	}
	defer func() { _ = client.Close() }()
	return redisDatabaseMetadata(ctx, client, IsRedisCluster(client))
}

func redisDatabaseMetadata(ctx context.Context, client RedisConn, cluster bool) (RedisMetadataResult, error) {
	if err := ctx.Err(); err != nil {
		return RedisMetadataResult{}, err
	}
	if cluster {
		return RedisMetadataResult{Names: []string{"db0"}, Source: "cluster"}, nil
	}
	if m, err := client.ConfigGet(ctx, "databases").Result(); err == nil {
		if n, err := strconv.Atoi(m["databases"]); err == nil && n > 0 && n <= 65536 {
			names := make([]string, n)
			for i := range names {
				names[i] = "db" + strconv.Itoa(i)
			}
			return RedisMetadataResult{Names: names, Source: "config"}, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return RedisMetadataResult{}, err
	}
	if info, err := client.Info(ctx, "keyspace").Result(); err == nil {
		return RedisMetadataResult{Names: keyspaceDatabases(info), Source: "info_keyspace", Truncated: true}, nil
	}
	if err := ctx.Err(); err != nil {
		return RedisMetadataResult{}, err
	}
	names := make([]string, RedisDefaultDatabases)
	for i := range names {
		names[i] = "db" + strconv.Itoa(i)
	}
	return RedisMetadataResult{Names: names, Source: "assumed_default", Truncated: true}, nil
}

func keyspaceDatabases(info string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, line := range strings.Split(info, "\n") {
		name, _, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok || !strings.HasPrefix(name, "db") {
			continue
		}
		n, err := strconv.Atoi(name[2:])
		if err != nil || n < 0 || n > 65535 || name != "db"+strconv.Itoa(n) || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.Slice(out, func(i, j int) bool { a, _ := strconv.Atoi(out[i][2:]); b, _ := strconv.Atoi(out[j][2:]); return a < b })
	return out
}

func (s *CoreDataSource) RedisScanKeys(db int, pattern string, limit int) ([]string, error) {
	result, err := s.RedisScanKeysResult(context.Background(), db, pattern, limit)
	return result.Names, err
}

type redisKeyScanner interface {
	Scan(context.Context, uint64, string, int64) *redis.ScanCmd
}

// RedisScanKeysResult visits every cluster master. Any master failure fails the
// entire result. COUNT is a hint; returned keys are independently bounded.
func (s *CoreDataSource) RedisScanKeysResult(ctx context.Context, db int, pattern string, limit int) (RedisMetadataResult, error) {
	ctx, cancel := context.WithTimeout(ctx, RedisTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return RedisMetadataResult{}, err
	}
	client, err := s.ConnectRedisContext(ctx, db)
	if err != nil {
		return RedisMetadataResult{}, err
	}
	defer func() { _ = client.Close() }()
	nodes := []redisKeyScanner{client}
	source := "scan"
	if cluster, ok := client.(*redis.ClusterClient); ok {
		source = "cluster_scan"
		nodes = nil
		var mu sync.Mutex
		err = cluster.ForEachMaster(ctx, func(ctx context.Context, node *redis.Client) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			mu.Lock()
			nodes = append(nodes, node)
			mu.Unlock()
			return nil
		})
		if err != nil {
			return RedisMetadataResult{}, err
		}
	}
	return scanRedisMetadata(ctx, nodes, pattern, limit, source)
}

func scanRedisMetadata(ctx context.Context, nodes []redisKeyScanner, pattern string, limit int, source string) (RedisMetadataResult, error) {
	if err := ctx.Err(); err != nil {
		return RedisMetadataResult{}, err
	}
	if len(nodes) == 0 || len(nodes) > redisMetadataMaxCalls {
		return RedisMetadataResult{}, fmt.Errorf("Redis metadata master count %d exceeds scan coverage budget", len(nodes))
	}
	if pattern == "" {
		pattern = "*"
	}
	if limit <= 0 || limit > RedisScanLimit {
		limit = RedisScanLimit
	}
	result := RedisMetadataResult{Source: source, NodesTotal: len(nodes)}
	seen := make(map[string]bool)
	cursors := make([]uint64, len(nodes))
	done := make([]bool, len(nodes))
	usedBytes, calls := 0, 0
	budgetFull := false
	for {
		pending := false
		for i, node := range nodes {
			if done[i] {
				continue
			}
			// First page of every master is mandatory, even once the result is full.
			if calls >= redisMetadataMaxCalls || (result.NodesScanned == len(nodes) && budgetFull) {
				result.Truncated = true
				continue
			}
			if err := ctx.Err(); err != nil {
				return RedisMetadataResult{}, err
			}
			batch, next, err := node.Scan(ctx, cursors[i], pattern, int64(limit)).Result()
			calls++
			if err != nil {
				return RedisMetadataResult{}, fmt.Errorf("Redis metadata master %d: %w", i+1, err)
			}
			if err := ctx.Err(); err != nil {
				return RedisMetadataResult{}, err
			}
			if calls <= len(nodes) {
				result.NodesScanned++
			}
			for _, key := range batch {
				if seen[key] {
					continue
				}
				if len(result.Names) >= limit || len(key)+8 > redisMetadataMaxBytes-usedBytes {
					result.Truncated = true
					budgetFull = true
					continue
				}
				seen[key] = true
				result.Names = append(result.Names, key)
				usedBytes += len(key) + 8
			}
			cursors[i] = next
			done[i] = next == 0
			pending = pending || next != 0
			if len(result.Names) >= limit {
				budgetFull = true
			}
		}
		if !pending {
			break
		}
		if budgetFull || calls >= redisMetadataMaxCalls {
			result.Truncated = true
			break
		}
	}
	sort.Strings(result.Names)
	return result, nil
}
