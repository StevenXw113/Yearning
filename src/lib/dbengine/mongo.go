package dbengine

import (
	"errors"

	"Yearning-go/src/model"

	"engine/mongodb"
)

func init() { register(model.DBTypeMongoDB, mongoEngine{}) }

// mongoEngine 是 MongoDB 的引擎实现。
// MongoDB 没有「库→表」的固定结构：库是 database，表是 collection，
// 字段来自文档抽样，索引来自 listIndexes。
type mongoEngine struct{ remoteSource }

func (mongoEngine) Kind() string { return "mongodb" }

func (mongoEngine) DBType() int { return model.DBTypeMongoDB }

func (mongoEngine) Policy() Policy {
	return Policy{
		SupportsDDL:   true,
		DocumentModel: true,
		Retry:         RetryByEvidence,
		Query:         FlavorMongo,
	}
}

// ValidateConnection MongoDB 的地址在 connection 命名空间里，不回退读旧 ip/port。
func (mongoEngine) ValidateConnection(src *model.CoreDataSource) error {
	if src == nil {
		return errors.New("数据源为空")
	}
	return src.Connection.Validate("mongodb")
}

func (mongoEngine) classifyChange(_ *model.CoreDataSource, text string) (Change, error) {
	cmd, err := mongodb.ParseCommand(text)
	if err != nil {
		return Change{}, errors.New("请填写 MongoDB 命令 JSON：" + err.Error())
	}
	kind, err := mongodb.Validate(cmd)
	if err != nil {
		return Change{}, err
	}
	change := Change{Type: kind}
	change.ChangeOperation = cmd[0].Key
	if mongodb.IsAdmin(cmd) {
		change.ChangeCategory = "ADMIN"
	}
	return change, nil
}

func (e mongoEngine) ValidateChange(src *model.CoreDataSource, text string, orderType int) error {
	return validateChangeType(e, src, text, orderType)
}
