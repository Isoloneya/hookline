import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import { api } from "../api/client";
import { Empty, ErrorBox, Loading, StatusBadge } from "../components/ui";
import { ALL_STATUSES, STATUS_LABELS, formatDate, formatPercent } from "../lib/format";

export function DashboardPage() {
  const health = useQuery({
    queryKey: ["health"],
    queryFn: async () => {
      const response = await fetch("/health/live");
      if (!response.ok) {
        throw new Error(`HTTP ${response.status}`);
      }
      return (await response.json()) as { status: string };
    },
    refetchInterval: 10_000,
  });
  const stats = useQuery({ queryKey: ["dashboard"], queryFn: api.dashboard, refetchInterval: 5000 });
  const recent = useQuery({
    queryKey: ["deliveries", "recent"],
    queryFn: () => api.deliveries({ page_size: 10 }),
    refetchInterval: 5000,
  });

  return (
    <>
      <div className="title-row">
        <h1>Огляд</h1>
        <span className={`badge ${health.isError ? "badge-dead" : "badge-delivered"}`}>
          API: {health.isPending ? "перевірка" : health.isError ? "недоступний" : health.data.status}
        </span>
      </div>

      <ErrorBox error={stats.error} />
      {stats.isPending ? (
        <Loading />
      ) : stats.data ? (
        <section className="stats" aria-label="Статистика доставок">
          <div className="stat">
            <span className="muted">Успішність за 24 год</span>
            <strong>{formatPercent(stats.data.success_rate_24h)}</strong>
            <small className="muted">спроб: {stats.data.attempts_24h}</small>
          </div>
          {ALL_STATUSES.map((status) => (
            <Link key={status} to={`/deliveries?status=${status}`} className={`stat stat-${status}`}>
              <span className="muted">{STATUS_LABELS[status]}</span>
              <strong>{stats.data.by_status[status] ?? 0}</strong>
            </Link>
          ))}
        </section>
      ) : null}

      {stats.data && stats.data.dead > 0 ? (
        <div className="alert alert-warn">
          Є доставки, які вичерпали всі спроби: {stats.data.dead}.{" "}
          <Link to="/deliveries?status=dead">Переглянути та повторити</Link>
        </div>
      ) : null}

      <div className="title-row">
        <h2>Останні доставки</h2>
        <Link to="/deliveries">Усі доставки →</Link>
      </div>
      <ErrorBox error={recent.error} />
      {recent.isPending ? (
        <Loading />
      ) : recent.data && recent.data.items.length > 0 ? (
        <table>
          <thead>
            <tr>
              <th>Подія</th>
              <th>Отримувач</th>
              <th>Статус</th>
              <th>Спроб</th>
              <th>Створено</th>
            </tr>
          </thead>
          <tbody>
            {recent.data.items.map((item) => (
              <tr key={item.id}>
                <td>
                  <Link to={`/deliveries/${item.id}`}>{item.event_type}</Link>
                </td>
                <td className="url">{item.endpoint_url}</td>
                <td>
                  <StatusBadge status={item.status} />
                </td>
                <td>{item.attempts}</td>
                <td>{formatDate(item.created_at)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : (
        <Empty>Доставок ще немає. Створіть підписку та надішліть першу подію.</Empty>
      )}
    </>
  );
}
