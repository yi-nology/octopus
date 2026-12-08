package main

import (
	"flag"
	"log"

	"github.com/yi-nology/octopus-v2/internal/platform/config"
)

func main() {
	path := flag.String("config", "etc/config-local.yaml", "config file")
	flag.Parse()
	if _, err := config.Load(*path); err != nil {
		log.Fatalf("load config: %v", err)
	}
	log.Println("octopus-v2 bootstrap ok")
}