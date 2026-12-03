package main

import (
	"context"
	"dictionary-service/config"
	"dictionary-service/server"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

type Config struct {
	Port     int    `json:"port"`
	LogLevel string `json:"log_level"`
	Database struct {
		Host     string `json:"host"`
		Port     int    `json:"port"`
		User     string `json:"user"`
		Password string `json:"password"`
		DBName   string `json:"dbname"`
		SSLMode  string `json:"ssl_mode"`
	} `json:"database"`
}

func main() {
	cfg, err := config.LoadConfig("config/service2.json")
	if err != nil {
		log.Fatalf("Ошибка загрузки конфигурации: %v", err)
	}
	shutdown, logger, err := server.InitTelemetry(context.Background(), "service2")
	if err != nil {
		log.Fatalf("Ошибка OpenTelemetry: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := shutdown(ctx); err != nil {
			log.Printf("Ошибка отправки телеметрии: %v", err)
		}
	}()

	s := server.NewServer(cfg)
	if logger != nil {
		s.SetLogger(logger)
	}
	serverErr := make(chan error, 1)
	go func() { serverErr <- s.Start(cfg) }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-stop:
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.Stop(ctx); err != nil {
			log.Printf("Ошибка остановки сервиса: %v", err)
		}
	case err := <-serverErr:
		if err != nil && err != http.ErrServerClosed {
			if logger != nil {
				logger.ErrorContext(context.Background(), "Ошибка запуска сервиса", "error", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = shutdown(ctx)
			cancel()
			log.Fatalf("Ошибка запуска сервиса: %v", err)
		}
	}

}
