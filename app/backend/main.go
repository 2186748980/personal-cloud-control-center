package main

import (
	"errors"
	"log"
	"net/http"
	"time"
)

func main() {
	cfg := LoadConfig()
	store, err := OpenStore(cfg)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	col := NewCollector(cfg)
	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           NewServer(cfg, store, col).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("control-center listening on %s", cfg.Addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("http server: %v", err)
	}
}
