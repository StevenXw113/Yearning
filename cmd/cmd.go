package cmd

import (
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"Yearning-go/src/service"
	"flag"
	"fmt"
	"os"
)

// Command 解析并执行 Yearning 子命令。
func Command() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}
	fmt.Println(LOGO)

	config := "conf.toml"
	port := "8000"

	switch os.Args[1] {
	case "install":
		parseConfig(os.Args[2:], &config)
		model.DBNew(config)
		if err := service.Migrate(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "migrate":
		parseConfig(os.Args[2:], &config)
		model.DBNew(config)
		service.DelCol()
		service.MargeRuleGroup()
	case "recover-member":
		fs := newFlagSet("recover-member")
		fs.StringVar(&config, "c", "conf.toml", "配置文件路径")
		uid := fs.Int64("user-id", 0, "统一 SSO user_id")
		_ = fs.Parse(os.Args[2:])
		model.DBNew(config)
		if err := service.RecoverMember(model.DB(), *uid); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("已记录系统管理员恢复授权")
	case "finalize-members":
		parseConfig(os.Args[2:], &config)
		model.DBNew(config)
		if err := service.FinalizeMembers(model.DB()); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("旧登录表已清理")
	case "run":
		fs := newFlagSet("run")
		fs.StringVar(&config, "config", "conf.toml", "配置文件路径")
		fs.StringVar(&config, "c", "conf.toml", "配置文件路径")
		fs.StringVar(&port, "port", "8000", "Yearning启动端口")
		fs.StringVar(&port, "p", "8000", "Yearning启动端口")
		_ = fs.Parse(os.Args[2:])
		model.DBNew(config)
		service.StartYearning(port)
	case "version", "-v", "-version", "--version":
		fmt.Printf("Yearning %s %s\n", vars.Version, vars.Kind)
	default:
		usage()
		os.Exit(1)
	}
}

// parseConfig 解析只需要配置文件路径的子命令（-c 与 --config 等价）
func parseConfig(args []string, config *string) {
	fs := newFlagSet("config")
	fs.StringVar(config, "config", "conf.toml", "配置文件路径")
	fs.StringVar(config, "c", "conf.toml", "配置文件路径")
	_ = fs.Parse(args)
}

// newFlagSet 用法与错误都写到 stdout，避免和日志流的顺序错乱
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	fs.SetOutput(os.Stdout)
	return fs
}

func usage() {
	fmt.Println(LOGO)
	fmt.Println("Yearning Mysql数据审核平台")
	fmt.Printf("版本: %s %s\n\n", vars.Version, vars.Kind)
	fmt.Println("用法:")
	fmt.Println("  Yearning install      [-c conf.toml]             安装及数据初始化")
	fmt.Println("  Yearning migrate      [-c conf.toml]             破坏性版本升级修复")
	fmt.Println("  Yearning recover-member -user-id ID [-c conf.toml]  恢复已验证成员的管理员权限")
	fmt.Println("  Yearning finalize-members [-c conf.toml]         验证接管后清理旧登录表")
	fmt.Println("  Yearning run          [-c conf.toml] [-p 8000]   启动")
	fmt.Println("  Yearning version                                 显示版本")
}
