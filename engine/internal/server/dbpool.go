package server

import (
	"crypto/sha256"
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

func (c *execPoolCache) acquire(key string, open func() (*sql.DB, error)) (*pooledDB, error) {
	c.Lock()
	if entry := c.entries[key]; entry != nil {
		entry.refs++
		c.Unlock()
		<-entry.ready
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
		db.SetMaxOpenConns(20)
		db.SetMaxIdleConns(5)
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

func execPool(driver, dsn string) (*pooledDB, error) {
	key := fmt.Sprintf("%s|%x", driver, sha256.Sum256([]byte(dsn)))
	return execPools.acquire(key, func() (*sql.DB, error) {
		db, err := sql.Open(driver, dsn)
		if err != nil {
			return nil, errors.New("打开数据库失败")
		}
		return db, nil
	})
}
