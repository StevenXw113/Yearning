package db

import (
	"Yearning-go/src/model"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Compare the actual connector addresses rather than the legacy display IP.
// A shared node is enough to conflict, including replica sets and clusters.
func endpoints(s *model.CoreDataSource) []string {
	host, port := s.IP, s.Port
	if c := s.Connection; c != nil {
		switch {
		case c.MongoDB != nil:
			host, port = c.MongoDB.Address, c.MongoDB.Port
			host = strings.TrimPrefix(strings.TrimPrefix(host, "mongodb://"), "mongodb+srv://")
			host, _, _ = strings.Cut(host, "/")
			host, _, _ = strings.Cut(host, "?")
			if port == 0 {
				port = 27017
			}
		case c.Redis != nil:
			host, port = c.Redis.Address, c.Redis.Port
		case c.Postgres != nil:
			host, port = c.Postgres.Address, c.Postgres.Port
		case c.HBase != nil:
			host, port = c.HBase.Address, c.HBase.Port
		default:
			return nil
		}
	}
	var out []string
	for _, h := range strings.Split(host, ",") {
		h = strings.TrimSpace(h)
		p := port
		if name, num, err := net.SplitHostPort(h); err == nil {
			h = name
			p, _ = strconv.Atoi(num)
		}
		h = strings.TrimSuffix(strings.ToLower(strings.Trim(h, "[]")), ".")
		if ip, err := netip.ParseAddr(h); err == nil {
			h = ip.Unmap().String()
			if ip.IsLoopback() {
				h = "localhost"
			}
		} else if strings.ContainsAny(h, "/ @:?#") {
			return nil
		}
		if h == "" || p <= 0 || p > 65535 {
			return nil
		}
		out = append(out, net.JoinHostPort(h, strconv.Itoa(p)))
	}
	slices.Sort(out)
	return slices.Compact(out)
}
func validateTarget(old, next *model.CoreDataSource, u *sourceMutation) error {
	prod := model.ProtectedSource(next)
	targets := endpoints(next)
	if (prod || model.TestChangeExempt(next)) && len(targets) == 0 {
		return errors.New("无法确认连接目标，不能标记为测试或生产源")
	}
	if model.ProtectedSource(old) {
		if !prod || old.DBType != next.DBType {
			return errors.New("生产源不能降级或改用其他引擎")
		}
		if !slices.Equal(endpoints(old), targets) && (old.Password != "" && next.Password == "" || old.KeyFile != "" && !u.tls["key_file"]) {
			return errors.New("生产目标已改变，请重新提供新目标的凭据，不能沿用原连接凭据")
		}
	}
	if len(targets) == 0 {
		return nil
	}
	var rows []model.CoreDataSource
	if err := model.DB().Select("id,ip,port,connection,environment_tag,is_production").Find(&rows).Error; err != nil {
		return errors.New("无法核对数据源环境")
	}
	for i := range rows {
		other := &rows[i]
		if old != nil && old.ID == other.ID || model.ProtectedSource(other) == prod {
			continue
		}
		for _, addr := range endpoints(other) {
			if slices.Contains(targets, addr) {
				return errors.New("生产与非生产源不能复用同一连接目标")
			}
		}
	}
	return nil
}
