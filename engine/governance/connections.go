package governance

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"engine/sqlpool"
	"fmt"
	"net"
	"sync"
	"time"
)

type Connections struct {
	shared   *Shared
	mu       sync.Mutex
	config   Config
	active   int
	groups   map[string]int
	open     map[*connection]struct{}
	rejected uint64
}

func NewConnections(c Config) *Connections {
	return &Connections{config: c, groups: map[string]int{}, open: map[*connection]struct{}{}}
}

var Sockets = NewConnections(Defaults())

// Configure must run before listeners or background jobs start.
func Configure(c Config) { Default = New(c); Sockets = NewConnections(c) }

type connection struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *connection) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}

func (b *Connections) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return b.Dial(ctx, network, address, (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext)
}

func (b *Connections) Dial(ctx context.Context, network, address string, dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	group := Endpoint(address)
	if mapped := b.config.Groups[group]; mapped != "" {
		group = mapped
	}
	b.mu.Lock()
	pressure := b.active >= b.config.Connections || b.groups[group] >= b.config.GroupConnections
	b.mu.Unlock()
	if pressure {
		sqlpool.TrimIdle()
	}
	b.mu.Lock()
	if b.active >= b.config.Connections || b.groups[group] >= b.config.GroupConnections {
		b.rejected++
		b.mu.Unlock()
		return nil, ErrBusy
	}
	b.active++
	b.groups[group]++
	b.mu.Unlock()
	release := func() { b.mu.Lock(); b.active--; decrement(b.groups, group); b.mu.Unlock() }
	if b.shared != nil {
		sharedRelease, err := b.shared.socket(ctx, group)
		if err != nil {
			release()
			sqlpool.TrimIdle()
			return nil, err
		}
		localRelease := release
		release = func() { sharedRelease(); localRelease() }
	}
	c, err := dial(ctx, network, address)
	if err != nil {
		release()
		return nil, err
	}
	wrapped := &connection{Conn: c}
	wrapped.release = func() { b.mu.Lock(); delete(b.open, wrapped); b.mu.Unlock(); release() }
	b.mu.Lock()
	b.open[wrapped] = struct{}{}
	b.mu.Unlock()
	return wrapped, nil
}

// CloseAll runs after listeners and workers have drained during normal shutdown.
func (b *Connections) CloseAll() {
	b.mu.Lock()
	open := make([]*connection, 0, len(b.open))
	for c := range b.open {
		open = append(open, c)
	}
	b.mu.Unlock()
	var closing sync.WaitGroup
	for _, c := range open {
		closing.Go(func() { _ = c.Close() })
	}
	closing.Wait()
}

func (b *Connections) Render() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	render := fmt.Sprintf("engine_source_connections %d\nengine_source_connections_limit %d\nengine_source_group_connections_limit %d\nengine_source_connections_rejected_total %d\n", b.active, b.config.Connections, b.config.GroupConnections, b.rejected)
	for group, count := range b.groups {
		id := fmt.Sprintf("%x", sha256.Sum256([]byte(group)))
		render += fmt.Sprintf("engine_source_group_connections{group_id=%q} %d\n", id[:16], count)
	}
	return render
}

// DialTLS preserves go-redis TLS when a custom dialer replaces its default.
func (b *Connections) DialTLS(ctx context.Context, network, address string, config *tls.Config) (net.Conn, error) {
	raw, err := b.DialContext(ctx, network, address)
	if err != nil || config == nil {
		return raw, err
	}
	c := config.Clone()
	if c.ServerName == "" {
		c.ServerName, _, _ = net.SplitHostPort(address)
	}
	conn := tls.Client(raw, c)
	if err = conn.HandshakeContext(ctx); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}
