package common

import (
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
)

// Highlight 返回补全建议。各引擎的取法已收敛到 lib/dbengine。
func Highlight(s *model.CoreDataSource, isField string, dbName string) []map[string]string {
	return dbengine.For(s.DBType).Highlight(s, isField == "true", dbName)
}

func SuccessPayload(payload interface{}) Resp {
	return Resp{
		Payload: payload,
		Code:    1200,
	}
}

func SuccessPayLoadToMessage(text string) Resp {
	return Resp{
		Text: text,
		Code: 1200,
	}
}
