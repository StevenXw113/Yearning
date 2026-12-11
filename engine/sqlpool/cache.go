package sqlpool

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"
)

const maxExecPools = 64
const execPoolIdleTTL = 5 * time.Minute

type execPoolEntry struct {
	db       *sql.DB
	ready    chan struct{}
	err      error
	refs     int
	lastUsed time.Time
}

type execPoolCache struct {
	sync.Mutex
	entries map[string]*execPoolEntry
}

// pooledDB is one request's lease. Closing it releases the lease, not an active
// database connection owned by another request. Only idle entries are evicted.
type pooledDB struct {
	*sql.DB
	once  sync.Once
	cache *execPoolCache
	entry *execPoolEntry
}

func (p *pooledDB) Close() error {
	p.once.Do(func() {
		p.cache.Lock()
		p.entry.refs--
		p.entry.lastUsed = time.Now()
		p.cache.Unlock()
	})
	return nil
}

var execPools = execPoolCache{entries: make(map[string]*execPoolEntry)}

func (c *execPoolCache) acquire(ctx context.Context, key string, open func() (*sql.DB, error)) (*pooledDB, error) {
	c.Lock()
	if entry := c.entries[key]; entry != nil {
		entry.refs++
		c.Unlock()
		select {
		case <-entry.ready:
		case <-ctx.Done():
			c.Lock()
			entry.refs--
			c.Unlock()
			return nil, ctx.Err()
		}
		if entry.err != nil {
			return nil, entry.err
		}
		return &pooledDB{DB: entry.db, cache: c, entry: entry}, nil
	}
	var expired []*sql.DB
	now := time.Now()
	var oldestKey string
	var oldest *execPoolEntry
	for k, entry := range c.entries {
		if entry.refs != 0 {
			continue
		}
		if now.Sub(entry.lastUsed) >= execPoolIdleTTL {
			delete(c.entries, k)
			expired = append(expired, entry.db)
		} else if oldest == nil || entry.lastUsed.Before(oldest.lastUsed) {
			oldestKey, oldest = k, entry
		}
	}
	if len(c.entries) >= maxExecPools && oldest != nil {
		delete(c.entries, oldestKey)
		expired = append(expired, oldest.db)
	}
	if len(c.entries) >= maxExecPools {
		c.Unlock()
		for _, old := range expired {
			old.Close()
		}
		return nil, errors.New("数据源连接池已满，请稍后重试")
	}
	// Reserve before opening: concurrent PostgreSQL handshakes must also obey
	// the cache bound, not only pools that have finished opening.
	entry := &execPoolEntry{refs: 1, lastUsed: now, ready: make(chan struct{})}
	c.entries[key] = entry
	c.Unlock()
	for _, old := range expired {
		old.Close()
	}
	db, err := open()
	if err == nil {
		db.SetConnMaxIdleTime(time.Minute)
		db.SetConnMaxLifetime(3 * time.Minute)
		// Requests can hold a query session while acquiring an observer session.
		// Physical dialing is bounded globally; a pool-local wait can deadlock.
		db.SetMaxOpenConns(0)
		db.SetMaxIdleConns(1)
	} else if db != nil {
		db.Close()
	}
	c.Lock()
	entry.db, entry.err = db, err
	if err != nil {
		delete(c.entries, key)
	}
	close(entry.ready)
	c.Unlock()
	if err != nil {
		return nil, err
	}
	return &pooledDB{DB: db, cache: c, entry: entry}, nil
}

// Lease releases a request reference; only the cache owns the underlying pool.
type Lease = pooledDB

func Acquire(ctx context.Context, key string, open func() (*sql.DB, error)) (*Lease, error) {
	return execPools.acquire(ctx, key, open)
}

// TrimIdle reclaims unused credentials and sockets before new connections are
// refused. Active leases remain valid throughout configuration rotation.
func TrimIdle() {
	execPools.Lock()
	var idle []*sql.DB
	for key, entry := range execPools.entries {
		if entry.refs == 0 {
			delete(execPools.entries, key)
			idle = append(idle, entry.db)
		}
	}
	execPools.Unlock()
	for _, db := range idle {
		db.Close()
	}
}

func Count() int { execPools.Lock(); defer execPools.Unlock(); return len(execPools.entries) }

// Reap removes expired idle pools; active borrowers are never evicted.
func Reap() {
	execPools.Lock()
	var idle []*sql.DB
	now := time.Now()
	for key, entry := range execPools.entries {
		if entry.refs == 0 && now.Sub(entry.lastUsed) >= execPoolIdleTTL {
			delete(execPools.entries, key)
			idle = append(idle, entry.db)
		}
	}
	execPools.Unlock()
	for _, db := range idle {
		db.Close()
	}
}

func Maintain(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			TrimIdle()
			return
		case <-ticker.C:
			Reap()
		}
	}
}

func Render() string {
	execPools.Lock()
	defer execPools.Unlock()
	var open, inUse, idle, waitCount int64
	var wait time.Duration
	for _, e := range execPools.entries {
		if e.db == nil {
			continue
		}
		s := e.db.Stats()
		open += int64(s.OpenConnections)
		inUse += int64(s.InUse)
		idle += int64(s.Idle)
		waitCount += s.WaitCount
		wait += s.WaitDuration
	}
	return fmt.Sprintf("engine_source_pools %d\nengine_source_pool_open %d\nengine_source_pool_in_use %d\nengine_source_pool_idle %d\nengine_source_pool_wait_count %d\nengine_source_pool_wait_seconds %f\n", len(execPools.entries), open, inUse, idle, waitCount, wait.Seconds())
}
