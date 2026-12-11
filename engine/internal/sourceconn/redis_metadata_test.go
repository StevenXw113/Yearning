package sourceconn

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/redis/go-redis/v9"
)

type metadataScanner struct {
	calls int
	run   func(context.Context, uint64) ([]string, uint64, error)
}

func (s *metadataScanner) Scan(ctx context.Context, cursor uint64, _ string, _ int64) *redis.ScanCmd {
	s.calls++
	keys, next, err := s.run(ctx, cursor)
	return redis.NewScanCmdResult(keys, next, err)
}

func TestRedisMetadataScansEveryMasterAndDeduplicates(t *testing.T) {
	a := &metadataScanner{run: func(_ context.Context, cursor uint64) ([]string, uint64, error) {
		if cursor == 0 {
			return []string{"shared", "a"}, 7, nil
		}
		return []string{"a", "c"}, 0, nil
	}}
	b := &metadataScanner{run: func(context.Context, uint64) ([]string, uint64, error) { return []string{"shared", "b"}, 0, nil }}
	got, err := scanRedisMetadata(context.Background(), []redisKeyScanner{a, b}, "*", 10, "cluster_scan")
	if err != nil || !reflect.DeepEqual(got.Names, []string{"a", "b", "c", "shared"}) || got.Truncated || got.NodesScanned != 2 || got.NodesTotal != 2 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestRedisMetadataBudgetStillChecksEveryMaster(t *testing.T) {
	failed := errors.New("master unavailable")
	a := &metadataScanner{run: func(context.Context, uint64) ([]string, uint64, error) { return []string{"a", "b", "c"}, 1, nil }}
	b := &metadataScanner{run: func(context.Context, uint64) ([]string, uint64, error) { return nil, 0, failed }}
	got, err := scanRedisMetadata(context.Background(), []redisKeyScanner{a, b}, "*", 1, "cluster_scan")
	if !errors.Is(err, failed) || len(got.Names) != 0 || b.calls != 1 {
		t.Fatalf("partial metadata must fail: %+v err=%v calls=%d", got, err, b.calls)
	}
}

func TestRedisMetadataBoundsRowsBytesAndRounds(t *testing.T) {
	tests := []struct {
		name  string
		keys  []string
		next  uint64
		limit int
		want  []string
		calls int
	}{
		{"rows", []string{"a", "a", "b", "c"}, 0, 2, []string{"a", "b"}, 1},
		{"bytes", []string{strings.Repeat("x", redisMetadataMaxBytes+1)}, 0, 10, nil, 1},
		{"rounds", nil, 7, 10, nil, redisMetadataMaxCalls},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &metadataScanner{run: func(context.Context, uint64) ([]string, uint64, error) { return tt.keys, tt.next, nil }}
			got, err := scanRedisMetadata(context.Background(), []redisKeyScanner{s}, "*", tt.limit, "scan")
			if err != nil || !got.Truncated || !reflect.DeepEqual(got.Names, tt.want) || s.calls != tt.calls {
				t.Fatalf("result=%+v err=%v calls=%d", got, err, s.calls)
			}
		})
	}
}

func TestRedisMetadataCanceledBeforeConnecting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var source *CoreDataSource
	if _, err := source.RedisScanKeysResult(ctx, 0, "", 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("scan: %v", err)
	}
	if _, err := source.RedisDatabasesResult(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("databases: %v", err)
	}
}

type metadataDatabaseClient struct {
	RedisConn
	config    map[string]string
	configErr error
	info      string
	infoErr   error
}

func (c metadataDatabaseClient) ConfigGet(context.Context, string) *redis.MapStringStringCmd {
	return redis.NewMapStringStringResult(c.config, c.configErr)
}
func (c metadataDatabaseClient) Info(context.Context, ...string) *redis.StringCmd {
	return redis.NewStringResult(c.info, c.infoErr)
}

func TestRedisDatabaseMetadataProvenance(t *testing.T) {
	denied := errors.New("not permitted")
	for _, tt := range []struct {
		name      string
		client    metadataDatabaseClient
		source    string
		truncated bool
		names     []string
	}{
		{"config", metadataDatabaseClient{config: map[string]string{"databases": "2"}}, "config", false, []string{"db0", "db1"}},
		{"keyspace", metadataDatabaseClient{configErr: denied, info: "db2:keys=1\ndb2:keys=1\ndb-1:keys=1\ndb01:keys=1\ndb0:keys=2"}, "info_keyspace", true, []string{"db0", "db2"}},
		{"empty keyspace", metadataDatabaseClient{configErr: denied}, "info_keyspace", true, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := redisDatabaseMetadata(context.Background(), tt.client, false)
			if err != nil || got.Source != tt.source || got.Truncated != tt.truncated || !reflect.DeepEqual(got.Names, tt.names) {
				t.Fatalf("metadata=%+v err=%v", got, err)
			}
		})
	}
	got, err := redisDatabaseMetadata(context.Background(), metadataDatabaseClient{configErr: denied, infoErr: denied}, false)
	if err != nil || got.Source != "assumed_default" || !got.Truncated || len(got.Names) != 16 {
		t.Fatalf("fallback=%+v err=%v", got, err)
	}
	got, err = redisDatabaseMetadata(context.Background(), nil, true)
	if err != nil || got.Source != "cluster" || got.Truncated || !reflect.DeepEqual(got.Names, []string{"db0"}) {
		t.Fatalf("cluster=%+v err=%v", got, err)
	}
}

func TestRedisMetadataCancellationDiscardsPartialResults(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := &metadataScanner{run: func(context.Context, uint64) ([]string, uint64, error) { return []string{"a"}, 0, nil }}
	second := &metadataScanner{run: func(context.Context, uint64) ([]string, uint64, error) { cancel(); return []string{"b"}, 0, nil }}
	got, err := scanRedisMetadata(ctx, []redisKeyScanner{first, second}, "*", 10, "cluster_scan")
	if !errors.Is(err, context.Canceled) || len(got.Names) != 0 {
		t.Fatalf("partial success on cancellation: %+v err=%v", got, err)
	}
}

func TestRedisMetadataSharedBudgetAcrossMasters(t *testing.T) {
	a := &metadataScanner{run: func(context.Context, uint64) ([]string, uint64, error) { return []string{"a", "b"}, 1, nil }}
	b := &metadataScanner{run: func(context.Context, uint64) ([]string, uint64, error) { return []string{"a", "c"}, 0, nil }}
	got, err := scanRedisMetadata(context.Background(), []redisKeyScanner{a, b}, "*", 2, "cluster_scan")
	if err != nil || !got.Truncated || got.NodesScanned != 2 || len(got.Names) != 2 || a.calls != 1 || b.calls != 1 {
		t.Fatalf("shared budget=%+v err=%v", got, err)
	}
}
