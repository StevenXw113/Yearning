package redischeck

import "testing"

func TestUnsafeCommandsBlockedWithAllRulesDisabled(t *testing.T) {
	for _, line := range []string{"MEMORY PURGE", "MEMORY DOCTOR", "SLOWLOG RESET", "LATENCY RESET", "JSON.SET k $ {}", "SET k v BOGUS", "XGROUP CREATE secret g 0", "COPY a b DB 1"} {
		for _, mode := range []Mode{ModeQuery, ModeWrite} {
			_, findings, err := Check(line, Config{Version: RulesVersion, Mode: mode})
			if err == nil && Blocked(findings) == nil {
				t.Errorf("%s: %q escaped safety validation", mode, line)
			}
		}
	}
}

func TestScopeUsesActualSchema(t *testing.T) {
	for _, mode := range []Mode{ModeQuery, ModeWrite} {
		line := "GET k"
		if mode == ModeWrite {
			line = "SET k v"
		}
		cfg := Config{Version: RulesVersion, Mode: mode, DbScope: "1-3"}
		for _, schema := range []string{"db0", "db4", "garbage", ""} {
			_, findings, err := CheckInDB(line, schema, cfg)
			if err == nil && Blocked(findings) == nil {
				t.Errorf("schema %q must fail", schema)
			}
		}
		if _, findings, err := CheckInDB(line, "db2", cfg); err != nil || Blocked(findings) != nil {
			t.Fatalf("authorized schema: %v %v", err, findings)
		}
		if _, findings, err := Check(line, cfg); err == nil && Blocked(findings) == nil {
			t.Fatal("scope must not pass without actual DB")
		}
		cfg.DbScope = "garbage"
		if _, f, e := CheckInDB(line, "db2", cfg); e == nil && Blocked(f) == nil {
			t.Fatal("invalid scope must fail closed")
		}
	}
}

func TestSharedKeyPositionsAndOptionValues(t *testing.T) {
	cfg := Config{Version: RulesVersion, Mode: ModeQuery, KeyPrefix: "app:"}
	for _, line := range []string{"MEMORY USAGE secret", "OBJECT ENCODING secret", "XINFO STREAM secret", "XREAD STREAMS secret 0"} {
		_, f, e := Check(line, cfg)
		if e == nil && Blocked(f) == nil {
			t.Errorf("hidden key bypass: %s", line)
		}
	}
	for _, line := range []string{"MEMORY USAGE app:key", "OBJECT ENCODING app:key", "XINFO STREAM app:key"} {
		_, f, e := Check(line, cfg)
		if e != nil || Blocked(f) != nil {
			t.Errorf("wrong key position for %s: %v %v", line, e, f)
		}
	}
	if _, f, e := Check("SET NX EX EX 60", Config{Version: RulesVersion, CommandSyntax: true}); e != nil || Blocked(f) != nil {
		t.Fatalf("key/value are not options: %v %v", e, f)
	}
}

func TestEmptyKeyCannotBypassAllowedPatterns(t *testing.T) {
	cfg := Config{Version: RulesVersion, KeyPrefix: "tenant:"}
	_, findings, err := CheckInDB(`SET "" value`, "db0", cfg)
	if err == nil && Blocked(findings) == nil {
		t.Fatal("empty Redis key bypassed allowed patterns")
	}
}

func TestRejectedCommandIsNeverClassifiedAsQuery(t *testing.T) {
	for _, line := range []string{"NEWUNKNOWN k", `GET "unterminated`} {
		kind, findings, err := CheckInDB(line, "db0", Config{Version: RulesVersion})
		if (err == nil && Blocked(findings) == nil) || kind == KindQuery {
			t.Fatalf("invalid command %q classified as read: kind=%d findings=%v err=%v", line, kind, findings, err)
		}
	}
}
