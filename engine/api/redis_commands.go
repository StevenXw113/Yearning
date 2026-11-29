package api

import "engine/rediscommand"

// RedisReadCommands is a compatibility snapshot, not an authorization table.
// Subcommand families require RedisIsReadCommandArgs.
var RedisReadCommands = func() map[string]struct{} {
	out := map[string]struct{}{}
	for _, name := range rediscommand.ReadCommandNames() {
		out[name] = struct{}{}
	}
	return out
}()

// RedisIsReadCommand classifies simple names only. Validate full arguments before I/O.
func RedisIsReadCommand(name string) bool {
	return rediscommand.Classify(name) == rediscommand.KindQuery
}

func RedisIsReadCommandArgs(args []string) bool { return rediscommand.IsReadCommand(args...) }
