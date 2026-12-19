// Package hbase implements Yearning's bounded read-only Thrift2 profile.
package hbase

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"regexp"
	"strings"

	"engine/api"
	wire "engine/internal/hbasethrift"
)

const maxRows = 100
const maxCells = 1000
const maxValue = 64 << 10
const maxResult = 4 << 20

var badCommand = errors.New("HBase 只接受指定表和列的单行 get 或有界 scan，请检查参数、编码和限制")
var familyName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,126}$`)

type encoded struct {
	Encoding string `json:"encoding"`
	Value    string `json:"value"`
}

func (v *encoded) decode() ([]byte, error) {
	if v == nil || v.Value == "" {
		return nil, badCommand
	}
	var b []byte
	var err error
	switch v.Encoding {
	case "utf8":
		b = []byte(v.Value)
	case "hex":
		b, err = hex.DecodeString(v.Value)
	case "base64":
		b, err = base64.StdEncoding.Strict().DecodeString(v.Value)
		if base64.StdEncoding.EncodeToString(b) != v.Value {
			return nil, badCommand
		}
	default:
		return nil, badCommand
	}
	if err != nil || len(b) == 0 || len(b) > 4096 {
		return nil, badCommand
	}
	return b, nil
}

type input struct {
	Op       string   `json:"op"`
	Table    string   `json:"table"`
	Row      *encoded `json:"row"`
	Prefix   *encoded `json:"prefix"`
	Start    *encoded `json:"start_row"`
	Stop     *encoded `json:"stop_row"`
	Limit    *int32   `json:"limit"`
	Versions *int     `json:"max_versions"`
	Columns  []struct {
		Family    string  `json:"family"`
		Qualifier encoded `json:"qualifier"`
	} `json:"columns"`
}

type command struct {
	table            string
	row, start, stop []byte
	columns          []*wire.TColumn
	limit            int32
}

func parse(text string, platformLimit uint64) (command, error) {
	var in input
	var c command
	if len(text) > 64<<10 || json.Unmarshal([]byte(text), &in, json.RejectUnknownMembers(true)) != nil {
		return c, badCommand
	}
	// Null must not silently turn a forbidden option into an absent option.
	dec := jsontext.NewDecoder(strings.NewReader(text))
	for dec.PeekKind() != 0 {
		t, err := dec.ReadToken()
		if err != nil || t.Kind() == 'n' {
			return c, badCommand
		}
	}
	if !api.ValidHBaseTable(in.Table) || len(in.Columns) == 0 || len(in.Columns) > 16 || in.Versions != nil && *in.Versions != 1 {
		return c, badCommand
	}
	c.table = in.Table
	for _, col := range in.Columns {
		q, err := col.Qualifier.decode()
		if err != nil || !familyName.MatchString(col.Family) {
			return c, badCommand
		}
		for _, prev := range c.columns {
			if string(prev.Family) == col.Family && bytes.Equal(prev.Qualifier, q) {
				return c, badCommand
			}
		}
		c.columns = append(c.columns, &wire.TColumn{Family: []byte(col.Family), Qualifier: q})
	}
	switch in.Op {
	case "get":
		if in.Prefix != nil || in.Start != nil || in.Stop != nil || in.Limit != nil {
			return c, badCommand
		}
		row, err := in.Row.decode()
		if err != nil {
			return c, err
		}
		c.row = row
		c.limit = 1
	case "scan":
		if in.Row != nil {
			return c, badCommand
		}
		c.limit = maxRows
		if in.Limit != nil {
			c.limit = *in.Limit
		}
		if c.limit < 1 || c.limit > maxRows {
			return c, badCommand
		}
		if platformLimit > 0 && platformLimit < uint64(c.limit) {
			c.limit = int32(platformLimit)
		}
		if in.Prefix != nil {
			if in.Start != nil || in.Stop != nil {
				return c, badCommand
			}
			b, err := in.Prefix.decode()
			if err != nil {
				return c, err
			}
			c.start = b
			// Smallest exclusive upper bound, including prefixes ending in ff.
			i := len(b) - 1
			for i >= 0 && b[i] == 255 {
				i--
			}
			if i < 0 {
				return c, badCommand
			}
			c.stop = bytes.Clone(b[:i+1])
			c.stop[i]++
		} else {
			start, e1 := in.Start.decode()
			stop, e2 := in.Stop.decode()
			if e1 != nil || e2 != nil || bytes.Compare(start, stop) >= 0 {
				return c, badCommand
			}
			c.start, c.stop = start, stop
		}
	default:
		return c, badCommand
	}
	return c, nil
}

func Preflight(s *api.DataSource, ns, text string) error {
	if err := s.ValidateHBase(); err != nil {
		return err
	}
	if ns != s.Connection.HBase.Namespace {
		return errNamespace
	}
	_, err := parse(text, 0)
	return err
}
