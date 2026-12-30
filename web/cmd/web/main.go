// Command web serves the Vue build and the same-origin Yearning API over HTTPS.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"Yearning-go/web/internal/server"
)

func main() {
	path := flag.String("config", "web.toml", "web TOML configuration")
	initCert := flag.Bool("init-cert", false, "initialize a missing IP certificate using HTTPS.SelfSignedYears and exit")
	validate := flag.Bool("validate", false, "check configuration, TLS and static build without binding")
	check := flag.Bool("check", false, "verify the running HTTPS frontend and exit")
	flag.Parse()
	c, err := server.Load(*path)
	if err != nil {
		log.Fatal(err)
	}
	if *initCert && (*validate || *check) || *validate && *check {
		log.Fatal("use only one of -init-cert, -validate or -check")
	}
	if *initCert {
		if err := server.InitCertificate(c); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *validate {
		if err := server.Validate(c); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *check {
		if err := server.Check(c); err != nil {
			log.Fatal(err)
		}
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := server.Run(ctx, c); err != nil {
		log.Fatal(err)
	}
}
