package api

import "testing"

func TestReadCommandFamiliesRequireSubcommandValidation(t *testing.T) {
	for _, name := range []string{"MEMORY", "SLOWLOG", "LATENCY", "XINFO", "OBJECT", "UNKNOWN"} {
		if RedisIsReadCommand(name) {
			t.Errorf("bare family %s grants read access", name)
		}
	}
	for _, args := range [][]string{{"MEMORY", "PURGE"}, {"MEMORY", "DOCTOR"}, {"SLOWLOG", "RESET"}, {"LATENCY", "RESET"}, {"GET", "a", "b"}} {
		if RedisIsReadCommandArgs(args) {
			t.Errorf("unsafe read accepted: %q", args)
		}
	}
	for _, args := range [][]string{{"GET", "a"}, {"MEMORY", "USAGE", "a"}, {"SLOWLOG", "GET", "10"}} {
		if !RedisIsReadCommandArgs(args) {
			t.Errorf("read rejected: %q", args)
		}
	}
}
