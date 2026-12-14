import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type FormEvent } from "react";
import { Link, useParams } from "react-router-dom";

import { api, type EndpointWithSecret } from "../api/client";
import { useAuth } from "../auth/AuthContext";
import { ActiveBadge, Empty, ErrorBox, Field, Loading, SecretReveal, StatusBadge } from "../components/ui";
import { canWrite, formatDate, parseEventTypes } from "../lib/format";

export function EndpointPage() {
  const id = Number(useParams().id);
  const { user } = useAuth();
  const writable = canWrite(user?.role);
  const queryClient = useQueryClient();
  const [form, setForm] = useState({ url: "", description: "", types: "" });
  const [revealed, setRevealed] = useState<EndpointWithSecret | null>(null);
  const [saved, setSaved] = useState(false);

  const endpoint = useQuery({ queryKey: ["endpoint", id], queryFn: () => api.endpoint(id), enabled: Number.isInteger(id) });
  const deliveries = useQuery({
    queryKey: ["deliveries", "endpoint", id],
    queryFn: () => api.deliveries({ endpoint_id: id, page_size: 10 }),
    enabled: Number.isInteger(id),
    refetchInterval: 5000,
  });

  useEffect(() => {
    if (endpoint.data) {
      setForm({
        url: endpoint.data.url,
        description: endpoint.data.description,
        types: endpoint.data.event_types.join(", "),
      });
    }
  }, [endpoint.data]);

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ["endpoint", id] });
    void queryClient.invalidateQueries({ queryKey: ["endpoints"] });
  };

  const save = useMutation({
    mutationFn: () =>
      api.updateEndpoint(id, { url: form.url.trim(), description: form.description.trim(), event_types: parseEventTypes(form.types) }),
    onSuccess: () => {
      setSaved(true);
      refresh();
    },
  });
  const toggle = useMutation({
    mutationFn: (active: boolean) => api.updateEndpoint(id, { is_active: active }),
    onSuccess: refresh,
  });
  const rotate = useMutation({
    mutationFn: () => api.rotateSecret(id),
    onSuccess: (result) => {
      setRevealed(result);
      refresh();
    },
  });

  function submit(event: FormEvent) {
    event.preventDefault();
    setSaved(false);
    save.mutate();
  }

  if (!Number.isInteger(id)) {
    return <Empty>Підписку не знайдено.</Empty>;
  }
  if (endpoint.isPending) {
    return <Loading />;
  }
  if (endpoint.isError) {
    return <ErrorBox error={endpoint.error} />;
  }
  const current = endpoint.data;

  return (
    <>
      <p>
        <Link to="/endpoints">← Усі підписки</Link>
      </p>
      <div className="title-row">
        <h1 className="url">{current.url}</h1>
        <ActiveBadge active={current.is_active} />
      </div>

      {revealed ? <SecretReveal title="Новий секрет" value={revealed.secret} onClose={() => setRevealed(null)} /> : null}
      <ErrorBox error={toggle.error ?? rotate.error} />

      {writable ? (
        <div className="row">
          <button type="button" className="secondary" disabled={toggle.isPending} onClick={() => toggle.mutate(!current.is_active)}>
            {current.is_active ? "Вимкнути" : "Увімкнути"}
          </button>
          <button
            type="button"
            className="secondary"
            disabled={rotate.isPending}
            onClick={() => {
              if (window.confirm("Замінити секрет? Отримувач має одразу перейти на новий, інакше підпис нових доставок не збігатиметься.")) {
                rotate.mutate();
              }
            }}
          >
            Замінити секрет
          </button>
        </div>
      ) : null}

      <form className="card" onSubmit={submit}>
        <h2>Налаштування</h2>
        <ErrorBox error={save.error} />
        {saved ? <div className="alert alert-ok">Збережено</div> : null}
        <Field label="Адреса отримувача">
          <input type="url" required disabled={!writable} value={form.url} onChange={(e) => setForm({ ...form, url: e.target.value })} />
        </Field>
        <Field label="Опис">
          <input disabled={!writable} maxLength={500} value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} />
        </Field>
        <Field label="Типи подій" hint="Через кому або пробіл">
          <input required disabled={!writable} value={form.types} onChange={(e) => setForm({ ...form, types: e.target.value })} />
        </Field>
        {writable ? (
          <button type="submit" disabled={save.isPending}>
            {save.isPending ? "Збереження…" : "Зберегти"}
          </button>
        ) : null}
      </form>

      <div className="title-row">
        <h2>Останні доставки</h2>
        <Link to={`/deliveries?endpoint_id=${id}`}>Усі →</Link>
      </div>
      {deliveries.data && deliveries.data.items.length > 0 ? (
        <table>
          <thead>
            <tr>
              <th>Подія</th>
              <th>Статус</th>
              <th>Спроб</th>
              <th>Створено</th>
            </tr>
          </thead>
          <tbody>
            {deliveries.data.items.map((item) => (
              <tr key={item.id}>
                <td>
                  <Link to={`/deliveries/${item.id}`}>{item.event_type}</Link>
                </td>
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
        <Empty>Для цієї підписки доставок ще немає.</Empty>
      )}
    </>
  );
}
