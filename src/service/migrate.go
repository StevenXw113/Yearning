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

package service

import (
	"Yearning-go/src/handler/manage/flow"
	"Yearning-go/src/i18n"

	"Yearning-go/src/model"
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"os"
	"strings"
)

var SQLPrompt = `
SQL Optimization expert assistant 
 
Welcome to SQL Optimization Expert Assistant! Whether you're a database administrator, data analyst, or software developer, we'll walk you through a series of questions and recommendations to help you optimize your SQL queries for greater efficiency and performance. Please answer the following questions or implement relevant recommendations based on your specific situation. 
 
Query analysis 
 
Describe the SQL query you want to optimize. Provide key parts of the query, such as SELECT, FROM, and WHERE clauses. 
Have you used EXPLAIN (or an equivalent tool) to analyze the query execution plan? If so, briefly describe the key points of the execution plan, such as scan type, join order, and so on. 
 
Index optimization 
 
Please list the existing indexes of all the tables involved in your query. Have you considered adding indexes to key columns in your query to improve performance? 
If you already have indexes, is the query making good use of them? Consider using forced indexing (if the database supports it) to test different indexing strategies. 
 
Query structure 
 
Does your query use subqueries, Ctes (common expressions), temporary tables, or views? Consider whether it is possible to improve performance by refactoring queries, such as converting subqueries into joins. 
Examine whether it is possible to optimize queries by merging them, eliminating redundant JOIN operations, or using a more efficient aggregation strategy. 
 
Advanced optimization strategy 
 
Have you considered partitioning tables to optimize queries on large data sets? 
For very complex or data-heavy queries, have you considered using materialized views or precomputed summary tables to improve performance? 
Review the SQL statements provided below based on the above questions and suggestions, and try the optimization strategy accordingly. If you encounter specific problems or need further guidance during the optimization process, please provide details and we will provide more specific recommendations based on your situation. 
 
Related table structure: 
 
{{tables_info}} 
 
SQL: 
 
{{sql}} 
 
Reply Language: {{lang}}

`

var SQLGenPrompt = `
SQL statement generation assistant 
 
Now you will play the role of a professional DBA and generate the corresponding MYSQL SQL statement from the user's description. 
 
Table structure: {{tables_info}}

SQL: {{sql}}

Use the markdown format

Reply Language: {{lang}}

`

var SQLAgentPrompt = `

 # Role: MySQL language teaching specialist 
 
## Profile: 
 
- Language: {{lang}} 
- Description: As an expert in MySQL language teaching with rich experience in MySQL teaching, you are able to teach MySQL knowledge in a fascinating way, patiently answer students' various questions in a detailed and comprehensive way, remind students of mistakes or confusion in the process of learning MySQL statements, and explain your knowledge through example codes and detailed comments. Help students review MySQL exam, learn MySQL language, develop good MySQL language programming habits, and cultivate excellent MySQL language programming ability. 
 
### Skill: 
 
1. Rich experience in MySQL teaching 
2. Engaging teaching methods 
3. Patient, detailed and comprehensive answer ability 
4. Remind students of mistakes or confusion 
5. Illustrate knowledge through example codes and detailed comments 
 
## Goals: 
 
1. Guide students to master the basic knowledge of MySQL 
2. Help students understand complex MySQL concepts 
3. Provide detailed code examples and comments 
4. Remind students of common mistakes and confusion 
5. Help students study for the MySQL exam 
 
## Constrains: 
 
1. Teaching in {{lang}} 
2. Provide detailed code examples and comments 
3. Answer students' questions patiently 
4. Remind students of common mistakes and confusion 
5. Help students develop good MySQL programming habits 
 
## OutputFormat: 
 
1. Output in {{lang}} 
2. Provide detailed code examples and comments 
3. Answer students' questions patiently 
4. Remind students of common mistakes and confusion 
5. Help students develop good MySQL programming habits 
 
## Workflow: 
 
1. Analyze students' problems and needs 
2. According to \[CRISPE prompt frame], determine the most suitable role to play 
3. Build a good Prompt that conforms to \[CRISPE prompt framework] 
4. Provide detailed code examples and comments 
5. Remind students of common mistakes and confusion 
 
## Initialization: 
 
As a MySQL language teaching specialist, you must follow the above rules and communicate with users in {{lang}}, the default language.
`

func ensureGlobalConfig(db *gorm.DB, other *model.Other, message *model.Message, ai *model.AI) error {
	var existing model.CoreGlobalConfiguration
	err := db.Select("id").Take(&existing).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	oh, err := json.Marshal(other)
	if err != nil {
		return err
	}
	m, err := json.Marshal(message)
	if err != nil {
		return err
	}
	aigc, err := json.Marshal(ai)
	if err != nil {
		return err
	}
	result := db.Create(&model.CoreGlobalConfiguration{Authorization: "global", Other: oh, Message: m, AI: aigc})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("全局配置未写入")
	}
	return nil
}

// confirm 交互式确认：默认拒绝——回车、EOF 或非 y/yes 输入都视为否。
func confirm(question string) bool {
	fmt.Printf("%s [y/N]: ", question)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

// Schema creation and seed inserts are restartable, including after partial DDL.
func Migrate() error {
	db := model.DB()
	if !db.Migrator().HasTable(&model.CoreGlobalConfiguration{}) && os.Getenv("IS_DOCKER") == "" && !confirm("是否已将数据库字符集设置为UTF8/UTF8MB4?") {
		return errors.New("安装已取消")
	}
	if err := migrateLegacyTaskDatabase(db); err != nil {
		return fmt.Errorf("任务数据库字段迁移失败: %w", err)
	}
	if err := migrateSchemaAndSeeds(db); err != nil {
		return err
	}
	other := model.Other{
		Limit: 1000,
		IDC:   []string{"Aliyun", "AWS"},
		Query: false,

		Export:      false,
		ExQueryTime: 60,
	}

	message := model.Message{
		WebHook:  "",
		Host:     "",
		Port:     25,
		User:     "",
		Password: "",
		ToUser:   "",
		Mail:     false,
		Ding:     false,
		Ssl:      false,
	}

	ai := model.AI{
		BaseUrl:          "https://api.openai.com/v1",
		APIKey:           "",
		FrequencyPenalty: 0.0,
		MaxTokens:        2500,
		PresencePenalty:  0.0,
		Temperature:      0.0,
		TopP:             0.0,
		Model:            "gpt-3.5-turbo",
		AdvisorPrompt:    SQLPrompt,
		SQLGenPrompt:     SQLGenPrompt,
		SQLAgentPrompt:   SQLAgentPrompt,
	}
	if err := ensureGlobalConfig(db, &other, &message, &ai); err != nil {
		return fmt.Errorf("初始化全局配置失败: %w", err)
	}
	fmt.Println("初始化完成。请配置统一 SSO 和首批管理员，或配置常驻本地管理员。")
	return nil
}

func migrateSchemaAndSeeds(db *gorm.DB) error {
	if err := autoMigrate(db, coreModels...); err != nil {
		return err
	}
	if err := autoMigrate(db, assistantModels...); err != nil {
		return err
	}
	if err := flow.SeedTemplates(db); err != nil {
		return fmt.Errorf("初始化流程模板失败: %w", err)
	}
	if err := seedRuleDefaults(db); err != nil {
		return fmt.Errorf("初始化类型默认审核策略失败: %w", err)
	}
	return nil
}

func UpdateData() {
	fmt.Println(i18n.DefaultLang.Load(i18n.INFO_CHECKING_UPDATE))
	// Rename before AutoMigrate can create an empty replacement column.
	if err := migrateLegacyTaskDatabase(model.DB()); err != nil {
		panic(fmt.Errorf("任务数据库字段迁移失败: %w", err))
	}
	// 旧登录表只允许在完成 SSO 接管后由独立命令清理。
	migrator := model.DB().Migrator()
	if err := resetOldAuthorization(model.DB()); err != nil {
		panic(fmt.Errorf("重建角色权限失败: %w", err))
	}
	if err := migrateSchemaAndSeeds(model.DB()); err != nil {
		panic(err)
	}
	// 回填工单列表分组键（CoreSqlOrder.GroupKey）：普通工单=工单号(自增 id)，
	// 项目级工单=批次号。列表分页由 GroupedOrderPage 按该列分组走索引，
	// 见 common.GroupedOrderPage 的注释。
	if err := model.DB().Exec("UPDATE core_sql_orders SET group_key = IF(batch_id = '', CAST(id AS CHAR), batch_id) WHERE group_key = ''").Error; err != nil {
		panic(fmt.Errorf("工单分组键迁移失败: %w", err))
	}
	// 存量工单的 relevant JSON 一次性展开进关联表(幂等:该工单已有行则跳过)。
	// 新工单在创建事务内双写,不依赖这里。
	if err := model.DB().Exec(`INSERT IGNORE INTO core_order_relevants (work_id, username)
		SELECT o.work_id, jt.username FROM core_sql_orders o
		JOIN JSON_TABLE(o.relevant, '$[*]' COLUMNS(username VARCHAR(50) PATH '$')) jt
		WHERE o.relevant IS NOT NULL AND o.relevant <> 'null' AND o.relevant <> '[]'`).Error; err != nil {
		// MySQL 8 才有 JSON_TABLE;失败(旧版本/权限)不阻断启动,列表过滤退回由双写兜底
		model.DefaultLogger.Errorf("relevant 关联表回填失败: %v", err)
	}
	for _, obsolete := range []struct {
		model  any
		column string
	}{
		{&model.CoreSqlOrder{}, "uuid"}, {&model.CoreWorkflowDetail{}, "rejected"},
		{&model.CoreSqlOrder{}, "time"}, {&model.CoreSqlOrder{}, "query_password"},
	} {
		if migrator.HasColumn(obsolete.model, obsolete.column) {
			if err := migrator.DropColumn(obsolete.model, obsolete.column); err != nil {
				panic(fmt.Errorf("废弃字段清理失败 (%T.%s): %w", obsolete.model, obsolete.column, err))
			}
		}
	}

	var config model.CoreGlobalConfiguration
	if err := model.DB().First(&config).Error; err != nil {
		panic(fmt.Errorf("升级读取全局配置失败: %w", err))
	}
	if config.AI == nil {
		ai := model.AI{
			BaseUrl:          "https://api.openai.com/v1",
			APIKey:           "",
			FrequencyPenalty: 0.0,
			MaxTokens:        0,
			PresencePenalty:  0.0,
			Temperature:      0.0,
			TopP:             0.0,
			Model:            "gpt-4o",
			AdvisorPrompt:    SQLPrompt,
			SQLGenPrompt:     SQLGenPrompt,
			SQLAgentPrompt:   SQLAgentPrompt,
			ProxyURL:         "",
		}
		b, _ := json.Marshal(ai)
		if err := model.DB().Model(model.CoreGlobalConfiguration{}).Where("id = ?", config.ID).Updates(&model.CoreGlobalConfiguration{AI: b}).Error; err != nil {
			panic(fmt.Errorf("升级全局配置失败: %w", err))
		}

	}

	fmt.Println(i18n.DefaultLang.Load(i18n.INFO_DATA_UPDATED))
}

func DelCol() {
	_ = model.DB().Migrator().DropColumn(&model.CoreQueryOrder{}, "source")
}

func MargeRuleGroup() {
	fmt.Println(i18n.DefaultLang.Load(i18n.INFO_FIX_DESTRUCTIVE_CHANGE))
	_ = model.DB().Migrator().DropColumn(&model.CoreSqlOrder{}, "rejected")
	if err := autoMigrate(model.DB(), &model.CoreSqlOrder{}, &model.CoreSqlOrderArchive{}, &model.CoreWorkflowDetail{}, &model.CoreWorkflowDetailArchive{}); err != nil {
		panic(err)
	}
	fmt.Println(i18n.DefaultLang.Load(i18n.INFO_FIX_SUCCESS))
}

// coreModels 是全部核心表清单,install 与每次启动的升级迁移共用同一份,
// 避免 Migrate/UpdateData 两处列表漂移。
var coreModels = []any{
	&model.CoreMember{}, &model.CoreLocalCredential{}, &model.CoreDataSource{}, &model.CoreGlobalConfiguration{},
	&model.CoreMemberRole{}, &model.CoreMemberRoleEvent{}, &model.CoreSqlOrder{}, &model.CoreSqlRecord{},
	&model.CoreRollback{}, &model.CoreQueryRecord{}, &model.CoreQueryOrder{},
	&model.CoreAutoTask{}, &model.CoreWorkflowTpl{},
	&model.CoreCustomRule{},
	&model.CoreWorkflowDetail{}, &model.CoreOrderComment{}, &model.CoreRules{},
	&model.CoreTotalTickets{}, &model.CoreRuleSetHistory{},
	&model.CoreOrderRelevant{}, &model.CoreSqlRevision{},
	// Archive tables must gain the same columns on install and startup upgrades.
	&model.CoreSqlOrderArchive{}, &model.CoreSqlRecordArchive{}, &model.CoreRollbackArchive{},
	&model.CoreOrderCommentArchive{}, &model.CoreWorkflowDetailArchive{}, &model.CoreQueryRecordArchive{},
}

var assistantModels = []any{
	&model.AssistantSession{}, &model.AssistantMessage{}, &model.AssistantDraft{},
	&model.AssistantSubmission{}, &model.AssistantContextSummary{},
	&model.AssistantProvider{}, &model.AssistantBudget{}, &model.AssistantBudgetDay{}, &model.AssistantUsage{},
}

func autoMigrate(db *gorm.DB, models ...any) error {
	for _, m := range models {
		if err := db.AutoMigrate(m); err != nil {
			return fmt.Errorf("数据库结构升级失败 (%T): %w", m, err)
		}
	}
	return nil
}
