package hbase

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"

	"engine/api"
)

// Profiles are provisioned by the engine operator. A source cannot select a
// credential path, override the TLS server name or change the gateway's role.
type secureProfile struct {
	Cluster    string `json:"cluster"`
	Namespace  string `json:"namespace"`
	Access     string `json:"access"`
	Auth       string `json:"auth"`
	CA         string `json:"ca"`
	Cert       string `json:"cert"`
	Key        string `json:"key"`
	MinServers int    `json:"min_servers"`
}

var errProfile = errors.New("HBase 安全网关配置、证书或用途不匹配")

func loadProfile(endpoint string, c *api.HBaseConnectionConfig) (*secureProfile, error) {
	data, err := os.ReadFile(os.Getenv("ENGINE_HBASE_GATEWAYS"))
	var profiles map[string]secureProfile
	if err != nil || !decodeStrict(string(data), &profiles, 1<<20) {
		return nil, errProfile
	}
	p, ok := profiles[endpoint]
	if !ok || p.Access != c.Access || p.Cluster != c.ClusterID || p.Namespace != c.Namespace || p.Auth != c.AuthMode || p.MinServers < 1 || (p.Auth == "kerberos" && p.MinServers < 2) {
		return nil, errProfile
	}
	return &p, nil
}

// The gateway emits a bounded identity frame before accepting Thrift or Admin.
func (p *secureProfile) connect(ctx context.Context, raw net.Conn, c *api.HBaseConnectionConfig) (net.Conn, error) {
	ca, err := os.ReadFile(p.CA)
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(ca) {
		return nil, errProfile
	}
	cert, err := tls.LoadX509KeyPair(p.Cert, p.Key)
	if err != nil {
		return nil, errProfile
	}
	conn := tls.Client(raw, &tls.Config{ServerName: c.Address, RootCAs: roots, Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13})
	if conn.HandshakeContext(ctx) != nil {
		return nil, errProfile
	}
	var hello struct {
		Version     int    `json:"version"`
		Cluster     string `json:"cluster"`
		Namespace   string `json:"namespace"`
		Access      string `json:"access"`
		Auth        string `json:"auth"`
		Servers     int    `json:"servers"`
		Distributed bool   `json:"distributed"`
	}
	if readFrame(conn, &hello) != nil || hello.Version != 1 || hello.Cluster != p.Cluster || hello.Namespace != p.Namespace || hello.Access != p.Access || hello.Auth != p.Auth || hello.Servers < p.MinServers || (p.MinServers > 1 && !hello.Distributed) {
		return nil, errors.New("HBase 网关身份或在线 RegionServer 数量不符合配置")
	}
	return conn, nil
}

const maxFrame = 32 << 10

func readFrame(conn io.Reader, dst any) error {
	var n uint32
	if binary.Read(conn, binary.BigEndian, &n) != nil || n == 0 || n > maxFrame {
		return errGateway
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(conn, data); err != nil || !decodeStrict(string(data), dst, maxFrame) {
		return errGateway
	}
	return nil
}

func writeFrame(conn io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil || len(data) > maxFrame || binary.Write(conn, binary.BigEndian, uint32(len(data))) != nil {
		return errGateway
	}
	if n, err := conn.Write(data); err != nil || n != len(data) {
		return errGateway
	}
	return nil
}
