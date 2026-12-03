package server

import (
	"context"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"sync"
	"time"

	"github.com/jackc/pgx/v4"
)

// queryRow records a query once Scan has completed, including the no-rows case.
func (s *Server) queryRow(ctx context.Context, operation, query string, args ...any) pgx.Row {
	started := time.Now()
	ctx, span := otel.Tracer("dictionary-service/sql").Start(ctx, operation, trace.WithAttributes(attribute.String("db.system.name", "postgresql"), attribute.String("db.operation.name", operation)))
	return &observedRow{
		Row:         s.db.QueryRow(ctx, query, args...),
		metrics:     s.metrics,
		otelMetrics: s.otelMetrics,
		ctx:         ctx,
		span:        span,
		operation:   operation,
		started:     started,
	}
}

type observedRow struct {
	pgx.Row
	metrics     *requestMetrics
	otelMetrics *otelMetrics
	ctx         context.Context
	span        trace.Span
	operation   string
	started     time.Time
}

func (r *observedRow) Scan(dest ...any) error {
	err := r.Row.Scan(dest...)
	r.metrics.observeSQL(r.operation, err, time.Since(r.started))
	r.otelMetrics.observeSQL(r.ctx, r.operation, sqlResultCode(err), time.Since(r.started))
	if err != nil {
		r.span.RecordError(err)
		r.span.SetStatus(codes.Error, err.Error())
	}
	r.span.End()
	return err
}

// queryRows records the complete query, including reading and scanning its rows.
func (s *Server) queryRows(ctx context.Context, operation, query string, args ...any) (pgx.Rows, error) {
	started := time.Now()
	ctx, span := otel.Tracer("dictionary-service/sql").Start(ctx, operation, trace.WithAttributes(attribute.String("db.system.name", "postgresql"), attribute.String("db.operation.name", operation)))
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		s.metrics.observeSQL(operation, err, time.Since(started))
		s.otelMetrics.observeSQL(ctx, operation, sqlResultCode(err), time.Since(started))
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		span.End()
		return nil, err
	}
	return &observedRows{
		Rows:        rows,
		metrics:     s.metrics,
		otelMetrics: s.otelMetrics,
		ctx:         ctx,
		span:        span,
		operation:   operation,
		started:     started,
	}, nil
}

type observedRows struct {
	pgx.Rows
	metrics     *requestMetrics
	otelMetrics *otelMetrics
	ctx         context.Context
	span        trace.Span
	operation   string
	started     time.Time
	firstErr    error
	once        sync.Once
}

func (r *observedRows) Next() bool {
	if r.Rows.Next() {
		return true
	}
	r.finish()
	return false
}

func (r *observedRows) Scan(dest ...any) error {
	err := r.Rows.Scan(dest...)
	if err != nil && r.firstErr == nil {
		r.firstErr = err
	}
	return err
}

func (r *observedRows) Close() {
	r.Rows.Close()
	r.finish()
}

func (r *observedRows) finish() {
	r.once.Do(func() {
		err := r.firstErr
		if err == nil {
			err = r.Rows.Err()
		}
		r.metrics.observeSQL(r.operation, err, time.Since(r.started))
		r.otelMetrics.observeSQL(r.ctx, r.operation, sqlResultCode(err), time.Since(r.started))
		if err != nil {
			r.span.RecordError(err)
			r.span.SetStatus(codes.Error, err.Error())
		}
		r.span.End()
	})
}
