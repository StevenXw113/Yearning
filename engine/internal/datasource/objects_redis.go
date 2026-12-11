package datasource

import (
	"context"
	model "engine/internal/sourceconn"
	"engine/rediscommand"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

func (redisEngine) ObjectTabs() []string { return []string{"key", "preview"} }

func (e redisEngine) InspectObject(ctx context.Context, src *model.CoreDataSource, r ObjectRequest) (*ObjectDetail, error) {
	if err := objectSupported(e, r); err != nil {
		return nil, err
	}
	db, err := rediscommand.ParseDB(r.Database)
	if err != nil {
		return nil, err
	}
	client, err := src.ConnectRedisContext(ctx, db)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	typ, err := client.Type(ctx, r.Object).Result()
	if err != nil {
		return nil, err
	}
	if typ == "none" {
		return nil, errors.New("键不存在或已过期")
	}
	if r.Tab == "preview" {
		cursor := r.Cursor
		if cursor == "" {
			cursor = "0"
		}
		if typ != "stream" {
			if _, err := strconv.ParseUint(cursor, 10, 64); err != nil {
				return nil, errors.New("预览游标无效")
			}
		}
		key := rediscommand.Quote(r.Object)
		var command string
		switch typ {
		case "string":
			offset, err := strconv.ParseInt(cursor, 10, 32)
			if err != nil || offset > 2147479551 {
				return nil, errors.New("字符串预览偏移超出范围")
			}
			command = fmt.Sprintf("GETRANGE %s %d %d", key, offset, offset+4095)
		case "hash":
			command = "HSCAN " + key + " " + cursor + " COUNT 50"
		case "set":
			command = "SSCAN " + key + " " + cursor + " COUNT 50"
		case "zset":
			command = "ZSCAN " + key + " " + cursor + " COUNT 50"
		case "list":
			offset, err := strconv.ParseInt(cursor, 10, 32)
			if err != nil || offset > 2147483597 {
				return nil, errors.New("列表预览偏移超出范围")
			}
			command = fmt.Sprintf("LRANGE %s %d %d", key, offset, offset+49)
		case "stream":
			start := "-"
			if cursor != "0" {
				if !redisStreamCursor.MatchString(cursor) {
					return nil, errors.New("流预览游标无效")
				}
				start = "(" + cursor
			}
			command = "XRANGE " + key + " " + start + " + COUNT 50"
		default:
			return nil, errors.New("该键类型暂不支持预览")
		}
		return &ObjectDetail{Rows: []map[string]any{}, Command: command}, nil
	}
	row := map[string]any{"key": r.Object, "type": typ}
	ttl, err := client.TTL(ctx, r.Object).Result()
	if err != nil {
		return nil, err
	}
	seconds := int64(ttl / time.Second)
	if ttl < 0 {
		seconds = int64(ttl)
	}
	row["ttl_seconds"] = seconds
	var length int64
	switch typ {
	case "string":
		length, err = client.StrLen(ctx, r.Object).Result()
	case "hash":
		length, err = client.HLen(ctx, r.Object).Result()
	case "list":
		length, err = client.LLen(ctx, r.Object).Result()
	case "set":
		length, err = client.SCard(ctx, r.Object).Result()
	case "zset":
		length, err = client.ZCard(ctx, r.Object).Result()
	case "stream":
		length, err = client.XLen(ctx, r.Object).Result()
	}
	if err != nil {
		return nil, err
	}
	row["length"] = length
	return &ObjectDetail{Rows: []map[string]any{row}}, nil
}

var redisStreamCursor = regexp.MustCompile(`^\d+-\d+$`)
