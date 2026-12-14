import { cloneElement, isValidElement, useId, useState, type ReactElement, type ReactNode } from "react";

import { type DeliveryStatus } from "../api/client";
import { pageCount, STATUS_LABELS } from "../lib/format";

export function StatusBadge({ status }: { status: DeliveryStatus }) {
  return <span className={`badge badge-${status}`}>{STATUS_LABELS[status]}</span>;
}

export function ActiveBadge({ active }: { active: boolean }) {
  return <span className={`badge ${active ? "badge-delivered" : "badge-muted"}`}>{active ? "Активна" : "Вимкнена"}</span>;
}

export function ErrorBox({ error }: { error: unknown }) {
  if (!error) {
    return null;
  }
  const message = error instanceof Error ? error.message : "Сталася помилка";
  return (
    <div className="alert alert-error" role="alert">
      {message}
    </div>
  );
}

export function Loading({ label = "Завантаження…" }: { label?: string }) {
  return (
    <p className="muted" role="status">
      {label}
    </p>
  );
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className="empty">{children}</p>;
}

export function Pager({
  page,
  pageSize,
  total,
  onChange,
}: {
  page: number;
  pageSize: number;
  total: number;
  onChange: (page: number) => void;
}) {
  const pages = pageCount(total, pageSize);
  if (pages <= 1) {
    return null;
  }
  return (
    <nav className="pager" aria-label="Сторінки">
      <button type="button" disabled={page <= 1} onClick={() => onChange(page - 1)}>
        ← Назад
      </button>
      <span>
        Сторінка {page} з {pages} · усього {total}
      </span>
      <button type="button" disabled={page >= pages} onClick={() => onChange(page + 1)}>
        Далі →
      </button>
    </nav>
  );
}

/** Секрет або ключ показується один раз: після закриття його не можна побачити знову. */
export function SecretReveal({
  title,
  value,
  onClose,
}: {
  title: string;
  value: string;
  onClose: () => void;
}) {
  const [copied, setCopied] = useState(false);

  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  return (
    <div className="alert alert-warn" role="alert">
      <strong>{title}</strong>
      <p>Збережіть його зараз: повторно показати його неможливо.</p>
      <code className="secret">{value}</code>
      <div className="row">
        <button type="button" onClick={copy}>
          {copied ? "Скопійовано" : "Скопіювати"}
        </button>
        <button type="button" className="secondary" onClick={onClose}>
          Я зберіг, закрити
        </button>
      </div>
    </div>
  );
}

export function Field({ label, children, hint }: { label: string; children: ReactNode; hint?: string }) {
  const hintId = useId();
  // Підказка не входить до назви поля, а пов'язана з ним через aria-describedby.
  const control =
    hint && isValidElement(children)
      ? cloneElement(children as ReactElement<{ "aria-describedby"?: string }>, { "aria-describedby": hintId })
      : children;
  return (
    <div className="field">
      <label>
        <span>{label}</span>
        {control}
      </label>
      {hint ? (
        <small id={hintId} className="muted">
          {hint}
        </small>
      ) : null}
    </div>
  );
}
