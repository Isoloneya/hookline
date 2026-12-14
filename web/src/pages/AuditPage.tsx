import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { api } from "../api/client";
import { Empty, ErrorBox, Field, Loading, Pager } from "../components/ui";
import { formatDate, prettyJson, toRfc3339 } from "../lib/format";

const PAGE_SIZE = 25;

export function AuditPage() {
  const [page, setPage] = useState(1);
  const [filters, setFilters] = useState({ entity_type: "", action: "", from: "", to: "" });

  const list = useQuery({
    queryKey: ["audit", page, filters],
    queryFn: () =>
      api.audit({
        page,
        page_size: PAGE_SIZE,
        entity_type: filters.entity_type,
        action: filters.action.trim(),
        from: toRfc3339(filters.from),
        to: toRfc3339(filters.to),
      }),
    placeholderData: (previous) => previous,
  });

  function change(name: keyof typeof filters, value: string) {
    setFilters({ ...filters, [name]: value });
    setPage(1);
  }

  return (
    <>
      <h1>Журнал дій</h1>
      <section className="filters" aria-label="Фільтри">
        <Field label="Об'єкт">
          <select value={filters.entity_type} onChange={(e) => change("entity_type", e.target.value)}>
            <option value="">Усі</option>
            <option value="endpoint">Підписка</option>
            <option value="delivery">Доставка</option>
            <option value="api_key">API-ключ</option>
            <option value="user">Користувач</option>
          </select>
        </Field>
        <Field label="Дія">
          <input value={filters.action} onChange={(e) => change("action", e.target.value)} placeholder="endpoint.create" />
        </Field>
        <Field label="Від">
          <input type="datetime-local" value={filters.from} onChange={(e) => change("from", e.target.value)} />
        </Field>
        <Field label="До">
          <input type="datetime-local" value={filters.to} onChange={(e) => change("to", e.target.value)} />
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
                <th>Час</th>
                <th>Хто</th>
                <th>Дія</th>
                <th>Об'єкт</th>
                <th>Деталі</th>
              </tr>
            </thead>
            <tbody>
              {list.data.items.map((entry) => (
                <tr key={entry.id}>
                  <td>{formatDate(entry.created_at)}</td>
                  <td>{entry.actor_email ?? "система"}</td>
                  <td>
                    <code>{entry.action}</code>
                  </td>
                  <td>
                    {entry.entity_type}
                    {entry.entity_id ? ` #${entry.entity_id}` : ""}
                  </td>
                  <td>
                    <pre className="mini">{prettyJson(entry.payload)}</pre>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <Pager page={page} pageSize={PAGE_SIZE} total={list.data.total} onChange={setPage} />
        </>
      ) : (
        <Empty>Записів немає.</Empty>
      )}
    </>
  );
}
