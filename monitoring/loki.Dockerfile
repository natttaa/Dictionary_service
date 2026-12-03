FROM grafana/loki:3.5.7
COPY loki.yaml /etc/loki/local-config.yaml
