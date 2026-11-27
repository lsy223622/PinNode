package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) > 1 {
		if err := runMaintenance(os.Args[1:], os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	config, err := LoadConfig()
	if err != nil {
		log.Fatal(err)
	}
	if !strings.HasPrefix(config.DatabasePath, "file:") && config.DatabasePath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(config.DatabasePath), 0o700); err != nil {
			log.Fatalf("创建数据库目录: %v", err)
		}
	}
	store, err := OpenStore(config.DatabasePath)
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()
	service := NewService(config, store, NewTailscaleClient(config), log.Default())
	if err := service.validateStoredCredentials(); err != nil {
		log.Fatalf("启动凭据完整性检查失败: %v", err)
	}
	httpServer := &http.Server{
		Addr:              config.ListenAddr,
		Handler:           service.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		// The admin SSE endpoints are long-lived; their own heartbeat and
		// request context provide the liveness boundary.
		WriteTimeout:   0,
		IdleTimeout:    60 * time.Second,
		MaxHeaderBytes: 32 << 10,
	}

	ctx, stopSignal := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignal()
	var backgroundWG sync.WaitGroup
	backgroundWG.Add(1)
	go func() {
		defer backgroundWG.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				service.ReapOnce(ctx, time.Now())
			case <-ctx.Done():
				return
			}
		}
	}()

	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	service.logger.Infof("server", "PinNode server listening on %s", config.ListenAddr)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		stopSignal()
		<-shutdownDone
		backgroundWG.Wait()
		log.Fatal(err)
	}
	stopSignal()
	<-shutdownDone
	backgroundWG.Wait()
}
