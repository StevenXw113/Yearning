package server

import (
	"context"
	"encoding/json"
	"engine/api"
	"engine/governance"
	"engine/internal/datasource"
	"engine/internal/sourceconn"
	"engine/rediscommand"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Source owns metadata access and bounded, checked value previews.
func (e *Engine) Source(ctx context.Context, req *api.SourceRequest) *api.SourceReply {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if req == nil || req.Source == nil {
		return &api.SourceReply{Error: "数据源为空"}
	}
	class := governance.Review
	if req.Operation == api.SourcePreview {
		class = governance.Read
	}
	ctx, release, err := governance.Default.Acquire(ctx, req.Source, req.Actor, class)
	if err != nil {
		return &api.SourceReply{Error: err.Error()}
	}
	defer release()
	if class == governance.Review {
		started := time.Now()
		defer func() { governance.Default.ObserveExecution(class, time.Since(started)) }()
	}
	if req.Operation != api.SourcePreview {
		return datasource.Source(ctx, req)
	}
	fail := func(err error) *api.SourceReply { return &api.SourceReply{Error: err.Error()} }
	if req.Actor == "" || req.RuleSet == nil || req.Inspect.Tab != "preview" {
		return fail(fmt.Errorf("预览缺少操作者、规则或预览类型"))
	}
	inspection := *req
	inspection.Operation = api.SourceInspect
	rep := datasource.Source(ctx, &inspection)
	if !rep.Ok {
		return rep
	}
	detail := rep.Detail
	if detail == nil || detail.Command == "" {
		return fail(fmt.Errorf("该引擎不支持值预览"))
	}
	read, err := e.Read(ctx, &api.ReadRequest{Version: req.Version, Source: req.Source, Actor: req.Actor, RuleSet: req.RuleSet, SQL: detail.Command, Schema: req.Inspect.Database, Limit: 100})
	if err != nil {
		return fail(err)
	}
	if read == nil || !read.Ok {
		if read == nil {
			return fail(fmt.Errorf("预览未返回结果"))
		}
		return fail(fmt.Errorf("%s", read.Error))
	}
	if len(read.Results) != 1 || read.Results[0] == nil {
		return fail(fmt.Errorf("预览结果数量无效"))
	}
	result := read.Results[0]
	detail.Rows = result.Data
	if detail.Rows == nil {
		detail.Rows = []map[string]any{}
	}
	if read.ScanPage {
		detail.Cursor, detail.More = read.Cursor, read.HasMore
	}
	command := detail.Command
	if strings.HasPrefix(command, "LRANGE ") && len(result.Data) == 50 {
		offset, _ := strconv.ParseUint(req.Inspect.Cursor, 10, 32)
		detail.Cursor = strconv.FormatUint(offset+50, 10)
		detail.More = true
	}
	if strings.HasPrefix(command, "GETRANGE ") {
		db, err := rediscommand.ParseDB(req.Inspect.Database)
		if err != nil {
			return fail(err)
		}
		src := sourceconn.FromAPI(req.Source)
		client, err := src.ConnectRedisContext(ctx, db)
		if err != nil {
			return fail(err)
		}
		defer client.Close()
		length, err := client.StrLen(ctx, req.Inspect.Object).Result()
		if err != nil {
			return fail(fmt.Errorf("预览长度读取失败"))
		}
		offset, _ := strconv.ParseInt(req.Inspect.Cursor, 10, 64)
		detail.More = offset+4096 < length
		if detail.More {
			detail.Cursor = strconv.FormatInt(offset+4096, 10)
		}
	}
	if strings.HasPrefix(command, "XRANGE ") && len(result.Data) == 50 && result.NextCursor != "" {
		detail.Cursor = result.NextCursor
		detail.More = true
	}
	encoded, err := json.Marshal(detail)
	if err != nil || len(encoded) > 256<<10 {
		return fail(fmt.Errorf("预览结果超过显示预算"))
	}
	rep.Audit = read.Audit
	return rep
}
