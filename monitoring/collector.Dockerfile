FROM otel/opentelemetry-collector-contrib:0.142.0
COPY collector.yaml /etc/otelcol/config.yaml
