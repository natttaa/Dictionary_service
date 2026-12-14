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

Выполняйте шаги по порядку. Команды для Go-сервисов ниже записаны для Bash на Fedora; вариант для PowerShell указан после шага 4.

### 1. Docker и мониторинг

Убедитесь, что Docker запущен. Из **корня `Dictionary_service`**, где лежит `monitoring/compose.yaml`, выполните:

```bash
docker compose -f monitoring/compose.yaml up --build -d
docker compose -f monitoring/compose.yaml ps
```

Дождитесь статуса `Up` у Collector, Prometheus, Tempo, Loki, Grafana и Blackbox Exporter. Затем запускайте Go-сервисы на этом же компьютере.

### 2. Сервис-2 (терминал 2)

```bash
cd service2
OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 go run .
```

Оставьте терминал открытым. Дождитесь сообщений `Подключение к PostgreSQL успешно установлено` и `Запуск сервера` с адресом `:8083`. Если подключение к БД не удалось, сначала проверьте её адрес, учётные данные, доступ по сети и VPN.

### 3. Сервис-1 (терминал 3)

Откройте новый терминал **из корня `Dictionary_service`**:

```bash
cd service1
OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 go run cmd/service1/main.go
```

Оставьте и этот терминал открытым. В журнале должно появиться `Запуск сервера` с адресом `:8081`.

### 4. Проверка через CLI (терминал 4)

Откройте новый терминал **из корня `Dictionary_service`**:

```bash
cd service1
go run cmd/cli/main.go --health
go run cmd/cli/main.go --list-languages
```

В PowerShell перед `go run` в терминалах сервиса 2 и сервиса 1 сначала выполните `$env:OTEL_EXPORTER_OTLP_ENDPOINT='http://127.0.0.1:4318'`, затем саму команду `go run` без префикса переменной. При успешном запуске проверка выводит `Статус сервиса: healthy` и `Словарный сервис: ok`. Если выводится `unhealthy`, проверьте журнал Сервиса-2 и соединение с PostgreSQL. Для остановки сервисов нажмите `Ctrl+C` в их терминалах.

## Мониторинг в Grafana

При запуске с `OTEL_EXPORTER_OTLP_ENDPOINT` оба Go-сервиса отправляют метрики, трассы и структурированные логи через OpenTelemetry SDK по OTLP/HTTP в Collector. Collector направляет метрики в Prometheus, трассы в Tempo, логи в Loki. Grafana подключена ко всем трём источникам. HTTP-запросы между сервисами передают W3C trace context. Логи HTTP-обработчиков связаны с их трассами. Blackbox Exporter проверяет `/readyz` обоих сервисов.

Метрики HTTP включают количество и длительность запросов с атрибутами `http.request.method`, `http.route`, `http.response.status_code`. Метрики SQL включают количество и длительность операций с атрибутами `db.system.name`, `db.operation.name`, `dictionary.sql.result_code`; значения результата — `OK`, `NO_ROWS`, `OTHER` или SQLSTATE. Текст SQL и его параметры в метрики не попадают. Старый `/metrics` остаётся для совместимости, но Prometheus его больше не опрашивает.

После быстрого старта откройте Grafana на `http://127.0.0.1:13000`. При первом запуске войдите с логином `admin` и паролем `admin`, затем смените пароль. Готовый дашборд находится в папке **Dictionary service** под названием **Dictionary services**. В **Explore** выберите Tempo для трасс или Loki для логов.

Prometheus доступен на `http://127.0.0.1:19093`. На странице `/targets` цели `health` должны быть `UP`. Метрики сервисов приходят через OTLP и потому не отображаются как scrape-цели. Для проверки метрик после запроса через CLI выполните в Prometheus запрос `dictionary_http_requests_total{job="service1"}`.

Prometheus слушает порт `9093` внутри контейнера, а с компьютера доступен на `127.0.0.1:19093`; Grafana доступна на `127.0.0.1:13000`, Collector — на `127.0.0.1:4318`. Если эти порты заняты, измените `published` в `monitoring/compose.yaml` и адрес Collector в переменной окружения сервисов.

Конфигурация Prometheus и файлы Grafana копируются в Docker-образы при сборке. Это устраняет проблемы с доступом к примонтированным файлам на Fedora. После изменения файлов в `monitoring` пересоберите образы командой `docker compose -f monitoring/compose.yaml up --build -d --force-recreate`.

Остановить мониторинг: `docker compose -f monitoring/compose.yaml down`. Данные Grafana, Prometheus, Tempo и Loki хранятся в Docker volumes и сохраняются при обычной остановке. Если сервис недоступен, проверьте его терминал и адреса `localhost:8081`/`localhost:8083`; Blackbox Exporter обращается к ним через `host.docker.internal`.

## HTTP API и пробы

Контракт обоих сервисов описан в [openapi.yaml](openapi.yaml). `GET /healthz` проверяет, что HTTP-процесс отвечает. `GET /readyz` на service2 проверяет PostgreSQL, а на service1 опрашивает `/readyz` service2. При недоступной зависимости ожидается HTTP 503. Старый `GET /api/v1/health` доступен для CLI.

## SLI и SLO

Каждый SLI рассчитывается отдельно для service1 и service2. Для базового сценария выбрано скользящее окно 5 минут.

| SLI | SLO service1 | SLO service2 |
| --- | --- | --- |
| Доступность. Доля операций `completed` и `not_found` среди операций с этими исходами и `failed`. | ≥ 99% | ≥ 99% |
| Задержка. Средняя длительность ответов HTTP 2xx на бизнес-маршрутах. | ≤ 250 мс | ≤ 250 мс |

При отсутствии соответствующих запросов SLI не рассчитывается. Панели **Доступность операций за 5 минут** и **Средняя задержка HTTP 2xx за 5 минут** показывают SLI и линии SLO. Правила Grafana проверяют их каждые 30 секунд и переходят в **Firing**, когда нарушение сохраняется 30 секунд. Отдельная тревога по `/readyz` обнаруживает недоступную зависимость даже без пользовательских запросов. Правила доступны в **Alerting → Alert rules → Dictionary service**.

## Сценарий защиты

1. Запустите мониторинг с пересборкой образов и оба сервиса с OTLP по инструкции выше. Убедитесь, что тестовая БД доступна.
2. Из корня репозитория запустите `python loadgen.py --duration 240` (Python 3.8+). Генератор дождётся HTTP 200 от обоих `/readyz`, затем начнёт посылать `GET /api/v1/topics` через service1. Подождите около 30 секунд для сбора метрик здорового трафика.
3. Остановите PostgreSQL в тестовом окружении, оставив оба Go-процесса и генератор включёнными. Проверьте `/healthz` и `/readyz` на портах 8081 и 8083. Ожидаются соответственно HTTP 200 и HTTP 503. Запросы списка тем должны вернуть 5xx. При потере связи service1 с service2 ожидается HTTP 503. Список языков service2 статический, поэтому для нагрузки используется список тем.
4. На дашборде проверьте падение готовности и доступности операций и рост операций `list_topics` с исходом `failed`. В **Alert rules** дождитесь **Firing** у тревог готовности и доступности. Тревога задержки оценивает только HTTP 2xx.
5. В **Explore → Loki** выполните `{service_name="service2"} |~ "Ошибка (запроса|итерации) тем"`. Если поиск по тексту не дал результатов, откройте поток `{service_name="service2"}` и найдите запись ошибки SQL на запросе списка тем. Откройте **TraceID** в деталях записи. В Tempo проверьте одну трассу с входящим HTTP-спаном service1, клиентским HTTP-спаном, входящим спаном service2 и SQL-спаном с ошибкой. Проверьте обратную ссылку **Logs for this span** и совпадение `trace_id` у записей обоих сервисов.
6. Восстановите PostgreSQL. Убедитесь, что `/readyz` и список тем снова возвращают 200. Проверьте сброс тревоги готовности. Для восстановления SLI доступности прошлые ошибки должны выйти из пятиминутного окна. При необходимости запустите генератор ещё на пять минут.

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
