# Hookline

Сервіс надійної доставки вебхуків: приймає події через API, доставляє їх підписаним отримувачам із підписом HMAC, повторює невдалі спроби та показує історію доставок у вебпанелі.

Повні критерії реалізації описані в [docs/Hookline_AC.md](docs/Hookline_AC.md).

## Стек

Go, PostgreSQL, React, TypeScript, Vite, Python, Docker, Kubernetes, Prometheus, Grafana.

## Структура

| Шлях | Призначення |
|---|---|
| cmd/api | HTTP API |
| cmd/worker | воркер доставки |
| internal | конфігурація та доменні пакети |
| migrations | SQL-міграції у форматі goose |
| api/openapi.json | специфікація API |
| web | вебпанель |
| tools/hooklinectl | CLI на Python |
| deploy | Docker Compose та маніфести Kubernetes |
| monitoring | Prometheus, Alertmanager, Grafana |

## Локальний запуск

```bash
cp .env.example .env
docker compose --env-file .env -f deploy/compose.yaml up -d --build
curl http://localhost:8080/health/live
```

## Тести

```bash
go test -race ./...
python -m unittest discover -s tools/hooklinectl -v
```

## Вебпанель

```bash
cd web
npm install
npm run dev
```
