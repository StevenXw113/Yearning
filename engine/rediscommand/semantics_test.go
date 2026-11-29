package rediscommand

import (
	"reflect"
	"testing"
)

func TestValidateRejectsUnknownAndAdministrativeSubcommands(t *testing.T) {
	for _, line := range []string{"MEMORY PURGE", "MEMORY DOCTOR", "SLOWLOG RESET", "LATENCY RESET", "MEMORY mystery", "JSON.SET k $ {}", "GET k extra", "SET k v BOGUS"} {
		t.Run(line, func(t *testing.T) {
			if _, _, err := Validate(line); err == nil {
				t.Fatalf("unsafe or unsupported command accepted: %s", line)
			}
		})
	}
	for _, line := range []string{"MEMORY USAGE k", "OBJECT ENCODING k", "SLOWLOG GET 10", "LATENCY LATEST", "GET k", "SET k v EX 60"} {
		if _, _, err := Validate(line); err != nil {
			t.Errorf("supported command %q: %v", line, err)
		}
	}
}

func TestParseDBNeverFallsBack(t *testing.T) {
	for input, want := range map[string]int{"db0": 0, "db15": 15, " DB2 ": 2} {
		got, err := ParseDB(input)
		if err != nil || got != want {
			t.Errorf("ParseDB(%q)=%d,%v want %d", input, got, err, want)
		}
	}
	for _, input := range []string{"5", "0", "15", "", "db", "db-1", "-1", "+1", "db+1", "xx", "1.2", "db1x", "9223372036854775808"} {
		if _, err := ParseDB(input); err == nil {
			t.Errorf("ParseDB(%q) must fail", input)
		}
	}
}

func TestParseReportsAllSourceAndDestinationKeys(t *testing.T) {
	cases := []struct {
		line               string
		src, dst, affected []string
	}{
		{"COPY source target REPLACE", []string{"source"}, []string{"target"}, []string{"target"}},
		{"ZRANGESTORE target source 0 9", []string{"source"}, []string{"target"}, []string{"target"}},
		{"ZUNIONSTORE target 2 source1 source2 WEIGHTS 2 3 AGGREGATE MAX", []string{"source1", "source2"}, []string{"target"}, []string{"target"}},
		{"BITOP AND target source1 source2", []string{"source1", "source2"}, []string{"target"}, []string{"target"}},
		{"PFMERGE target source1 source2", []string{"source1", "source2"}, []string{"target"}, []string{"target"}},
		{"LMOVE source target LEFT RIGHT", []string{"source"}, []string{"source", "target"}, []string{"source", "target"}},
		{"MEMORY USAGE secret SAMPLES 5", []string{"secret"}, nil, nil},
		{"OBJECT ENCODING secret", []string{"secret"}, nil, nil},
		{"XINFO STREAM secret", []string{"secret"}, nil, nil},
		{"XREAD COUNT 10 STREAMS a b 0 0", []string{"a", "b"}, nil, nil},
		{"MSET \"\" a k b", nil, []string{"", "k"}, []string{"", "k"}},
	}
	for _, tc := range cases {
		t.Run(tc.line, func(t *testing.T) {
			c, err := Parse(tc.line)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(c.SourceKeys, tc.src) || !reflect.DeepEqual(c.DestinationKeys, tc.dst) || !reflect.DeepEqual(c.AffectedKeys, tc.affected) {
				t.Fatalf("keys: src=%q dst=%q affected=%q", c.SourceKeys, c.DestinationKeys, c.AffectedKeys)
			}
		})
	}
}

func TestStrictOptionsAndUnsupportedCombinationWrites(t *testing.T) {
	for _, line := range []string{
		"SET k v EX 1 PX 2", "SET k v EXAT 1 KEEPTTL", "SET k v EX 1 EX 2", "SET k v NX XX", "SET k v EX 0", "SET k v EX 1 extra",
		"GETEX k EX -1", "EXPIRE k 1 NX GT", "EXPIRE k 1 GT LT", "EXPIRE k 1 XX XX", "COPY a b DB 1", "RENAME a b extra",
		"ZADD k NX GT 1 m", "ZADD k INCR 1 a 2 b", "ZADD k NaN m", "ZADD k CH", "BITOP NOT dst a b", "BITOP mystery dst a",
		"ZUNIONSTORE dst 2 a", "ZUNIONSTORE dst 1 a WEIGHTS 1 2", "ZDIFFSTORE dst 1 a AGGREGATE SUM", "ZRANGESTORE dst src 0 1 WITHSCORES",
		"SCAN 0 MATCH x MATCH y", "SCAN 0 COUNT 0", "SCAN -1", "SSCAN k 0 TYPE hash", "HSCAN k 0 mystery", "XREAD BLOCK 0 STREAMS k 0",
		"XREAD STREAMS a b 0", "SINTERCARD 2 a", "ZRANGE k 0 -1 LIMIT 0 10", "ZRANGE k 0 1 BYSCORE BYLEX", "ZRANGEBYLEX k - + WITHSCORES",
		"SORT k STORE dst", "BITFIELD k SET i8 0 1", "GEORADIUS k 1 2 10 km STORE dst", "XGROUP CREATE k g 0", "LMPOP 1 k LEFT", "MOVE k 1", "RESTORE k 0 bytes",
	} {
		if _, _, err := Validate(line); err == nil {
			t.Errorf("invalid command accepted: %s", line)
		}
	}
	for _, line := range []string{"SET NX EX EX 1", "SET k PX KEEPTTL", "SET k v NX GET EX 1", "GETEX k PERSIST", "EXPIRE k 5 XX GT", "ZRANGE k -inf +inf BYSCORE LIMIT 0 10 WITHSCORES", "ZADD k XX GT CH 1 a 2 b", "HSET k NX XX"} {
		if _, _, err := Validate(line); err != nil {
			t.Errorf("valid command %q: %v", line, err)
		}
	}
}
