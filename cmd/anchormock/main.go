// Command anchormock runs a mock Stellar anchor: a disposable server that
// implements SEP-1, SEP-10, SEP-12 and SEP-24 and whose behaviour — including
// injected failures — is driven by a swappable scenario.
package main

import (
	"flag"
	"log"
	"net/http"

	"github.com/anchormock/server/internal/config"
	"github.com/anchormock/server/internal/server"
)

func main() {
	scenarioPath := flag.String("scenarios", "", "path to a YAML scenario file (optional; built-in scenarios are used when omitted)")
	flag.Parse()

	cfg, err := config.Load(*scenarioPath)
	if err != nil {
		log.Fatalf("anchormock: loading config: %v", err)
	}

	srv, err := server.New(cfg)
	if err != nil {
		log.Fatalf("anchormock: %v", err)
	}

	log.Printf("anchormock listening on %s", cfg.ListenAddr)
	log.Printf("  base URL:       %s", cfg.BaseURL)
	log.Printf("  signing key:    %s", srv.SigningKP.Address())
	log.Printf("  active scenario: %s", cfg.ActiveScenario)
	log.Printf("  stellar.toml:   %s/.well-known/stellar.toml", cfg.BaseURL)

	if err := http.ListenAndServe(cfg.ListenAddr, srv.Handler); err != nil {
		log.Fatalf("anchormock: server stopped: %v", err)
	}
}
