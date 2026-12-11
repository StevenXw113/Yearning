package api

import "engine/rediscommand"

// RedisIsReadCommand classifies simple names only. Validate full arguments before I/O.
func RedisIsReadCommand(name string) bool {
	return rediscommand.Classify(name) == rediscommand.KindQuery
}

func RedisIsReadCommandArgs(args []string) bool { return rediscommand.IsReadCommand(args...) }
