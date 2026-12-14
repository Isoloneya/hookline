import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";

import { api, type Role } from "../api/client";
import { useAuth } from "../auth/AuthContext";
import { ActiveBadge, ErrorBox, Field, Loading } from "../components/ui";
import { ROLE_LABELS, formatDate } from "../lib/format";

const ROLES: Role[] = ["admin", "operator", "viewer"];

export function UsersPage() {
  const { user: me } = useAuth();
  const queryClient = useQueryClient();
  const [form, setForm] = useState<{ email: string; password: string; role: Role }>({ email: "", password: "", role: "viewer" });

  const users = useQuery({ queryKey: ["users"], queryFn: api.users });
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ["users"] });
  const create = useMutation({
    mutationFn: () => api.createUser({ email: form.email.trim(), password: form.password, role: form.role }),
    onSuccess: () => {
      setForm({ email: "", password: "", role: "viewer" });
      refresh();
    },
  });
  const update = useMutation({
    mutationFn: ({ id, patch }: { id: number; patch: { role?: Role; is_active?: boolean } }) => api.updateUser(id, patch),
    onSuccess: refresh,
  });

  function submit(event: FormEvent) {
    event.preventDefault();
    create.mutate();
  }

  return (
    <>
      <h1>Користувачі</h1>

      <form className="card" onSubmit={submit}>
        <h2>Новий користувач</h2>
        <ErrorBox error={create.error} />
        <Field label="Email">
          <input type="email" required value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} />
        </Field>
        <Field label="Пароль" hint="Мінімум 8 символів">
          <input type="password" required minLength={8} autoComplete="new-password" value={form.password} onChange={(e) => setForm({ ...form, password: e.target.value })} />
        </Field>
        <Field label="Роль">
          <select value={form.role} onChange={(e) => setForm({ ...form, role: e.target.value as Role })}>
            {ROLES.map((role) => (
              <option key={role} value={role}>
                {ROLE_LABELS[role]}
              </option>
            ))}
          </select>
        </Field>
        <button type="submit" disabled={create.isPending}>
          Створити
        </button>
      </form>

      <ErrorBox error={users.error ?? update.error} />
      {users.isPending ? (
        <Loading />
      ) : (
        <table>
          <thead>
            <tr>
              <th>Email</th>
              <th>Роль</th>
              <th>Статус</th>
              <th>Створено</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {users.data?.items.map((item) => {
              const self = item.id === me?.id;
              return (
                <tr key={item.id}>
                  <td>{item.email}</td>
                  <td>
                    <select
                      aria-label={`Роль ${item.email}`}
                      value={item.role}
                      disabled={self || update.isPending}
                      onChange={(e) => update.mutate({ id: item.id, patch: { role: e.target.value as Role } })}
                    >
                      {ROLES.map((role) => (
                        <option key={role} value={role}>
                          {ROLE_LABELS[role]}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td>
                    <ActiveBadge active={item.is_active} />
                  </td>
                  <td>{formatDate(item.created_at)}</td>
                  <td>
                    <button
                      type="button"
                      className="secondary"
                      disabled={self || update.isPending}
                      title={self ? "Власний обліковий запис змінювати не можна" : undefined}
                      onClick={() => update.mutate({ id: item.id, patch: { is_active: !item.is_active } })}
                    >
                      {item.is_active ? "Вимкнути" : "Увімкнути"}
                    </button>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </>
  );
}
