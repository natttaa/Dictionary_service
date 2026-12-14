package server

import (
	"context"
	"dictionary-service/config"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v4"
	"github.com/jackc/pgx/v4/pgxpool"
)

// poolIface exposes only the pgxpool methods used by this server.
type poolIface interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Ping(ctx context.Context) error
	Close()
}

// Server представляет основной сервер приложения
type Server struct {
	config      *config.Config
	db          poolIface
	logger      *slog.Logger
	metrics     *requestMetrics
	otelMetrics *otelMetrics
	httpServer  *http.Server
}

// NewServer создает новый экземпляр сервера
func NewServer(cfg *config.Config) *Server {
	logger := cfg.SetupLogger()

	s := &Server{
		config:      cfg,
		logger:      logger,
		metrics:     newRequestMetrics(),
		otelMetrics: newOtelMetrics(),
	}
	s.metrics.probe = func(ctx context.Context) bool {
		return s.db != nil && s.db.Ping(ctx) == nil
	}
	return s
}

func (s *Server) SetLogger(logger *slog.Logger) { s.logger = logger }

// Start запускает HTTP сервер
func (s *Server) Start(cfg *config.Config) error {
	db, err := s.connectToDatabase(cfg)
	if err != nil {
		return fmt.Errorf("ошибка подключения к БД: %w", err)
	}
	s.db = db
	defer s.db.Close()

	mux := http.NewServeMux()

	// Регистрация маршрутов
	mux.HandleFunc("/api/v1/translate", s.handleTranslate)
	mux.HandleFunc("/api/v1/health", s.handleHealth)
	mux.HandleFunc("/api/v1/languages", s.handleLanguages)
	mux.HandleFunc("/api/v1/topics", s.handleTopics)
	mux.HandleFunc("/api/v1/topics/words", s.handleTopicWords)
	mux.HandleFunc("/api/v1/check-translation", s.handleCheckTranslation)
	mux.HandleFunc("GET /healthz", handleLiveness)
	mux.HandleFunc("GET /readyz", s.handleReadiness)
	mux.Handle("/metrics", s.metrics)

	addr := fmt.Sprintf(":%d", s.config.Port)
	s.logger.Info("Запуск сервера",
		slog.String("addr", addr),
		slog.String("log_level", s.config.LogLevel),
		slog.Duration("timeout", s.config.Timeout),
	)

	s.httpServer = &http.Server{Addr: addr, Handler: tracedHandler(s.loggerMiddleware(mux))}
	return s.httpServer.ListenAndServe()
}

func (s *Server) Stop(ctx context.Context) error {
	if s.httpServer == nil {
		return nil
	}
	return s.httpServer.Shutdown(ctx)
}

// connectToDatabase устанавливает подключение к PostgreSQL через pgxpool
func (s *Server) connectToDatabase(cfg *config.Config) (poolIface, error) {
	connString := fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s connect_timeout=%d",
		cfg.Data.Host,
		cfg.Data.Port,
		cfg.Data.User,
		cfg.Data.Password,
		cfg.Data.Dbname,
		cfg.Data.SSL_mode,
		cfg.Data.TimeoutSeconds,
	)

	log.Println("Установка подключения к PostgreSQL...")

	poolCfg, err := pgxpool.ParseConfig(connString)
	if err != nil {
		log.Printf("Ошибка соединения с БД: парсинг конфигурации: %v", err)
		return nil, fmt.Errorf("ошибка парсинга конфигурации БД: %w", err)
	}

	poolCfg.MaxConns = 25
	poolCfg.MinConns = 5
	poolCfg.MaxConnLifetime = 5 * time.Minute

	ctx, cancel := context.WithTimeout(context.Background(), cfg.Data.Timeout)
	defer cancel()

	pool, err := pgxpool.ConnectConfig(ctx, poolCfg)
	if err != nil {
		log.Printf("Ошибка соединения с БД: создание пула: %v", err)
		return nil, fmt.Errorf("ошибка создания пула соединений: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		log.Printf("Ошибка соединения с БД: %v", err)
		pool.Close()
		return nil, fmt.Errorf("БД не отвечает: %w", err)
	}

	log.Println("Подключение к PostgreSQL успешно установлено")
	return pool, nil
}

// statusRecorder оборачивает http.ResponseWriter, чтобы захватить statusCode для лога.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

// loggerMiddleware middleware для логирования всех входящих запросов
func (s *Server) loggerMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r)
		if r.URL.Path != "/metrics" {
			s.metrics.observe(r.Method, r.URL.Path, rec.status, time.Since(start))
			s.otelMetrics.observeHTTP(r.Context(), r.Method, metricRoute(r.URL.Path), rec.status, time.Since(start))
		}

		requestLogger(r.Context(), s.logger).InfoContext(r.Context(), "Запрос обработан",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rec.status),
			slog.Duration("duration", time.Since(start)),
		)
	})
}

func handleLiveness(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleReadiness(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	s.handleHealth(w, r.WithContext(ctx))
}
