package hbase

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"engine/api"
	wire "engine/internal/hbasethrift"
)

func Read(ctx context.Context, req *api.ReadRequest) (*api.QueryResult, error) {
	if err := req.Source.ValidateHBase(); err != nil {
		return nil, err
	}
	cfg := req.Source.Connection.HBase
	if cfg.Namespace != req.Schema {
		return nil, errNamespace
	}
	c, err := parse(req.SQL, req.Limit)
	if err != nil {
		return nil, err
	}
	return withGateway(ctx, cfg, func(ctx context.Context, g wire.Gateway) (*api.QueryResult, error) {
		families, err := describe(ctx, g, req.Schema, c.table)
		if err != nil {
			return nil, err
		}
		for _, col := range c.columns {
			found := false
			for _, f := range families {
				if bytes.Equal(col.Family, f.Name) {
					found = true
					break
				}
			}
			if !found {
				return nil, errors.New("HBase 投影包含未知列族")
			}
		}
		name := []byte(req.Schema + ":" + c.table)
		one := int32(1)
		var rows []*wire.TResult_
		if c.row != nil {
			r, err := g.Get(ctx, name, &wire.TGet{Row: c.row, Columns: c.columns, MaxVersions: &one})
			if err != nil || r == nil || r.GetStale() || r.GetPartial() {
				return nil, errGateway
			}
			if len(r.ColumnValues) > 0 {
				rows = []*wire.TResult_{r}
			}
		} else {
			// One-shot RPC: the gateway owns scanner closure; no reusable scanner ID.
			rows, err = g.GetScannerResults(ctx, name, &wire.TScan{StartRow: c.start, StopRow: c.stop, Columns: c.columns, MaxVersions: &one, Limit: &c.limit}, c.limit)
			if err != nil {
				return nil, errGateway
			}
		}
		return render(rows, c, req.Source.InsulateWordList)
	})
}

func render(rows []*wire.TResult_, c command, mask string) (*api.QueryResult, error) {
	if len(rows) > int(c.limit) {
		return nil, errBudget
	}
	result := &api.QueryResult{Data: []map[string]any{}}
	for _, field := range []string{"row_key", "family", "qualifier", "timestamp", "value", "value_encoding"} {
		result.Field = append(result.Field, map[string]any{"title": field, "dataIndex": field, "width": 200, "resizable": true, "ellipsis": true})
	}
	// A generic word list cannot reliably classify opaque RowKeys or binary
	// qualifiers. Mask every binary field if any masking policy is active.
	masked := strings.TrimSpace(mask) != ""
	display := func(b []byte) string {
		if masked {
			return "******"
		}
		return base64.StdEncoding.EncodeToString(b)
	}
	size := 0
	var previous []byte
	for _, r := range rows {
		if r == nil || r.GetStale() || r.GetPartial() || len(r.Row) == 0 || len(r.Row) > 4096 || bytes.Compare(r.Row, previous) <= 0 {
			return nil, errGateway
		}
		if c.row != nil && !bytes.Equal(r.Row, c.row) || c.row == nil && (bytes.Compare(r.Row, c.start) < 0 || bytes.Compare(r.Row, c.stop) >= 0) {
			return nil, errGateway
		}
		previous = r.Row
		seen := map[*wire.TColumn]bool{}
		for _, cell := range r.ColumnValues {
			if cell == nil || cell.Timestamp == nil {
				return nil, errGateway
			}
			var matched *wire.TColumn
			for _, col := range c.columns {
				if bytes.Equal(cell.Family, col.Family) && bytes.Equal(cell.Qualifier, col.Qualifier) {
					matched = col
					break
				}
			}
			if matched == nil || seen[matched] {
				return nil, errGateway
			}
			seen[matched] = true
			if len(result.Data) >= maxCells || len(cell.Value) > maxValue {
				return nil, errBudget
			}
			encoding := "base64"
			if masked {
				encoding = "masked"
			}
			row := map[string]any{"row_key": display(r.Row), "family": string(cell.Family), "qualifier": display(cell.Qualifier), "timestamp": strconv.FormatInt(*cell.Timestamp, 10), "value": display(cell.Value), "value_encoding": encoding}
			raw, _ := json.Marshal(row)
			size += len(raw) + 1
			if size > maxResult {
				return nil, errBudget
			}
			result.Data = append(result.Data, row)
		}
	}
	raw, err := json.Marshal(result)
	if err != nil || len(raw) > maxResult {
		return nil, errBudget
	}
	return result, nil
}
