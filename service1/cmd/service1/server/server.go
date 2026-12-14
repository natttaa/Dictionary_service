package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"service1/cmd/service1/config"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Server представляет основной сервер приложения
type Server struct {
	config      *config.Config
	httpClient  *http.Client
	httpServer  *http.Server
	Logger      *slog.Logger
	metrics     *requestMetrics
	otelMetrics *otelMetrics
}

// NewServer создает новый экземпляр сервера
func NewServer(config *config.Config) *Server {
	// Настраиваем логгер на основе конфигурации
	logger := config.SetupLogger()

	s := &Server{
		config: config,
		httpClient: &http.Client{
			Timeout:   config.Timeout,
			Transport: otelhttp.NewTransport(http.DefaultTransport),
		},
		Logger:      logger,
		metrics:     newRequestMetrics(),
		otelMetrics: newOtelMetrics(),
	}
	s.metrics.probe = func(ctx context.Context) bool {
		return s.probeDictionary(ctx, "/api/v1/health")
	}
	return s
}

func (s *Server) SetLogger(logger *slog.Logger) { s.Logger = logger }

func (s *Server) probeDictionary(ctx context.Context, path string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.config.DictionaryServiceURL+path, nil)
	if err != nil {
		return false
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// Start запускает HTTP сервер
func (s *Server) Start() error {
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

	// Создаём HTTP сервер
	s.httpServer = &http.Server{
		Addr:         addr,
		Handler:      tracedHandler(s.loggerMiddleware(mux)),
		ReadTimeout:  10 * time.Second,  // Таймаут на чтение запроса
		WriteTimeout: 30 * time.Second,  // Таймаут на запись ответа
		IdleTimeout:  120 * time.Second, // Таймаут для keep-alive соединений
	}

	s.Logger.Info("Запуск сервера",
		slog.String("addr", addr),
		slog.String("dictionary_service", s.config.DictionaryServiceURL),
		slog.String("log_level", s.config.LogLevel),
		slog.Duration("timeout", s.config.Timeout),
	)

	// Запускаем сервер
	return s.httpServer.ListenAndServe()
}

// Stop останавливает HTTP сервер gracefully
func (s *Server) Stop(ctx context.Context) error {
	s.Logger.Info("Остановка HTTP сервера...")

	if err := s.httpServer.Shutdown(ctx); err != nil {
		s.Logger.Error("Ошибка при остановке HTTP сервера",
			slog.Any("err", err))
		return err
	}

	s.Logger.Info("HTTP сервер остановлен")
	return nil
}

// loggerMiddleware middleware для логирования всех входящих запросов
func (s *Server) loggerMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		// Логируем входящий запрос
		requestLogger(r.Context(), s.Logger).InfoContext(r.Context(), "Входящий запрос",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.String("remote_addr", r.RemoteAddr),
		)

		// Создаём responseWriter с захватом статуса для логирования
		rw := &responseWriter{w, http.StatusOK}
		next.ServeHTTP(rw, r)
		if r.URL.Path != "/metrics" {
			s.metrics.observe(r.Method, r.URL.Path, rw.status, time.Since(start))
			s.otelMetrics.observeHTTP(r.Context(), r.Method, metricRoute(r.URL.Path), rw.status, time.Since(start))
		}

		// Логируем завершение запроса
		requestLogger(r.Context(), s.Logger).InfoContext(r.Context(), "Запрос обработан",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rw.status),
			slog.Duration("duration", time.Since(start)),
		)
	})
}

// responseWriter обёртка для захвата HTTP статуса
type responseWriter struct {
	http.ResponseWriter
	status int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.status = code
	rw.ResponseWriter.WriteHeader(code)
}

func handleLiveness(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleReadiness(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if !s.probeDictionary(ctx, "/readyz") {
		requestLogger(ctx, s.Logger).WarnContext(ctx, "Словарный сервис не готов")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}
