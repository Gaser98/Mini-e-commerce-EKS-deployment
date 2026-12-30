package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"db-design-project/internal/api"
	"db-design-project/internal/config"
	"db-design-project/internal/db"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		logger.Error("invalid_configuration", "error", err)
		os.Exit(1)
	}

	dbConn, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		logger.Error("db_open_failed", "error", err)
		os.Exit(1)
	}
	defer dbConn.Close()

	dbConn.SetMaxOpenConns(cfg.DBMaxOpenConns)
	dbConn.SetMaxIdleConns(cfg.DBMaxIdleConns)
	dbConn.SetConnMaxLifetime(cfg.DBConnMaxLifetime)
	dbConn.SetConnMaxIdleTime(cfg.DBConnMaxIdleTime)

	pingCtx, pingCancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := dbConn.PingContext(pingCtx); err != nil {
		pingCancel()
		logger.Error("db_ping_failed", "error", err)
		os.Exit(1)
	}
	pingCancel()

	if cfg.AutoMigrate {
		migCtx, migCancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := db.RunMigrations(migCtx, dbConn); err != nil {
			migCancel()
			logger.Error("db_migration_failed", "error", err)
			os.Exit(1)
		}
		migCancel()
		logger.Info("db_migrations_applied")
	}

	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(api.RequestLoggerMiddleware(logger))
	router.Use(api.PrometheusMiddleware())
	router.Use(api.CORSMiddleware(cfg.CORSAllowedOrigins))

	router.GET("/metrics", gin.WrapH(promhttp.Handler()))

	store := db.NewStore(dbConn)
	api.RegisterRoutes(router, store, api.RouteOptions{
		JWTSecret: cfg.JWTSecret,
		JWTTTL:    cfg.JWTTTL,
		Logger:    logger,
	})

	router.Static("/static", "./frontend")
	router.GET("/", func(c *gin.Context) {
		c.File("./frontend/index.html")
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("server_starting", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("server_failed", "error", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("shutdown_signal_received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful_shutdown_failed", "error", err)
			os.Exit(1)
		}
		logger.Info("server_stopped_cleanly")
	}
}
