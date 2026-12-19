// Package governance bounds engine work and physical connections across pools.
package governance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"engine/api"
)

var ErrBusy = errors.New("资源繁忙：并发或连接预算已满")

type Class string

const (
	Read   Class = "read"
	Review Class = "review"
	Change Class = "change"
)

type Config struct {
	Global           int `json:"global"`
	Reads            int `json:"reads"`
	Reviews          int `json:"reviews"`
	Changes          int `json:"changes"`
	PerGroup         int `json:"per_group"`
	PerSource        int `json:"per_source"`
	PerUser          int `json:"per_user"`
	Queue            int `json:"queue"`
	QueuePerUser     int `json:"queue_per_user"`
	WaitMillis       int `json:"wait_millis"`
	Connections      int `json:"connections"`
	GroupConnections int `json:"group_connections"`
	// Endpoints for DNS aliases, proxies and discovered cluster members must
	// map to the same group. Database name and credentials never form a group.
	Groups map[string]string `json:"groups"`
}

func Defaults() Config {
	return Config{Global: 24, Reads: 16, Reviews: 4, Changes: 4, PerGroup: 8, PerSource: 8, PerUser: 2,
		Queue: 64, QueuePerUser: 4, WaitMillis: 2000, Connections: 64, GroupConnections: 16}
}

func Load(path string) (Config, error) {
	c := Defaults()
	if path != "" {
		f, err := os.Open(path)
		if err != nil {
			return c, err
		}
		defer f.Close()
		d := json.NewDecoder(f)
		d.DisallowUnknownFields()
		if err := d.Decode(&c); err != nil {
			return c, err
		}
		if err := d.Decode(&struct{}{}); err != io.EOF {
			return c, errors.New("resource configuration must contain one object")
		}
	}
	for _, n := range []int{c.Global, c.Reads, c.Reviews, c.Changes, c.PerGroup, c.PerSource, c.PerUser, c.Queue, c.QueuePerUser, c.WaitMillis, c.Connections, c.GroupConnections} {
		if n < 1 {
			return c, errors.New("resource limits must be positive")
		}
	}
	if c.PerGroup < 3 || c.Reads+c.Reviews+c.Changes > c.Global || c.GroupConnections > c.Connections {
		return c, errors.New("resource reservations exceed global capacity")
	}
	if c.WaitMillis > 30000 || c.QueuePerUser > c.Queue {
		return c, errors.New("resource wait or user queue exceeds its bound")
	}
	normalized := make(map[string]string, len(c.Groups))
	for endpoint, group := range c.Groups {
		if strings.TrimSpace(group) == "" {
			return c, errors.New("resource group must be nonempty")
		}
		host, p, err := net.SplitHostPort(endpoint)
		port, parseErr := strconv.Atoi(p)
		if err != nil || parseErr != nil || host == "" || port < 1 || port > 65535 {
			return c, errors.New("resource group keys require host:port")
		}
		endpoint = Endpoint(endpoint)
		if existing := normalized[endpoint]; existing != "" && existing != group {
			return c, errors.New("conflicting resource group aliases")
		}
		normalized[endpoint] = group
	}
	c.Groups = normalized
	return c, nil
}

func Endpoint(address string) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(address))
	if err != nil {
		return strings.ToLower(strings.TrimSpace(address))
	}
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
	}
	return net.JoinHostPort(strings.TrimSuffix(strings.ToLower(host), "."), port)
}

func SourceEndpoint(s *api.DataSource) string {
	if s == nil {
		return "missing"
	}
	if s.Connection != nil && s.Connection.HBase != nil {
		p := s.Connection.HBase
		return Endpoint(net.JoinHostPort(p.Address, fmt.Sprint(p.Port)))
	}
	if s.Connection != nil && s.Connection.Postgres != nil {
		p := s.Connection.Postgres
		return Endpoint(net.JoinHostPort(p.Address, fmt.Sprint(p.Port)))
	}
	if s.Connection != nil && s.Connection.Redis != nil {
		p := s.Connection.Redis
		return seedEndpoint(p.Address, p.Port, 6379)
	}
	if s.Connection != nil && s.Connection.MongoDB != nil {
		p := s.Connection.MongoDB
		return seedEndpoint(p.Address, p.Port, 27017)
	}
	return Endpoint(net.JoinHostPort(s.Ip, fmt.Sprint(s.Port)))
}

func seedEndpoint(address string, port, defaultPort int) string {
	if strings.Contains(address, "://") {
		u, err := url.Parse(address)
		if err != nil {
			return "invalid"
		}
		address = u.Host
	}
	if port == 0 {
		port = defaultPort
	}
	seeds := strings.Split(address, ",")
	for i, seed := range seeds {
		seed = strings.TrimSpace(seed)
		if _, _, err := net.SplitHostPort(seed); err != nil {
			seed = net.JoinHostPort(strings.Trim(seed, "[]"), fmt.Sprint(port))
		}
		seeds[i] = Endpoint(seed)
	}
	sort.Strings(seeds)
	return seeds[0]
}

type request struct {
	ctx                  context.Context
	group, source, actor string
	class                Class
	ready                chan struct{}
	granted              bool
}

type Governor struct {
	shared                                         *Shared
	mu                                             sync.Mutex
	config                                         Config
	active                                         int
	classes                                        map[Class]int
	sources, groups, users, changes, changeSources map[string]int
	queue                                          []*request
	rejected, admitted                             uint64
	wait                                           time.Duration
	waitSamples                                    [2048]time.Duration
	waitCount                                      uint64
	runSamples                                     [3][2048]time.Duration
	runCount                                       [3]uint64
}

func New(c Config) *Governor {
	return &Governor{config: c, classes: map[Class]int{}, sources: map[string]int{}, groups: map[string]int{}, users: map[string]int{}, changes: map[string]int{}, changeSources: map[string]int{}}
}

var Default = New(Defaults())

func HandlerLimit() int { return Default.config.Global + Default.config.Queue }

func (g *Governor) group(endpoint string) string {
	if group := g.config.Groups[Endpoint(endpoint)]; group != "" {
		return group
	}
	return Endpoint(endpoint)
}

type heldKey struct{}
type held struct {
	governor *Governor
	group    string
}

// Acquire atomically obtains every applicable limit. The oldest eligible task
// runs first; a blocked source does not block other sources. No slot is held
// while waiting for another slot.
func (g *Governor) Acquire(ctx context.Context, source *api.DataSource, actor string, class Class) (context.Context, func(), error) {
	if class != Read && class != Review && class != Change {
		return ctx, nil, errors.New("invalid admission class")
	}
	group := g.group(SourceEndpoint(source))
	if h, ok := ctx.Value(heldKey{}).(held); ok && h.governor == g && h.group == group {
		return ctx, func() {}, nil
	}
	if source == nil {
		return ctx, nil, errors.New("数据源为空")
	}
	if actor == "" {
		actor = "internal"
	}
	id := source.SourceID
	if id == "" {
		id = group
	}
	r := &request{ctx: ctx, group: group, source: id, actor: actor, class: class, ready: make(chan struct{})}
	start := time.Now()
	g.mu.Lock()
	if err := ctx.Err(); err != nil {
		g.mu.Unlock()
		return ctx, nil, err
	}
	waiting := 0
	for _, q := range g.queue {
		if q.actor == actor {
			waiting++
		}
	}
	if len(g.queue) >= g.config.Queue || waiting >= g.config.QueuePerUser {
		g.rejected++
		g.mu.Unlock()
		return ctx, nil, ErrBusy
	}
	g.queue = append(g.queue, r)
	g.schedule()
	g.mu.Unlock()
	timer := time.NewTimer(time.Duration(g.config.WaitMillis) * time.Millisecond)
	defer timer.Stop()
	var err error
	select {
	case <-r.ready:
	case <-ctx.Done():
		err = ctx.Err()
	case <-timer.C:
		err = ErrBusy
	}
	g.mu.Lock()
	// Cancellation racing a grant must release that grant too.
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		if r.granted {
			g.release(r)
		} else {
			for i, q := range g.queue {
				if q == r {
					g.queue = append(g.queue[:i], g.queue[i+1:]...)
					break
				}
			}
		}
		g.rejected++
		g.schedule()
		g.mu.Unlock()
		return ctx, nil, err
	}
	g.mu.Unlock()
	var once sync.Once
	release := func() { once.Do(func() { g.mu.Lock(); g.release(r); g.schedule(); g.mu.Unlock() }) }
	ctx = context.WithValue(ctx, heldKey{}, held{g, group})
	if g.shared != nil {
		h, err := g.shared.acquire(ctx, r)
		if err != nil {
			g.mu.Lock()
			g.rejected++
			g.mu.Unlock()
			release()
			return ctx, nil, err
		}
		localRelease := release
		var both sync.Once
		release = func() { both.Do(func() { h.release(); localRelease() }) }
		ctx = context.WithValue(ctx, sharedKey{}, h)
	}
	g.mu.Lock()
	g.admitted++
	g.wait += time.Since(start)
	g.waitSamples[g.waitCount%uint64(len(g.waitSamples))] = time.Since(start)
	g.waitCount++
	g.mu.Unlock()
	return ctx, release, nil
}

func (g *Governor) schedule() {
	blocked := map[string]bool{}
	for i := 0; i < len(g.queue); {
		r := g.queue[i]
		limit := map[Class]int{Read: g.config.Reads, Review: g.config.Reviews, Change: g.config.Changes}[r.class]
		// FIFO within each actor prevents one actor from overtaking its own work.
		fits := !blocked[r.actor] && r.ctx.Err() == nil && g.active < g.config.Global && g.classes[r.class] < limit && g.sources[r.source] < g.config.PerSource && g.users[r.actor] < g.config.PerUser && g.groups[r.group] < g.config.PerGroup
		if r.class == Read && g.groups[r.group] >= g.config.PerGroup-2 {
			fits = false
		}
		if r.class == Review && g.groups[r.group] >= g.config.PerGroup-1 {
			fits = false
		}
		if r.class == Change && (g.changes[r.group] > 0 || g.changeSources[r.source] > 0) {
			fits = false
		}
		if !fits {
			blocked[r.actor] = true
			i++
			continue
		}
		g.queue = append(g.queue[:i], g.queue[i+1:]...)
		g.active++
		g.classes[r.class]++
		g.sources[r.source]++
		g.groups[r.group]++
		g.users[r.actor]++
		if r.class == Change {
			g.changes[r.group]++
			g.changeSources[r.source]++
		}
		r.granted = true
		close(r.ready)
	}
}

func decrement[K comparable](m map[K]int, k K) {
	if m[k] <= 1 {
		delete(m, k)
	} else {
		m[k]--
	}
}
func (g *Governor) release(r *request) {
	g.active--
	decrement(g.classes, r.class)
	decrement(g.sources, r.source)
	decrement(g.groups, r.group)
	decrement(g.users, r.actor)
	if r.class == Change {
		decrement(g.changes, r.group)
		decrement(g.changeSources, r.source)
	}
}

func (g *Governor) Render() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	p95, p99 := DurationQuantiles(g.waitSamples[:], g.waitCount)
	render := fmt.Sprintf("engine_admission_active %d\nengine_admission_queued %d\nengine_admission_rejected_total %d\nengine_admission_admitted_total %d\nengine_admission_wait_seconds_sum %f\nengine_admission_wait_seconds{quantile=\"0.95\"} %f\nengine_admission_wait_seconds{quantile=\"0.99\"} %f\nengine_admission_active_read %d\nengine_admission_active_review %d\nengine_admission_active_change %d\n", g.active, len(g.queue), g.rejected, g.admitted, g.wait.Seconds(), p95.Seconds(), p99.Seconds(), g.classes[Read], g.classes[Review], g.classes[Change])
	for i, class := range []Class{Read, Review, Change} {
		p95, p99 := DurationQuantiles(g.runSamples[i][:], g.runCount[i])
		render += fmt.Sprintf("engine_execution_seconds{class=%q,quantile=\"0.95\"} %f\nengine_execution_seconds{class=%q,quantile=\"0.99\"} %f\n", class, p95.Seconds(), class, p99.Seconds())
	}
	return render
}

func (g *Governor) ObserveExecution(class Class, d time.Duration) {
	index := 0
	if class == Review {
		index = 1
	} else if class == Change {
		index = 2
	} else if class != Read {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.runSamples[index][g.runCount[index]%2048] = d
	g.runCount[index]++
}

// DurationQuantiles uses a bounded recent window; replicas must not sum quantiles.
func DurationQuantiles(samples []time.Duration, count uint64) (time.Duration, time.Duration) {
	n := min(int(count), len(samples))
	if n == 0 {
		return 0, 0
	}
	window := append([]time.Duration(nil), samples[:n]...)
	sort.Slice(window, func(i, j int) bool { return window[i] < window[j] })
	return window[(n-1)*95/100], window[(n-1)*99/100]
}

func SharedMetrics() string {
	if Default.shared == nil {
		return "engine_shared_resource_enabled 0\n"
	}
	return "engine_shared_resource_enabled 1\n" + Default.shared.Render()
}
