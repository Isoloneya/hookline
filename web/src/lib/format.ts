import type { DeliveryStatus, Role } from "../api/client";

export const STATUS_LABELS: Record<DeliveryStatus, string> = {
  pending: "В черзі",
  delivering: "Надсилається",
  delivered: "Доставлено",
  failed: "Помилка, буде повтор",
  dead: "Вичерпано спроби",
};

export const ROLE_LABELS: Record<Role, string> = {
  admin: "Адміністратор",
  operator: "Оператор",
  viewer: "Спостерігач",
};

export const ALL_STATUSES: DeliveryStatus[] = ["pending", "delivering", "delivered", "failed", "dead"];

export function formatDate(value: string | null | undefined): string {
  if (!value) {
    return "—";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return "—";
  }
  return date.toLocaleString("uk-UA", { dateStyle: "short", timeStyle: "medium" });
}

/** "42%" або "—", якщо спроб ще не було. */
export function formatPercent(rate: number | null | undefined): string {
  if (rate === null || rate === undefined) {
    return "—";
  }
  return `${Math.round(rate * 1000) / 10}%`;
}

/** Розбиває рядок "a, b  c" на унікальні типи подій. */
export function parseEventTypes(text: string): string[] {
  const seen = new Set<string>();
  for (const part of text.split(/[\s,;]+/)) {
    if (part) {
      seen.add(part);
    }
  }
  return [...seen];
}

/** Перетворює значення поля datetime-local у RFC 3339 для API. */
export function toRfc3339(local: string): string | undefined {
  if (!local) {
    return undefined;
  }
  const date = new Date(local);
  return Number.isNaN(date.getTime()) ? undefined : date.toISOString();
}

export function canWrite(role: Role | undefined): boolean {
  return role === "admin" || role === "operator";
}

export function isAdmin(role: Role | undefined): boolean {
  return role === "admin";
}

export function canRetry(status: DeliveryStatus): boolean {
  return status === "failed" || status === "dead";
}

export function prettyJson(value: unknown): string {
  try {
    return JSON.stringify(value, null, 2) ?? "null";
  } catch {
    return String(value);
  }
}

export function pageCount(total: number, pageSize: number): number {
  return Math.max(1, Math.ceil(total / Math.max(1, pageSize)));
}
