# Семантика метрик Dictionary service

Сервисы используют стандартные атрибуты OpenTelemetry `service.name`, `http.request.method`, `http.route`, `http.response.status_code`, `db.system.name` и `db.operation.name`.

Собственные метрики отправляются через OpenTelemetry SDK по OTLP:

| Имя OTLP | Тип | Единица | Смысл |
| --- | --- | --- | --- |
| `dictionary_http_requests` | Counter | запрос | Завершённые HTTP-запросы |
| `dictionary_http_request_duration_seconds` | Histogram | s | Длительность HTTP-запроса |
| `dictionary_sql_queries` | Counter | запрос | Завершённые SQL-операции |
| `dictionary_sql_query_duration_seconds` | Histogram | s | Длительность SQL-операции, включая чтение строк |

Атрибут `dictionary.sql.result_code` принимает `OK`, `NO_ROWS`, `OTHER` или код PostgreSQL SQLSTATE. `OK` означает успешное завершение, `NO_ROWS` — отсутствие строки, `OTHER` — ошибку без SQLSTATE. Этот атрибут относится только к SQL-метрикам и не содержит текст запроса, данные пользователя или параметры SQL.

В Prometheus имена нормализуются при приёме OTLP: к счётчикам добавляется `_total`, а точки в именах атрибутов заменяются подчёркиваниями.
