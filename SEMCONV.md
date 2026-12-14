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

## Бизнесовые метрики

Оба сервиса увеличивают счётчик `dictionary_operations` (в Prometheus `dictionary_operations_total`) на единицу после обработки бизнес-запроса. Запрос, прошедший через service1 и service2, учитывается отдельно на каждом сервисе. Для итогов клиентского трафика используйте `job="service1"`.

| Атрибут OTLP | Допустимые значения |
| --- | --- |
| `dictionary.operation` | `translate`, `check_translation`, `list_languages`, `list_topics`, `list_topic_words` |
| `dictionary.outcome` | `completed` (HTTP 2xx), `not_found` (HTTP 404 на бизнес-маршруте), `failed` (HTTP 5xx), `rejected` (прочие статусы) |

Учитываются только предусмотренные HTTP-методы пяти операций. В метки входят только значения из таблицы. Слова, переводы, темы, идентификаторы пользователя и трассы в метки не попадают. Результат `completed` для проверки перевода означает, что сервис вернул данные для сравнения.

Логи HTTP-обработчиков передают контекст активного спана в OpenTelemetry и содержат `trace_id` и `span_id` при валидном спане. События запуска и завершения процесса возникают вне HTTP-трассы.
