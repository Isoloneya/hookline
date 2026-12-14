# Hookline

Сервіс надійної доставки вебхуків: приймає події через API, доставляє їх підписаним отримувачам із підписом HMAC, повторює невдалі спроби та показує історію доставок у вебпанелі.

Повні критерії реалізації описані в [docs/Hookline_AC.md](docs/Hookline_AC.md), контракт API — в [api/openapi.json](api/openapi.json).

## Можливості

- Приймання подій за API-ключем з ідемпотентністю (`idempotency_key`).
- Підписки на типи подій. Секрет підписки показується лише один раз, його можна замінити без зупинки сервісу.
- Доставка з підписом HMAC-SHA256 і міткою часу, повтори з наростальною затримкою, стан `dead` після вичерпання спроб.
- Ручний повтор доставки: лічильник спроб не скидається, тож доставка отримує одну додаткову спробу.
- Захист від SSRF: адреса перевіряється під час з'єднання (після DNS), тому підміна DNS не допомагає. Блокуються loopback, приватні мережі, link-local, CGNAT, NAT64, 6to4 та інші службові діапазони. Переспрямування (redirect) не виконуються.
- Вебпанель: огляд, підписки, стрічка доставок з фільтрами, деталі доставки зі спробами, API-ключі, користувачі, журнал дій.
- Ролі `viewer`, `operator`, `admin`; журнал дій записується в тій самій транзакції, що й зміна, і не містить секретів.
- Метрики Prometheus, дашборди Grafana, сповіщення в Telegram.

## Ролі

| Дія | viewer | operator | admin |
|---|:-:|:-:|:-:|
| Перегляд підписок, доставок, дашборда | ✓ | ✓ | ✓ |
| Створення й зміна підписок, заміна секрету, ручний повтор | | ✓ | ✓ |
| API-ключі, користувачі, журнал дій | | | ✓ |

## Стек

Go, PostgreSQL, React, TypeScript, Vite, Python, Docker, Kubernetes, Prometheus, Grafana.

## Структура

| Шлях | Призначення |
|---|---|
| cmd/api | HTTP API |
| cmd/worker | воркер доставки |
| cmd/receiver | демонстраційний отримувач з перевіркою підпису |
| cmd/migrate, cmd/mkadmin, cmd/mkkey | міграції, створення адміністратора та API-ключа |
| internal | конфігурація та доменні пакети |
| migrations | SQL-міграції у форматі goose |
| api/openapi.json | специфікація API |
| web | вебпанель |
| tools/hooklinectl | CLI на Python для надсилання подій |
| tools/contract_check.py | перевірка відповідей API за OpenAPI |
| deploy | Docker Compose та маніфести Kubernetes |
| monitoring | Prometheus, Alertmanager, Grafana |

## Локальний запуск

```bash
cp .env.example .env
# Секрет з .env.example навмисно не приймається. Згенеруйте власний (щонайменше 32 символи)
# і вставте його в JWT_SECRET у файлі .env:
openssl rand -hex 32

docker compose --env-file .env -f deploy/compose.yaml up -d --build
curl http://localhost:8080/health/live
```

Створіть першого адміністратора та відкрийте вебпанель:

```bash
ADMIN_PASSWORD='змініть-цей-пароль' docker compose --env-file .env -f deploy/compose.yaml \
  run --rm mkadmin -email admin@example.com

cd web
npm install
npm run dev        # http://localhost:5173, запити до /api проксуються на :8080
```

Далі в панелі: **API-ключі** → створити ключ, **Підписки** → створити підписку (для демонстрації підійде `http://receiver:9000/hook`), потім надіслати подію:

```bash
curl -X POST http://localhost:8080/api/v1/events \
  -H "Authorization: Bearer <API-ключ>" \
  -d '{"type":"order.paid","payload":{"order":1},"idempotency_key":"order-1"}'
```

> `ALLOW_PRIVATE_TARGETS=true` потрібен лише локально, щоб доставляти на `receiver`. У production залиште `false`: тоді адреси приватних мереж відхиляються і під час створення підписки, і під час доставки.

## API

Повний опис у [api/openapi.json](api/openapi.json). Вебпанель використовує сесійну cookie та заголовок `X-Requested-With: hookline` для змінювальних запитів. Застосунки, що надсилають події, використовують `Authorization: Bearer <API-ключ>`.

| Метод і шлях | Призначення | Роль |
|---|---|---|
| `POST /api/v1/events` | прийняти подію (API-ключ) | |
| `GET/POST /api/v1/endpoints` | список і створення підписок | viewer / operator |
| `GET/PATCH /api/v1/endpoints/{id}` | перегляд, зміна, вимкнення | viewer / operator |
| `POST /api/v1/endpoints/{id}/rotate-secret` | заміна секрету | operator |
| `GET /api/v1/deliveries` | стрічка з фільтрами `status`, `endpoint_id`, `event_type`, `from`, `to` | viewer |
| `GET /api/v1/deliveries/{id}` | доставка з усіма спробами та тілом події | viewer |
| `POST /api/v1/deliveries/{id}/retry` | ручний повтор (`failed` або `dead`) | operator |
| `GET /api/v1/dashboard` | кількість за статусами, успішність за добу | viewer |
| `GET/POST/PATCH /api/v1/api-keys` | керування API-ключами | admin |
| `GET /api/v1/audit-log` | журнал дій | admin |
| `/api/v1/users`, `/api/v1/auth/*` | користувачі та сесії | admin |

## Тести

```bash
go test -race ./...                                   # інтеграційні тести сховища пропускаються без бази
python -m unittest discover -s tools/hooklinectl -v

# Інтеграційні тести з реальним PostgreSQL. Ім'я бази має закінчуватися на _test:
# схема public у ній створюється заново.
HOOKLINE_TEST_DATABASE_URL='postgres://hookline:hookline-local-password@localhost:5432/hookline_test?sslmode=disable' \
  go test -race ./internal/store/

cd web && npm test && npm run typecheck && npm run build
```

Перевірка відповідностей контракту (потрібні працюючі API, воркер і `receiver`; див. крок `contract` у `.github/workflows/ci.yml`):

```bash
python tools/contract_check.py http://127.0.0.1:8080
```

Типи вебпанелі генеруються з специфікації: після зміни `api/openapi.json` виконайте `npm run generate:api` у `web`. CI перевіряє, що згенерований файл актуальний.

## Що ще не реалізовано

Порівняно з [docs/Hookline_AC.md](docs/Hookline_AC.md):

- Потік змін доставок через SSE (`/api/v1/stream/deliveries`). Вебпанель замість нього опитує API кожні 5 секунд.
- e2e-сценарій у Playwright. Поведінка сторінок перевіряється компонентними тестами на заглушці API, а API — контрактною перевіркою на справжньому стеку.
