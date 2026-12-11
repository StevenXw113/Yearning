package main

import (
	"context"
	"encoding/json"
	"engine/governance"
	"flag"
	"log"
	"os"
	"time"
)

func main() {
	id := flag.String("resolve", "", "核对后释放的精确 reservation ID；空则只读列出")
	evidence := flag.String("evidence", "", "实例停止、源端会话、目标/临时表及审计核对证据")
	stopped := flag.Bool("owner-stopped", false, "已确认该 reservation 的实例停止且源端没有遗留会话")
	flag.Parse()
	c, err := governance.Load(os.Getenv("ENGINE_RESOURCE_CONFIG"))
	if err != nil {
		log.Fatal(err)
	}
	dsn := os.Getenv("ENGINE_GOVERNANCE_DSN")
	if dsn == "" {
		dsn = os.Getenv("ENGINE_OSC_DSN")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	s, err := governance.OpenShared(ctx, dsn, c)
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	if *id != "" {
		if !*stopped {
			log.Fatal("必须先停止原 owner 并核对源端会话；无法确认则保留占用")
		}
		if err = s.Resolve(ctx, *id, *evidence); err != nil {
			log.Fatal(err)
		}
	}
	leases, err := s.Snapshot(ctx)
	if err != nil {
		log.Fatal(err)
	}
	if err = json.NewEncoder(os.Stdout).Encode(leases); err != nil {
		log.Fatal(err)
	}
}
