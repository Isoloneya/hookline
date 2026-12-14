import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";

import { api, type EndpointWithSecret } from "../api/client";
import { useAuth } from "../auth/AuthContext";
import { ActiveBadge, Empty, ErrorBox, Field, Loading, Pager, SecretReveal } from "../components/ui";
import { canWrite, formatDate, parseEventTypes } from "../lib/format";

const PAGE_SIZE = 20;

export function EndpointsPage() {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const [page, setPage] = useState(1);
  const [onlyActive, setOnlyActive] = useState(false);
  const [showForm, setShowForm] = useState(false);
  const [revealed, setRevealed] = useState<EndpointWithSecret | null>(null);
  const [form, setForm] = useState({ url: "", description: "", types: "", secret: "" });

  const list = useQuery({
    queryKey: ["endpoints", page, onlyActive],
    queryFn: () => api.endpoints({ page, page_size: PAGE_SIZE, is_active: onlyActive ? true : undefined }),
  });

  const create = useMutation({
    mutationFn: () =>
      api.createEndpoint({
        url: form.url.trim(),
        description: form.description.trim(),
        event_types: parseEventTypes(form.types),
        secret: form.secret.trim() || undefined,
      }),
    onSuccess: (created) => {
      setRevealed(created);
      setShowForm(false);
      setForm({ url: "", description: "", types: "", secret: "" });
      void queryClient.invalidateQueries({ queryKey: ["endpoints"] });
    },
  });

  function submit(event: FormEvent) {
    event.preventDefault();
    create.mutate();
  }

  return (
    <>
      <div className="title-row">
        <h1>Підписки</h1>
        {canWrite(user?.role) ? (
          <button type="button" onClick={() => setShowForm((value) => !value)}>
            {showForm ? "Скасувати" : "Нова підписка"}
          </button>
        ) : null}
      </div>

      {revealed ? (
        <SecretReveal title={`Секрет підписки «${revealed.url}»`} value={revealed.secret} onClose={() => setRevealed(null)} />
      ) : null}

      {showForm ? (
        <form className="card" onSubmit={submit}>
          <ErrorBox error={create.error} />
          <Field label="Адреса отримувача (http або https)">
            <input type="url" required value={form.url} onChange={(e) => setForm({ ...form, url: e.target.value })} />
          </Field>
          <Field label="Опис">
            <input value={form.description} maxLength={500} onChange={(e) => setForm({ ...form, description: e.target.value })} />
          </Field>
          <Field label="Типи подій" hint="Через кому або пробіл, наприклад: order.paid, order.refunded">
            <input required value={form.types} onChange={(e) => setForm({ ...form, types: e.target.value })} />
          </Field>
          <Field label="Секрет (необов'язково)" hint="Якщо залишити порожнім, секрет буде згенеровано автоматично">
            <input value={form.secret} onChange={(e) => setForm({ ...form, secret: e.target.value })} autoComplete="off" />
          </Field>
          <button type="submit" disabled={create.isPending}>
            {create.isPending ? "Створення…" : "Створити"}
          </button>
        </form>
      ) : null}

      <label className="check">
        <input
          type="checkbox"
          checked={onlyActive}
          onChange={(e) => {
            setOnlyActive(e.target.checked);
            setPage(1);
          }}
        />
        Лише активні
      </label>

      <ErrorBox error={list.error} />
      {list.isPending ? (
        <Loading />
      ) : list.data && list.data.items.length > 0 ? (
        <>
          <table>
            <thead>
              <tr>
                <th>Адреса</th>
                <th>Типи подій</th>
                <th>Статус</th>
                <th>Оновлено</th>
              </tr>
            </thead>
            <tbody>
              {list.data.items.map((item) => (
                <tr key={item.id}>
                  <td className="url">
                    <Link to={`/endpoints/${item.id}`}>{item.url}</Link>
                    {item.description ? <div className="muted">{item.description}</div> : null}
                  </td>
                  <td>{item.event_types.join(", ")}</td>
                  <td>
                    <ActiveBadge active={item.is_active} />
                  </td>
                  <td>{formatDate(item.updated_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <Pager page={page} pageSize={PAGE_SIZE} total={list.data.total} onChange={setPage} />
        </>
      ) : (
        <Empty>Підписок ще немає.</Empty>
      )}
    </>
  );
}
