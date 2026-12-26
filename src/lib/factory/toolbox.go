// Copyright 2019 HenryYee.
//
// Licensed under the AGPL, Version 3.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//    https://www.gnu.org/licenses/agpl-3.0.en.html
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// See the License for the specific language governing permissions and
// limitations under the License.

package factory

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	crand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/cookieY/yee/logger"
	"github.com/vmihailenco/msgpack/v5"
	"math"
	"slices"
	"strconv"
	"time"

	"engine/api"
	"gorm.io/gorm"
)

// RemoveString 从给定字符串切片中删除所有与指定字符串匹配的元素。
func RemoveString(s []string, p string) []string {
	return slices.DeleteFunc(slices.Clone(s), func(item string) bool { return item == p })
}

func Paging(page interface{}, total int) (start int, end int) {
	var i int
	switch v := page.(type) {
	case string:
		i, _ = strconv.Atoi(v)
	case int:
		i = v
	}
	start = i*total - total
	end = total
	return
}

// shortIdAlphabet 去掉了容易看混的字符（0/O、1/l/I），便于口头转述与手工输入。
const shortIdAlphabet = "23456789abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ"

// GenShortId 生成 n 位随机短 ID（56 字符表）。工单号、数据源 ID 这类需要人工转述的标识都用它。
func GenShortId(n int) string {
	b := make([]byte, n)
	if _, err := crand.Read(b); err != nil {
		// 几乎不可能发生；真发生时退回时间戳，保证调用方拿到非空 ID
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	for i, v := range b {
		b[i] = shortIdAlphabet[int(v)%len(shortIdAlphabet)]
	}
	return string(b)
}

// NextSourceId 生成不与既有数据源重复的短 ID：4 位起步，撞多了（或被用尽）自动加长。
// 必须查重——source_id 是权限校验与工单归属的依据，重复会导致跨数据源串数据。
func NextSourceId() string {
	for n := 4; n <= 8; n++ {
		for i := 0; i < 32; i++ {
			id := GenShortId(n)
			var cnt int64
			model.DB().Model(model.CoreDataSource{}).Where("source_id = ?", id).Count(&cnt)
			if cnt == 0 {
				return id
			}
		}
	}
	return GenShortId(16) // 兜底：极端情况下不阻塞建数据源
}

// OrderNo 生成工单编号：直接取工单的自增 id，唯一且便于转述。
// 项目级子工单在项目号后追加序号，形如 123-1、123-2；项目号本身用 seq=0。
func OrderNo(id uint, seq int) string {
	no := strconv.FormatUint(uint64(id), 10)
	if seq > 0 {
		no += "-" + strconv.Itoa(seq)
	}
	return no
}

func TimeDifference(t string) bool {
	if t == "" {
		return false
	}
	dt, _ := time.ParseInLocation("2006-01-02 15:04 ", t, time.Local)
	source := time.Now()
	// 单次读取快照，避免两次读取之间配置被热更新导致判断不一致
	exQueryTime := model.GloOther.Load().ExQueryTime
	if math.Abs(source.Sub(dt).Minutes()) > float64(exQueryTime) && float64(exQueryTime) > 0 {
		return true
	}
	return false
}

func JsonStringify(i interface{}) []byte {
	o, _ := json.Marshal(i)
	return o
}

func ToJson(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func ToMsg(v interface{}) []byte {
	b, err := msgpack.Marshal(v)
	if err != nil {
		logger.DefaultLogger.Error(err)
	}
	return b
}

// CheckDataSourceRuleSet always reads the current binding; a default is not a
// fallback for a missing or invalid custom rule set.
func CheckDataSourceRuleSet(source *model.CoreDataSource) (*model.CoreRules, *engine.AuditRole, error) {
	return LoadDataSourceRuleSet(model.DB(), source)
}

// LoadDataSourceRuleSet lets a binding transaction lock the same row that
// dispatch resolves. No rule state is cached or merged across requests.
func LoadDataSourceRuleSet(db *gorm.DB, source *model.CoreDataSource) (*model.CoreRules, *engine.AuditRole, error) {
	if source == nil || source.RuleId < 0 {
		return nil, nil, errors.New("数据源或规则集编号无效")
	}
	desc, ok := api.EngineByDBType(source.DBType)
	dialect := desc.Kind
	if !ok || dbengine.For(source.DBType).Kind() != dialect {
		return nil, nil, errors.New("不支持的数据源规则方言")
	}
	if source.RuleId == 0 && desc.CustomRulesForChanges {
		readOnly := source.IsQuery == 1
		// HBase purpose is also encoded in the gateway connection. A conflicting
		// read-only flag must not allow a mutation connection to use the default.
		if source.DBType == model.DBTypeHBase {
			readOnly = readOnly && source.Connection != nil && source.Connection.HBase != nil && source.Connection.HBase.Access == ""
		}
		if !readOnly {
			return nil, nil, fmt.Errorf("%s 变更源必须显式绑定自定义规则集", desc.Name)
		}
	}
	if db == nil {
		return nil, nil, errors.New("规则集存储不可用")
	}
	var row model.CoreRules
	var label string
	if source.RuleId == 0 {
		label = fmt.Sprintf("%s 默认规则集", dialect)
		db = db.Where("default_key = ?", dialect)
	} else {
		label = fmt.Sprintf("%s 自定义规则集 #%d", dialect, source.RuleId)
		db = db.Where("id = ?", source.RuleId)
	}
	if err := db.First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, fmt.Errorf("%s 不存在", label)
		}
		return nil, nil, fmt.Errorf("读取%s失败: %w", label, err)
	}
	if source.RuleId == 0 && row.DefaultKey == nil {
		return nil, nil, fmt.Errorf("%s 缺少默认标识", label)
	}
	if source.RuleId > 0 && (row.DefaultKey != nil || row.ID != uint(source.RuleId)) {
		return nil, nil, fmt.Errorf("%s 绑定无效，只能通过编号绑定自定义规则集", label)
	}
	_, role, err := dbengine.ResolveDefinition(source.DBType, &row)
	if err != nil {
		return nil, nil, fmt.Errorf("%s 非法: %w", label, err)
	}
	return &row, engine.AuditRoleFromAPI(role), nil
}
