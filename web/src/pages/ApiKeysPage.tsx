import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";

import { api, type ApiKeyWithSecret } from "../api/client";
import { ActiveBadge, Empty, ErrorBox, Field, Loading, SecretReveal } from "../components/ui";
import { formatDate } from "../lib/format";

export function ApiKeysPage() {
  const queryClient = useQueryClient();
  const [name, setName] = useState("");
  const [revealed, setRevealed] = useState<ApiKeyWithSecret | null>(null);

  const keys = useQuery({ queryKey: ["api-keys"], queryFn: api.apiKeys });
  const create = useMutation({
    mutationFn: () => api.createApiKey(name.trim()),
    onSuccess: (created) => {
      setRevealed(created);
      setName("");
      void queryClient.invalidateQueries({ queryKey: ["api-keys"] });
    },
  });
  const setActive = useMutation({
    mutationFn: ({ id, active }: { id: number; active: boolean }) => api.setApiKeyActive(id, active),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ["api-keys"] }),
  });

  function submit(event: FormEvent) {
    event.preventDefault();
    create.mutate();
  }

  return (
    <>
      <h1>API-ключі</h1>
      <p className="muted">Ключі потрібні застосункам, які надсилають події до Hookline. Повний ключ показується лише під час створення.</p>

      {revealed ? <SecretReveal title={`Ключ «${revealed.name}»`} value={revealed.key} onClose={() => setRevealed(null)} /> : null}

      <form className="card inline" onSubmit={submit}>
        <ErrorBox error={create.error} />
        <Field label="Назва нового ключа">
          <input required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <button type="submit" disabled={create.isPending}>
          Створити ключ
        </button>
      </form>

      <ErrorBox error={keys.error ?? setActive.error} />
      {keys.isPending ? (
        <Loading />
      ) : keys.data && keys.data.items.length > 0 ? (
        <table>
          <thead>
            <tr>
              <th>Назва</th>
              <th>Префікс</th>
              <th>Статус</th>
              <th>Останнє використання</th>
              <th>Створено</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {keys.data.items.map((key) => (
              <tr key={key.id}>
                <td>{key.name}</td>
                <td>
                  <code>{key.prefix}…</code>
                </td>
                <td>
                  <ActiveBadge active={key.is_active} />
                </td>
                <td>{formatDate(key.last_used_at)}</td>
                <td>{formatDate(key.created_at)}</td>
                <td>
                  <button
                    type="button"
                    className="secondary"
                    disabled={setActive.isPending}
                    onClick={() => {
                      if (!key.is_active || window.confirm(`Деактивувати ключ «${key.name}»? Застосунки з цим ключем перестануть надсилати події.`)) {
                        setActive.mutate({ id: key.id, active: !key.is_active });
                      }
                    }}
                  >
                    {key.is_active ? "Деактивувати" : "Активувати"}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : (
        <Empty>Ключів ще немає.</Empty>
      )}
    </>
  );
}
