package main

import (
    "context"
    "fmt"
    "log/slog"
    "net/http"
    "os"
    "os/signal"
    "syscall"
    "time"

    "ecommerce/internal/config"
    "ecommerce/internal/httpserver"
    "github.com/jackc/pgx/v5/pgxpool"
)

func main() {
    cfg, err := config.Load()
    if err != nil {
        slog.Error("failed to load config", slog.Any("err", err))
        os.Exit(1)
    }

    logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel()}))
    slog.SetDefault(logger)

    var db *pgxpool.Pool
    if cfg.DBDSN != "" {
        pool, err := pgxpool.New(context.Background(), cfg.DBDSN)
        if err != nil {
            logger.Error("failed to init db pool", slog.Any("err", err))
            os.Exit(1)
        }
        
        // التحقق من اتصال قاعدة البيانات
        if err := pool.Ping(context.Background()); err != nil {
            logger.Error("failed to connect to database", slog.Any("err", err))
            os.Exit(1)
        }
        
        db = pool
        logger.Info("database connection established")
    }

    r := httpserver.BuildRouter(cfg, db)

    srv := &http.Server{
        Addr:              fmt.Sprintf(":%d", cfg.APIPort),
        Handler:           r,
        ReadTimeout:       10 * time.Second,
        ReadHeaderTimeout: 10 * time.Second,
        WriteTimeout:      20 * time.Second,
        IdleTimeout:       60 * time.Second,
    }

    // قناة للإشارة بانتهاء العمليات
    done := make(chan bool, 1)
    quit := make(chan os.Signal, 1)
    signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

    go func() {
        <-quit
        logger.Info("shutting down server gracefully...")
        
        ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
        defer cancel()
        
        if err := srv.Shutdown(ctx); err != nil {
            logger.Error("graceful shutdown failed", slog.Any("err", err))
        } else {
            logger.Info("server stopped gracefully")
        }
        
        if db != nil {
            db.Close()
            logger.Info("database connections closed")
        }
        
        done <- true
    }()

    logger.Info("api server starting", slog.Int("port", cfg.APIPort), slog.String("env", cfg.Env))
    if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
        logger.Error("server error", slog.Any("err", err))
        os.Exit(1)
    }

    <-done
    logger.Info("application shutdown completed")
}
