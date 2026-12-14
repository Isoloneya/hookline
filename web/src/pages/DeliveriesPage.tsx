import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useSearchParams } from "react-router-dom";

import { api } from "../api/client";
import { Empty, ErrorBox, Field, Loading, Pager, StatusBadge } from "../components/ui";
import { ALL_STATUSES, STATUS_LABELS, formatDate, toRfc3339 } from "../lib/format";

const PAGE_SIZE = 20;

export function DeliveriesPage() {
  // Фільтри живуть в адресі: ними можна поділитися, а кнопка «назад» працює очікувано.
  const [params, setParams] = useSearchParams();
  const [autoRefresh, setAutoRefresh] = useState(true);
  const page = Math.max(1, Number(params.get("page")) || 1);
  const status = params.get("status") ?? "";
  const endpointId = params.get("endpoint_id") ?? "";
  const eventType = params.get("event_type") ?? "";
  const from = params.get("from") ?? "";
  const to = params.get("to") ?? "";

  const endpoints = useQuery({ queryKey: ["endpoints", "all"], queryFn: () => api.endpoints({ page_size: 100 }) });
  const list = useQuery({
    queryKey: ["deliveries", { page, status, endpointId, eventType, from, to }],
    queryFn: () =>
      api.deliveries({
        page,
        page_size: PAGE_SIZE,
        status,
        endpoint_id: endpointId,
        event_type: eventType.trim(),
        from: toRfc3339(from),
        to: toRfc3339(to),
      }),
    refetchInterval: autoRefresh ? 5000 : false,
    placeholderData: (previous) => previous,
  });

  function setFilter(name: string, value: string) {
    const next = new URLSearchParams(params);
    if (value) {
      next.set(name, value);
    } else {
      next.delete(name);
    }
    next.delete("page");
    setParams(next, { replace: true });
  }

  function setPage(value: number) {
    const next = new URLSearchParams(params);
    next.set("page", String(value));
    setParams(next);
  }

  return (
    <>
      <div className="title-row">
        <h1>Доставки</h1>
        <label className="check">
          <input type="checkbox" checked={autoRefresh} onChange={(e) => setAutoRefresh(e.target.checked)} />
          Оновлювати автоматично
        </label>
      </div>

      <section className="filters" aria-label="Фільтри">
        <Field label="Статус">
          <select value={status} onChange={(e) => setFilter("status", e.target.value)}>
            <option value="">Усі</option>
            {ALL_STATUSES.map((value) => (
              <option key={value} value={value}>
                {STATUS_LABELS[value]}
              </option>
            ))}
          </select>
        </Field>
        <Field label="Підписка">
          <select value={endpointId} onChange={(e) => setFilter("endpoint_id", e.target.value)}>
            <option value="">Усі</option>
            {endpoints.data?.items.map((item) => (
              <option key={item.id} value={item.id}>
                {item.url}
              </option>
            ))}
          </select>
        </Field>
        <Field label="Тип події">
          <input value={eventType} onChange={(e) => setFilter("event_type", e.target.value)} placeholder="order.paid" />
        </Field>
        <Field label="Від">
          <input type="datetime-local" value={from} onChange={(e) => setFilter("from", e.target.value)} />
        </Field>
        <Field label="До">
          <input type="datetime-local" value={to} onChange={(e) => setFilter("to", e.target.value)} />
        </Field>
      </section>

      <ErrorBox error={list.error} />
      {list.isPending ? (
        <Loading />
      ) : list.data && list.data.items.length > 0 ? (
        <>
          <table>
            <thead>
              <tr>
                <th>Подія</th>
                <th>Отримувач</th>
                <th>Статус</th>
                <th>Спроб</th>
                <th>Код</th>
                <th>Створено</th>
              </tr>
            </thead>
            <tbody>
              {list.data.items.map((item) => (
                <tr key={item.id}>
                  <td>
                    <Link to={`/deliveries/${item.id}`}>{item.event_type}</Link>
                  </td>
                  <td className="url">{item.endpoint_url}</td>
                  <td>
                    <StatusBadge status={item.status} />
                  </td>
                  <td>{item.attempts}</td>
                  <td>{item.last_status_code ?? "—"}</td>
                  <td>{formatDate(item.created_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <Pager page={page} pageSize={PAGE_SIZE} total={list.data.total} onChange={setPage} />
        </>
      ) : (
        <Empty>За цими фільтрами доставок немає.</Empty>
      )}
    </>
  );
}
