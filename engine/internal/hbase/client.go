package hbase

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"engine/api"
	"engine/governance"
	wire "engine/internal/hbasethrift"

	"github.com/apache/thrift/lib/go/thrift"
)

var errNamespace = errors.New("HBase 命名空间不在数据源范围内")
var errGateway = errors.New("HBase Thrift2 请求失败，请核对网关、访问权限及协议配置")
var errBudget = errors.New("HBase 返回超过查询预算，请缩小范围或投影")

// The generated reader allocates lists before reading the elements. Bound both
// individual collections and the aggregate wire bytes for the entire request.
type boundedProtocol struct{ thrift.TProtocol }

func (p boundedProtocol) ReadListBegin(ctx context.Context) (thrift.TType, int, error) {
	t, n, err := p.TProtocol.ReadListBegin(ctx)
	if n < 0 || n > maxCells {
		return t, 0, errBudget
	}
	return t, n, err
}

func withGateway[T any](parent context.Context, c *api.HBaseConnectionConfig, run func(context.Context, wire.Gateway) (T, error)) (T, error) {
	return withTransport(parent, c, func(ctx context.Context, t thrift.TTransport, p thrift.TProtocol) (T, error) {
		return run(ctx, wire.NewGatewayClientProtocol(t, p, p))
	})
}

func withTransport[T any](parent context.Context, c *api.HBaseConnectionConfig, run func(context.Context, thrift.TTransport, thrift.TProtocol) (T, error)) (T, error) {
	if c.Access == "admin" {
		var zero T
		return zero, errGateway
	}
	return withSocket(parent, c, func(ctx context.Context, conn net.Conn) (T, error) {
		transport := thrift.NewStreamTransport(io.LimitReader(conn, 8<<20), conn)
		protocol := boundedProtocol{thrift.NewTBinaryProtocolConf(transport, &thrift.TConfiguration{MaxMessageSize: 1 << 20, TBinaryStrictRead: thrift.BoolPtr(true)})}
		return run(ctx, transport, protocol)
	})
}

func withSocket[T any](parent context.Context, c *api.HBaseConnectionConfig, run func(context.Context, net.Conn) (T, error)) (T, error) {
	var zero T
	endpoint := net.JoinHostPort(c.Address, strconv.Itoa(c.Port))
	if c.AuthMode == "kerberos" {
		if os.Getenv("ENGINE_HBASE_PRODUCTION_ENABLED") != "true" || c.Transport != "mtls" {
			return zero, errors.New("HBase 生产网关未启用")
		}
	} else if os.Getenv("ENGINE_HBASE_TEST_ENABLED") != "true" {
		return zero, errors.New("HBase 测试网关未启用")
	}
	var profile *secureProfile
	if c.Transport == "mtls" {
		var err error
		profile, err = loadProfile(endpoint, c)
		if err != nil {
			return zero, err
		}
	} else {
		dml, ddl := os.Getenv("ENGINE_HBASE_DML_GATEWAY"), os.Getenv("ENGINE_HBASE_DDL_GATEWAY")
		if (endpoint == dml) != (c.Access == "dml") || (endpoint == ddl) != (c.Access == "ddl") {
			return zero, errors.New("HBase 网关未启用或与数据源用途不符")
		}
	}
	timeout := 10 * time.Second
	if c.Access == "admin" {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	conn, err := governance.Sockets.DialContext(ctx, "tcp", endpoint)
	if err != nil {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		if errors.Is(err, governance.ErrBusy) {
			return zero, governance.ErrBusy
		}
		return zero, errGateway
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if conn.SetDeadline(deadline) != nil {
		return zero, errGateway
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	socket := conn
	if profile != nil {
		socket, err = profile.connect(ctx, conn, c)
		if err != nil {
			return zero, err
		}
	}
	result, err := run(ctx, socket)
	if ctx.Err() != nil {
		return zero, ctx.Err()
	}
	return result, err
}

func Tables(ctx context.Context, c *api.HBaseConnectionConfig, ns string) ([]string, error) {
	if ns != c.Namespace {
		return nil, errNamespace
	}
	return withGateway(ctx, c, func(ctx context.Context, g wire.Gateway) ([]string, error) {
		return visibleTables(ctx, g, ns)
	})
}

func visibleTables(ctx context.Context, g wire.Gateway, ns string) ([]string, error) {
	names, err := g.GetTableNamesByNamespace(ctx, ns)
	if err != nil {
		return nil, errGateway
	}
	if len(names) > 500 {
		return nil, errBudget
	}
	result := make([]string, 0, len(names))
	for _, n := range names {
		if n == nil || string(n.Ns) != ns || !api.ValidHBaseTable(string(n.Qualifier)) {
			return nil, errGateway
		}
		result = append(result, string(n.Qualifier))
	}
	return result, nil
}

func describe(ctx context.Context, g wire.Gateway, ns, table string) ([]*wire.TFamily, error) {
	d, err := g.GetTableDescriptor(ctx, &wire.TTableName{Ns: []byte(ns), Qualifier: []byte(table)})
	if err != nil {
		return nil, errors.New("HBase 表结构不可用，请核对描述符访问权限；只读查询不依赖表结构")
	}
	if d == nil || d.TableName == nil || string(d.TableName.Ns) != ns || string(d.TableName.Qualifier) != table || len(d.Columns) == 0 {
		return nil, errGateway
	}
	for _, col := range d.Columns {
		if col == nil || !familyName.Match(col.Name) {
			return nil, errGateway
		}
	}
	return d.Columns, nil
}

func Families(ctx context.Context, c *api.HBaseConnectionConfig, ns, table string) ([]*wire.TFamily, error) {
	if ns != c.Namespace || !api.ValidHBaseTable(table) {
		return nil, errNamespace
	}
	return withGateway(ctx, c, func(ctx context.Context, g wire.Gateway) ([]*wire.TFamily, error) { return describe(ctx, g, ns, table) })
}
