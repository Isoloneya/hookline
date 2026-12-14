import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useParams } from "react-router-dom";

import { api } from "../api/client";
import { useAuth } from "../auth/AuthContext";
import { Empty, ErrorBox, Loading, StatusBadge } from "../components/ui";
import { canRetry, canWrite, formatDate, prettyJson } from "../lib/format";

export function DeliveryPage() {
  const id = Number(useParams().id);
  const { user } = useAuth();
  const queryClient = useQueryClient();

  const delivery = useQuery({
    queryKey: ["delivery", id],
    queryFn: () => api.delivery(id),
    enabled: Number.isInteger(id),
    // Поки доставка не завершена, стежимо за її станом.
    refetchInterval: (query) => {
      const status = query.state.data?.status;
      return status === "delivered" || status === "dead" ? false : 3000;
    },
  });

  const retry = useMutation({
    mutationFn: () => api.retryDelivery(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["delivery", id] });
      void queryClient.invalidateQueries({ queryKey: ["deliveries"] });
      void queryClient.invalidateQueries({ queryKey: ["dashboard"] });
    },
  });

  if (!Number.isInteger(id)) {
    return <Empty>Доставку не знайдено.</Empty>;
  }
  if (delivery.isPending) {
    return <Loading />;
  }
  if (delivery.isError) {
    return <ErrorBox error={delivery.error} />;
  }
  const current = delivery.data;

  return (
    <>
      <p>
        <Link to="/deliveries">← Усі доставки</Link>
      </p>
      <div className="title-row">
        <h1>Доставка №{current.id}</h1>
        <StatusBadge status={current.status} />
      </div>

      <ErrorBox error={retry.error} />
      {canWrite(user?.role) && canRetry(current.status) ? (
        <div className="row">
          <button
            type="button"
            disabled={retry.isPending}
            onClick={() => {
              if (window.confirm("Повторити доставку? Лічильник спроб не скидається: буде зроблено одну додаткову спробу.")) {
                retry.mutate();
              }
            }}
          >
            {retry.isPending ? "Постановка в чергу…" : "Повторити вручну"}
          </button>
        </div>
      ) : null}

      <dl className="details">
        <dt>Подія</dt>
        <dd>{current.event_type}</dd>
        <dt>Отримувач</dt>
        <dd className="url">
          <Link to={`/endpoints/${current.endpoint_id}`}>{current.endpoint_url}</Link>
        </dd>
        <dt>Спроб</dt>
        <dd>{current.attempts}</dd>
        <dt>Наступна спроба</dt>
        <dd>{current.status === "delivered" || current.status === "dead" ? "—" : formatDate(current.next_attempt_at)}</dd>
        <dt>Створено</dt>
        <dd>{formatDate(current.created_at)}</dd>
        <dt>Доставлено</dt>
        <dd>{formatDate(current.delivered_at)}</dd>
      </dl>

      <h2>Спроби</h2>
      {current.attempt_log.length > 0 ? (
        <table>
          <thead>
            <tr>
              <th>№</th>
              <th>Час</th>
              <th>Код</th>
              <th>Тривалість</th>
              <th>Відповідь або помилка</th>
            </tr>
          </thead>
          <tbody>
            {current.attempt_log.map((attempt) => (
              <tr key={attempt.id}>
                <td>{attempt.attempt_number}</td>
                <td>{formatDate(attempt.created_at)}</td>
                <td>{attempt.status_code ?? "—"}</td>
                <td>{attempt.duration_ms} мс</td>
                <td>
                  {attempt.error ? <span className="error-text">{attempt.error}</span> : null}
                  {attempt.response_body ? <pre className="mini">{attempt.response_body}</pre> : null}
                  {!attempt.error && !attempt.response_body ? "—" : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : (
        <Empty>Спроб ще не було.</Empty>
      )}

      <h2>Тіло події</h2>
      <pre className="payload">{prettyJson(current.payload)}</pre>
    </>
  );
}
