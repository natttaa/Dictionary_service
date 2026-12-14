package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// InitTelemetry sends all three signals to the local Collector over OTLP/HTTP.
// Without OTEL_EXPORTER_OTLP_ENDPOINT the server keeps its ordinary local logger.
func InitTelemetry(ctx context.Context, serviceName string) (func(context.Context) error, *slog.Logger, error) {
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" {
		return func(context.Context) error { return nil }, nil, nil
	}
	res, err := resource.New(ctx, resource.WithAttributes(attribute.String("service.name", serviceName)))
	if err != nil {
		return nil, nil, err
	}
	traces, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, nil, err
	}
	metrics, err := otlpmetrichttp.New(ctx)
	if err != nil {
		return nil, nil, err
	}
	logs, err := otlploghttp.New(ctx)
	if err != nil {
		return nil, nil, err
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(traces), sdktrace.WithResource(res))
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metrics, sdkmetric.WithInterval(10*time.Second))), sdkmetric.WithResource(res))
	lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewBatchProcessor(logs)), sdklog.WithResource(res))
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	logger := slog.New(otelslog.NewHandler(serviceName, otelslog.WithLoggerProvider(lp)))
	shutdown := func(ctx context.Context) error {
		var first error
		for _, stop := range []func(context.Context) error{mp.Shutdown, lp.Shutdown, tp.Shutdown} {
			if err := stop(ctx); err != nil && first == nil {
				first = err
			}
		}
		return first
	}
	return shutdown, logger, nil
}

type otelMetrics struct {
	operations   metric.Int64Counter
	httpRequests metric.Int64Counter
	httpDuration metric.Float64Histogram
	sqlQueries   metric.Int64Counter
	sqlDuration  metric.Float64Histogram
}

func newOtelMetrics() *otelMetrics {
	m := otel.Meter("dictionary-service")
	httpRequests, _ := m.Int64Counter("dictionary_http_requests", metric.WithDescription("HTTP requests"))
	httpDuration, _ := m.Float64Histogram("dictionary_http_request_duration_seconds", metric.WithUnit("s"))
	sqlQueries, _ := m.Int64Counter("dictionary_sql_queries", metric.WithDescription("SQL queries"))
	sqlDuration, _ := m.Float64Histogram("dictionary_sql_query_duration_seconds", metric.WithUnit("s"))
	operations, _ := m.Int64Counter("dictionary_operations", metric.WithDescription("Completed dictionary operations by outcome"))
	return &otelMetrics{
		operations:   operations,
		httpRequests: httpRequests,
		httpDuration: httpDuration,
		sqlQueries:   sqlQueries,
		sqlDuration:  sqlDuration,
	}
}

func (m *otelMetrics) observeHTTP(ctx context.Context, method, route string, status int, elapsed time.Duration) {
	if m == nil {
		return
	}
	attrs := metric.WithAttributes(attribute.String("http.request.method", method), attribute.String("http.route", route), attribute.Int("http.response.status_code", status))
	m.httpRequests.Add(ctx, 1, attrs)
	m.httpDuration.Record(ctx, elapsed.Seconds(), attrs)
	m.observeOperation(ctx, method, route, status)
}

func (m *otelMetrics) observeSQL(ctx context.Context, operation, code string, elapsed time.Duration) {
	if m == nil {
		return
	}
	attrs := metric.WithAttributes(attribute.String("db.system.name", "postgresql"), attribute.String("db.operation.name", operation), attribute.String("dictionary.sql.result_code", code))
	m.sqlQueries.Add(ctx, 1, attrs)
	m.sqlDuration.Record(ctx, elapsed.Seconds(), attrs)
}

func tracedHandler(next http.Handler) http.Handler {
	return otelhttp.NewHandler(next, "dictionary.http", otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
		return fmt.Sprintf("%s %s", r.Method, r.URL.Path)
	}))
}

func requestLogger(ctx context.Context, logger *slog.Logger) *slog.Logger {
	span := trace.SpanContextFromContext(ctx)
	if span.IsValid() {
		return logger.With("trace_id", span.TraceID().String(), "span_id", span.SpanID().String())
	}
	return logger
}

func (m *otelMetrics) observeOperation(ctx context.Context, method, route string, status int) {
	var operation string
	switch {
	case method == http.MethodPost && route == "/api/v1/translate":
		operation = "translate"
	case method == http.MethodPost && route == "/api/v1/check-translation":
		operation = "check_translation"
	case method == http.MethodPost && route == "/api/v1/topics/words":
		operation = "list_topic_words"
	case method == http.MethodGet && route == "/api/v1/topics":
		operation = "list_topics"
	case method == http.MethodGet && route == "/api/v1/languages":
		operation = "list_languages"
	default:
		return
	}

	outcome := "rejected"
	switch {
	case status >= 500:
		outcome = "failed"
	case status == http.StatusNotFound:
		outcome = "not_found"
	case status >= 200 && status < 300:
		outcome = "completed"
	}
	m.operations.Add(ctx, 1, metric.WithAttributes(
		attribute.String("dictionary.operation", operation),
		attribute.String("dictionary.outcome", outcome),
	))
}
