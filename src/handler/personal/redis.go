package personal

import (
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"context"
	"strconv"
)

func RedisKeyDetail(u *model.CoreDataSource, db int, key string) (map[string]interface{}, error) {
	return dbengine.KeyDetail(context.Background(), u, "db"+strconv.Itoa(db), key)
}
