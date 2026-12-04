package personal

import (
	"fmt"
	"os"
	"testing"
	"time"

	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"

	"github.com/cookieY/sqlx"
	mysql "github.com/go-sql-driver/mysql"
)

// 脱敏字段的匹配必须与大小写、前后空格无关：配置写成 Phone / Email 也要生效。
func TestExcludeFieldContextIgnoresCase(t *testing.T) {
	m := &MultiSQLRunner{InsulateWordList: factory.MapOn(lowerList([]string{" Phone ", "EMAIL"}))}
	cases := map[string]bool{
		"phone":    true,
		"PHONE":    true,
		"Phone":    true,
		"email":    true,
		"EMAIL":    true,
		"id":       false,
		"phone_no": false,
	}
	for field, want := range cases {
		if got := m.excludeFieldContext(field); got != want {
			t.Errorf("excludeFieldContext(%q) = %v，期望 %v", field, got, want)
		}
	}
}

// 真实库端到端：配置脱敏策略后整行值均隐藏，避免别名、表达式和视图绕过。
//
//	YEARING_TEST_DSN='demo:Demo_123456@tcp(10.10.10.30:3306)/demo?charset=utf8mb4&parseTime=true' \
//	  go test ./src/handler/personal/ -run TestRunMasksEveryType -v
func TestRunMasksEveryType(t *testing.T) {
	dsn := os.Getenv("YEARING_TEST_DSN")
	if dsn == "" {
		t.Skip("未设置 YEARING_TEST_DSN，跳过真实库脱敏验证")
	}
	i18n.MakeBuild(i18n.CN)
	masked := i18n.DefaultLang.Load(i18n.INFO_SENSITIVE_FIELD)
	if masked == "" {
		t.Fatal("脱敏占位文案为空，i18n 未初始化")
	}

	db, err := sqlx.Connect("mysql", dsn)
	if err != nil {
		t.Fatalf("连接测试库失败: %v", err)
	}
	defer db.Close()

	config, err := mysql.ParseDSN(dsn)
	if err != nil || !factory.IsValidIdentifier(config.DBName) {
		t.Fatal("真实库脱敏测试需要在 DSN 中指定有效的测试 database")
	}
	schema := config.DBName
	table := fmt.Sprintf("mask_types_%x", time.Now().UnixNano())
	qualified := "`" + factory.EscapeIdentifier(schema) + "`.`" + table + "`"
	if _, err := db.Exec("CREATE TABLE " + qualified + " (id BIGINT PRIMARY KEY, email VARCHAR(128), amount DOUBLE, nothing DOUBLE NULL)"); err != nil {
		t.Fatal("无法创建真实库脱敏测试表")
	}
	if _, err := db.Exec("INSERT INTO "+qualified+" (id,email,amount,nothing) VALUES (?,?,?,?)", 1, "type-canary@example.test", 1.5, nil); err != nil {
		t.Fatal("无法写入真实库脱敏测试数据")
	}
	t.Logf("保留真实脱敏测试表：%s.%s", schema, table)

	// amount 是 float64、nothing 是 NULL、email 是字符串：三种不同类型都必须脱敏。
	// 使用独立真实表，避免依赖其他测试或部署环境预置的 demo.users。
	runner := &MultiSQLRunner{
		SQL:              "SELECT id, email, amount, nothing FROM `" + table + "` LIMIT 1",
		InsulateWordList: factory.MapOn(lowerList([]string{"Email", "AMOUNT", "nothing"})),
	}
	got, err := runner.Run(db, schema, 0)
	if err != nil {
		t.Fatalf("执行查询失败: %v", err)
	}
	if len(got.Data) == 0 {
		t.Fatal("独立真实库脱敏测试表没有返回数据")
	}
	row := got.Data[0]
	for _, f := range []string{"email", "amount", "nothing"} {
		if v, ok := row[f]; !ok || v != masked {
			t.Errorf("字段 %s 未被脱敏: %#v", f, row[f])
		}
	}
	if v := row["id"]; v != masked {
		t.Error("无法证明来源的返回列未按脱敏策略隐藏")
	}
	t.Logf("脱敏结果: %#v", row)
}
