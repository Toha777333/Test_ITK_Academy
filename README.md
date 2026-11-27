# Wallet REST Service

Простое REST-приложение на Go для управления балансом кошельков с использованием PostgreSQL, Docker и Docker Compose.

## Структура проекта

```text
.
├── cmd/server/main.go               # Точка входа, HTTP-сервер и graceful shutdown
├── internal/
│   ├── config/                      # Загрузка конфигурации из config.env и переменных окружения
│   ├── handler/                     # HTTP-хендлеры и unit-тесты
│   └── storage/                     # Слой работы с PostgreSQL (pgxpool, транзакции, миграции)
├── integration/                     # Интеграционные тесты и тест конкурентности (1000 запросов)
├── migrations/                      # Встраиваемые (embed) SQL-миграции
├── insomnia_collection.json         # Коллекция запросов для Insomnia
├── config.env                       # Конфигурация по умолчанию
├── config.env.example               # Пример конфигурации
├── Dockerfile
└── docker-compose.yml
```

## API

### 1. Изменение баланса кошелька

`POST /api/v1/wallet`

Тело запроса:
```json
{
  "valletId": "550e8400-e29b-41d4-a716-446655440000",
  "operationType": "DEPOSIT",
  "amount": 1000
}
```

- `valletId` — валидный UUID кошелька.
- `operationType` — `DEPOSIT` или `WITHDRAW`.
- `amount` — целое число `> 0`.

Коды ответа:
- `200 OK` — операция выполнена, возвращает `{"walletId": "...", "balance": 1000}`.
- `400 Bad Request` — невалидный JSON, UUID, тип операции или `amount <= 0`.
- `404 Not Found` — кошелёк не найден (при `WITHDRAW`).
- `409 Conflict` — недостаточно средств при `WITHDRAW` или переполнение баланса.

### 2. Получение баланса кошелька

`GET /api/v1/wallets/{WALLET_UUID}`

Коды ответа:
- `200 OK` — возвращает `{"walletId": "...", "balance": 1000}`.
- `400 Bad Request` — невалидный UUID.
- `404 Not Found` — кошелёк не найден.

### 3. Проверка состояния

`GET /health` — возвращает `200 OK`, если подключение к PostgreSQL активно.

## Коллекция запросов для Insomnia

В корне проекта находится файл [insomnia_collection.json](file:///d:/Work%20D/Projects/GO/Test_ITK_Academy/insomnia_collection.json).
Для импорта:
1. Откройте Insomnia: **Preferences** -> **Data** -> **Import Data** -> **From File** (или нажмите `Ctrl+O`).
2. Выберите файл `insomnia_collection.json`.
3. Коллекция содержит переменные окружения (`base_url = http://localhost:8080`, `wallet_id`) и сгруппирована по сценариям:
   - **1. Проверка состояния**: `GET /health`
   - **2. Основные сценарии (200 OK)**: пополнение `DEPOSIT`, списание `WITHDRAW`, получение баланса `GET /api/v1/wallets/{id}`
   - **3. Бизнес-ошибки (404, 409)**: нехватка средств при списании (409 Conflict), списание с несуществующего кошелька (404), запрос баланса несуществующего кошелька (404)
   - **4. Валидация входных данных (400 Bad Request)**: невалидный UUID, недопустимый тип операции, сумма `<= 0`, опечатка в имени поля `valletId`

## Конфигурация (`config.env`)

Приложение считывает настройки из файла `config.env` (или пути из `CONFIG_PATH`), не перезаписывая уже заданные переменные окружения (что позволяет переопределять `DB_HOST=postgres` внутри Docker Compose).

Основные параметры:
- `APP_PORT` — порт HTTP-сервера (по умолчанию `8080`).
- `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASSWORD`, `DB_NAME`, `DB_SSLMODE` — подключение к PostgreSQL.
- `DB_MAX_CONNS`, `DB_MIN_CONNS`, `DB_MAX_CONN_LIFETIME`, `DB_MAX_CONN_IDLE_TIME` — настройки пула соединений `pgxpool`.
- `DB_QUERY_TIMEOUT` — таймаут выполнения SQL-запросов и транзакций.

При изменении параметров подключения/порта для `docker compose` передайте файл явно:
```bash
docker compose --env-file config.env up --build
```

## Запуск через Docker Compose

```bash
docker compose up --build
```

PostgreSQL запускается с `healthcheck` (`pg_isready`), приложение ждёт готовности БД (`condition: service_healthy`), автоматически применяет встроенные SQL-миграции из `migrations/` (под защитой `pg_advisory_xact_lock`) и начинает принимать запросы на `http://localhost:8080`.

Остановка:
```bash
docker compose down
```

## Запуск тестов

Unit-тесты (без внешней БД):
```bash
go test ./internal/...
```

Все тесты, включая интеграционные и тест конкурентности (требуется запущенный PostgreSQL, параметры берутся из `config.env`):
```bash
docker compose up -d postgres
REQUIRE_INTEGRATION_TESTS=1 go test -v -race ./...
```

## Обработка конкурентных запросов (1000 RPS по одному кошельку)

- **Атомарность и блокировки на уровне строки**:
  - `DEPOSIT` выполняется через `INSERT ... ON CONFLICT (id) DO UPDATE SET balance = wallets.balance + EXCLUDED.balance ... RETURNING balance` внутри транзакции. Это безопасно даже при одновременном создании нового кошелька несколькими запросами.
  - `WITHDRAW` выполняется внутри транзакции через `SELECT balance FROM wallets WHERE id = $1 FOR UPDATE`, проверку `balance >= amount` и последующий `UPDATE`. Одновременные запросы по одному кошельку выстраиваются в очередь на row-lock без гонок, отрицательного баланса и ошибок сериализации (50x).
- **Ограничение пула и таймауты**:
  - `pgxpool` ограничивает максимальное число соединений к PostgreSQL (`DB_MAX_CONNS=50`), ставя пиковые всплески запросов в очередь в памяти Go-приложения вместо исчерпания `max_connections` в PostgreSQL.
  - Настроены `DB_QUERY_TIMEOUT` и HTTP-таймауты сервера (`ReadTimeout`, `WriteTimeout`, `IdleTimeout`), а также `graceful shutdown` по `SIGINT`/`SIGTERM`.
