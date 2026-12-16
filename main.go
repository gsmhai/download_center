package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"download_center/internal/config"
	"download_center/internal/server"
	"download_center/internal/store"
	"download_center/web"
)

func main() {
	cfg := config.Load()

	st, err := store.New(cfg.DataDir, cfg.FilesDir, cfg.AdminUser, cfg.AdminPass, cfg.MaxTrafficLogs)
	if err != nil {
		log.Fatalf("初始化存储失败: %v", err)
	}

	if st.InitPassword != "" {
		log.Printf("============================================================")
		log.Printf("首次启动已自动生成管理员密码（请登录后尽快修改）：")
		log.Printf("  账号: %s", cfg.AdminUser)
		log.Printf("  密码: %s", st.InitPassword)
		log.Printf("============================================================")
	}

	staticFS, err := web.StaticFS()
	if err != nil {
		log.Fatalf("加载内嵌前端资源失败: %v", err)
	}

	srv := server.New(cfg, st, staticFS)
	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		// WriteTimeout is intentionally 0 so large file downloads over slow links are never cut off.
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("download_center 已启动，监听 %s（域名：%s）", cfg.ListenAddr, cfg.Domain)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Printf("收到退出信号 %v，正在优雅停止服务...", sig)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(ctx)
	case err := <-errCh:
		log.Fatalf("HTTP 服务异常退出: %v", err)
	}
}
