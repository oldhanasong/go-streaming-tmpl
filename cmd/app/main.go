package main

import (
	"context"
	"github.com/gin-gonic/gin"
	"github.com/oldhanasong/go-streaming-tmpl/internal/config"
	"github.com/oldhanasong/go-streaming-tmpl/internal/server"
	"github.com/oldhanasong/go-streaming-tmpl/internal/server/callback"
	ginmw "github.com/oldhanasong/go-streaming-tmpl/internal/server/middleware/gin"
	ginrouter "github.com/oldhanasong/go-streaming-tmpl/internal/server/router/gin"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
		<-ch
		cancel()
	}()

	logger := slog.Default()

	cfg, err := config.Load()
	if err != nil {
		logger.Warn("load config err", "err", err)
		return
	}

	wg := sync.WaitGroup{}
	wg.Add(1)

	eventHooks := server.EventHooks{}
	eventHooks.RegisterOnStart(callback.OnServerStarted)
	eventHooks.RegisterOnStop(func(ctx context.Context) error {
		defer wg.Done()
		return callback.OnServerStopped(ctx)
	})

	r := ginrouter.PreparedRouter(
		ginmw.HandlerTimeout(10*time.Second),
		gin.Recovery(),
	)

	webServer, err := server.New(server.Config{
		Endpoint:   cfg.Endpoint,
		Router:     r,
		EventHooks: eventHooks,
		Logger:     logger,
	})
	if err != nil {
		logger.Warn("Error starting server", "error", err)
		return
	}

	webServer.Start(ctx)
	defer webServer.Stop()

	select {
	case <-ctx.Done():
		wg.Wait()
	}
}
