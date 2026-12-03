# Словарно-тренировочный сервис

CLI-приложение для изучения иностранных слов с поддержкой китайского, русского и английского языков.

## Архитектура

```
┌─────────────────┐         ┌─────────────────┐         ┌────────────────┐
│   CLI Клиент    │ ──────► │   Сервис-1      │ ──────► │   Сервис-2     │
│   (терминал)    │  HTTP   │   :8081         │  HTTP   │    :8083       │
│                 │ ◄────── │                 │ ◄────── │                │
└─────────────────┘         └─────────────────┘         └───────┬────────┘
                                                                │
                                                                ▼
                                                            ┌─────────────┐
                                                            │ PostgreSQL  │
                                                            └─────────────┘
```
<img width="605" height="388" alt="image" src="https://github.com/user-attachments/assets/6ae48240-c92a-4b0b-98d5-1b68983e7fe9" />




- **Сервис-1 (API Gateway)** — HTTP-сервер, принимает запросы от CLI, валидирует, обращается к Сервису-2
- **Сервис-2 (Dictionary Engine)** — HTTP-сервер, бизнес-логика, работа с БД
- **CLI Клиент** — отдельная программа, отправляет HTTP-запросы к Сервису-1

## Быстрый старт

Для работы нужны Go 1.24+, Docker Compose и доступ к PostgreSQL. Сначала перейдите в корень репозитория `Dictionary_service` — каталог, где находятся `README.md`, `monitoring/`, `service1/` и `service2/`. На Fedora и в PowerShell команды `cd service2` и `cd service1` ниже выполняются **из этого корня**, каждый раз в новом терминале. У каждого сервиса свой `go.mod`.

Перед запуском проверьте в `service2/config/service2.json` параметры `database.host`, `database.port`, `database.user`, `database.password`, `database.dbname` и `database.ssl_mode`. Не публикуйте пароль в README или коммитах. Адрес БД должен быть доступен с компьютера, где работает Сервис-2; для внутреннего адреса может понадобиться VPN.

Чтобы данные появились в Grafana, сначала запустите Docker Compose **из корня `Dictionary_service`**: `docker compose -f monitoring/compose.yaml up --build -d`. Затем выполните шаги ниже. На PowerShell перед каждой командой `go run` для сервисов задайте переменную: `$env:OTEL_EXPORTER_OTLP_ENDPOINT='http://127.0.0.1:4318'`; в примерах ниже показан синтаксис Bash для Fedora.

### 1. Сервис-2 (терминал 1)

```bash
cd service2
OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 go run .
```

Оставьте терминал открытым. Дождитесь сообщений `Подключение к PostgreSQL успешно установлено` и `Запуск сервера` с адресом `:8083`. Если подключение к БД не удалось, сначала проверьте её адрес, учётные данные, доступ по сети и VPN.

### 2. Сервис-1 (терминал 2)

Откройте новый терминал **из корня `Dictionary_service`**:

```bash
cd service1
OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 go run cmd/service1/main.go
```

Оставьте и этот терминал открытым. В журнале должно появиться `Запуск сервера` с адресом `:8081`.

### 3. Проверка через CLI (терминал 3)

Откройте третий терминал **из корня `Dictionary_service`**:

```bash
cd service1
go run cmd/cli/main.go --health
go run cmd/cli/main.go --list-languages
```

В PowerShell строку с `OTEL_EXPORTER_OTLP_ENDPOINT=... go run ...` замените на две команды: установку переменной выше и соответствующую `go run ...`. При успешном запуске проверка выводит `Статус сервиса: healthy` и `Словарный сервис: ok`. Если выводится `unhealthy`, проверьте журнал Сервиса-2 и соединение с PostgreSQL. Для остановки серверов нажмите `Ctrl+C` в первых двух терминалах.

## Мониторинг в Grafana

При запуске с `OTEL_EXPORTER_OTLP_ENDPOINT` оба Go-сервиса отправляют метрики, трассы и структурированные логи через OpenTelemetry SDK по OTLP/HTTP в Collector. Collector направляет метрики в Prometheus, трассы в Tempo, логи в Loki. Grafana подключена ко всем трём источникам. HTTP-запросы между сервисами передают W3C trace context. Лог завершения HTTP-запроса связан с его трассой. Blackbox Exporter по-прежнему проверяет `/api/v1/health` обоих сервисов.

Метрики HTTP включают количество и длительность запросов с атрибутами `http.request.method`, `http.route`, `http.response.status_code`. Метрики SQL включают количество и длительность операций с атрибутами `db.system.name`, `db.operation.name`, `dictionary.sql.result_code`; значения результата — `OK`, `NO_ROWS`, `OTHER` или SQLSTATE. Текст SQL и его параметры в метрики не попадают. Старый `/metrics` остаётся для совместимости, но Prometheus его больше не опрашивает.

1. Запустите Docker. Для Сервиса-2 нужно работающее соединение с PostgreSQL.
2. Из корня `Dictionary_service` (каталог с `monitoring/compose.yaml`) запустите мониторинг:

   ```powershell
   docker compose -f monitoring/compose.yaml up --build -d
   ```

   Убедитесь, что все контейнеры имеют статус `Up`: `docker compose -f monitoring/compose.yaml ps`. Collector доступен локальным сервисам по `http://127.0.0.1:4318`.

3. Из корня `Dictionary_service` в отдельных терминалах запустите оба Go-сервиса с переменной окружения `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318`. На Fedora:

   ```bash
   cd service2
   OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 go run .
   ```

   ```bash
   cd service1
   OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 go run cmd/service1/main.go
   ```

   В PowerShell используйте `$env:OTEL_EXPORTER_OTLP_ENDPOINT='http://127.0.0.1:4318'` перед `go run` в каждом терминале. Эти команды рассчитаны на Docker и Go-сервисы на **одном компьютере**.

4. Откройте Grafana и Prometheus на опубликованных портах:

   ```powershell
   docker compose -f monitoring/compose.yaml port grafana 3000
   docker compose -f monitoring/compose.yaml port prometheus 9093
   ```

   Откройте первый адрес в браузере — это Grafana. При первом запуске войдите с логином `admin` и паролем `admin`, затем смените пароль. Готовый дашборд находится в папке **Dictionary service** под названием **Dictionary services**. В Explore доступны источники Tempo и Loki.
5. Проверьте `/targets` в Prometheus: цели `health` должны быть `UP`. Метрики сервисов приходят через OTLP и потому не отображаются как scrape-цели. Выполните `go run cmd/cli/main.go --health` из каталога `service1`, затем в Prometheus выполните запрос `dictionary_http_requests_total{job="service1"}`. В Grafana Explore выберите Tempo для трасс и Loki для логов.

Prometheus слушает порт `9093` внутри контейнера, а с компьютера доступен на `127.0.0.1:19093`; Grafana доступна на `127.0.0.1:13000`, Collector — на `127.0.0.1:4318`. Если эти порты заняты, измените `published` в `monitoring/compose.yaml` и адрес Collector в переменной окружения сервисов.

Конфигурация Prometheus и файлы Grafana копируются в Docker-образы при сборке. Это устраняет проблемы с доступом к примонтированным файлам на Fedora. После изменения файлов в `monitoring` пересоберите образы командой `docker compose -f monitoring/compose.yaml up --build -d --force-recreate`.

Остановить мониторинг: `docker compose -f monitoring/compose.yaml down`. Данные Grafana, Prometheus, Tempo и Loki хранятся в Docker volumes и сохраняются при обычной остановке. Если сервис недоступен, проверьте его терминал и адреса `localhost:8081`/`localhost:8083`; Blackbox Exporter обращается к ним через `host.docker.internal`.

## Команды CLI

Примеры ниже выполняются из каталога `service1` при запущенных обоих сервисах.

### Флаги

| Флаг | Описание | Пример |
|------|----------|--------|
| `--source` | Язык оригинала | `--source zh` |
| `--target` | Целевой язык | `--target ru` |
| `--word` | Слово для перевода | `--word "<слово из словаря>"` |
| `--topic` | Тема для получения слов | `--topic animals` |
| `--language` | Один язык | `--language ru` |
| `--languages` | Несколько языков (через запятую) | `--languages ru,en,zh` |
| `--check` | Режим проверки | `--check` |
| `--word` | Исходное слово | `--word "искать"` |
| `--translation` | Перевод пользователя | `--translation "zha3o"` |
| `--language` | Язык оригинала (для проверки) | `--language ru` |
| `--list-languages` | Список языков | `--list-languages` |
| `--list-topics` | Список тем | `--list-topics` |

### Примеры

```bash
# Выберите тему из списка и посмотрите слова, которые есть в БД
go run cmd/cli/main.go --list-topics
go run cmd/cli/main.go --topic "<тема из списка>" --languages zh,ru

# Подставьте слово из столбца zh точно так, как оно показано в выводе
go run cmd/cli/main.go --source zh --target ru --word "<слово из столбца zh>"

# Проверка перевода
go run cmd/cli/main.go --check --word "утка" --translation "ya1zi" --language ru

# Перевод
go run cmd/cli/main.go --word "утка" --source ru --target zh

# Слова по теме на одном языке (тема обязательно на русском)
go run cmd/cli/main.go --topic животные --languages ru

# Слова по теме на нескольких языках (тема обязательно на русском)
go run cmd/cli/main.go --topic животные --languages ru,en,zh

# Список языков
go run cmd/cli/main.go --list-languages

# Список тем
go run cmd/cli/main.go --list-topics

# Проверка здоровья сервисов
go run cmd/cli/main.go --health
```


## API Endpoints (Сервис-1)

Сервис-1 принимает HTTP-запросы от CLI и проксирует их в Сервис-2.

| Метод | Endpoint | Описание |
|-------|----------|----------|
| POST | `/api/v1/translate` | Перевод слова |
| POST | `/api/v1/topics/words` | Слова по теме (один язык) |
| POST | `/api/v1/topics/words-multi` | Слова по теме (несколько языков) |
| POST | `/api/v1/check-translation` | Проверка перевода |
| GET | `/api/v1/languages` | Список языков |
| GET | `/api/v1/topics` | Список тем |
| GET | `/api/v1/health` | Проверка здоровья |

## API Endpoints (Сервис-2)

Сервис-2 принимает JSON-запросы от Сервиса-1.

| Метод | Endpoint | Описание |
|-------|----------|----------|
| POST | `/api/v1/translate` | Перевод слова |
| POST | `/api/v1/topics/words` | Слова по теме (один язык) |
| POST | `/api/v1/topics/words-multi` | Слова по теме (несколько языков) |
| POST | `/api/v1/check-translation` | Проверка перевода |
| GET | `/api/v1/languages` | Список языков |
| GET | `/api/v1/topics` | Список тем |
| GET | `/api/v1/health` | Проверка здоровья |


## Конфигурация

### Сервис-1 (`service1/configs/service.json`)
```json
{
  "port": 8081,
  "log_level": "debug",
  "dictionary_service_url": "http://localhost:8083",
  "timeout": 10
}
```

### Сервис-2 (`service2/config/service2.json`)

Пример структуры; подставьте параметры своей БД:

```json
{
  "port": 8083,
  "log_level": "info",
  "timeout": 30,
  "database": {
    "host": "адрес-базы",
    "port": 5432,
    "user": "имя-пользователя",
    "password": "пароль",
    "dbname": "имя-базы",
    "ssl_mode": "disable",
    "timeout": 10
  }
}
```

### CLI (`service1/configs/cli.json`)
```json
{
  "translation_server_url": "http://localhost:8081",
  "timeout": 30,
  "default_format": "table",
  "log_level": "info"
}
```

## Тестирование

Тесты запускаются отдельно в каждом модуле:

```bash
cd service2
go test ./... -v
cd ../service1
go test ./... -v
```

## Ошибки
### Список всех ошибок

- 400 Bad Request
Не поддерживается язык (Unsupported lang)
Некорректный формат ввода (Invalid JSON)
Нарушение ограничения полей (Validation failed)
Не заполнены обязательные поля (Missing params)
Неверные флаги

- 500 Internal Server Error
Упал сервис первый или второй (Service unavailable)
Нет ответа > 1 минуты (Timeout)
Исключение на втором сервисе (Internal error)

- ошибки БД
Connection failed — Postgres недоступен
Query failed — Ошибка SQL запроса/синтаксиса
Transaction failed — Deadlock/нарушение уникальности

- бизнес ошибки
TranslationNotFound — Слово не найдено в БД
RateLimitExceeded — Слишком много запросов

### Примеры шибок

#### CLI Клиент
```bash
# Сервис-1 не запущен
$ go run cmd/cli/main.go --list-languages
Ошибка: не удалось подключиться к серверу http://localhost:8081
Убедитесь, что Сервис-1 запущен

# Слово не найдено
$ go run cmd/cli/main.go --source zh --target ru --word "nonexistent"
Ошибка: слово не найдено в словаре
```

#### Сервис-1
При ошибке обращения к Сервису-2 возвращает:
```json
{
  "success": false,
  "error": {
    "code": "SERVICE_UNAVAILABLE",
    "message": "Сервис-2 недоступен"
  }
}
```

## Требования

- Go 1.24+
- PostgreSQL 14+
