import type { components } from "../types/api";

export type Schemas = components["schemas"];
export type Endpoint = Schemas["Endpoint"];
export type EndpointWithSecret = Schemas["EndpointWithSecret"];
export type DeliverySummary = Schemas["DeliverySummary"];
export type DeliveryDetail = Schemas["DeliveryDetail"];
export type DeliveryStatus = Schemas["DeliveryStatus"];
export type Dashboard = Schemas["Dashboard"];
export type ApiKey = Schemas["ApiKey"];
export type ApiKeyWithSecret = Schemas["ApiKeyWithSecret"];
export type AuditEntry = Schemas["AuditEntry"];
export type User = Schemas["User"];
export type Role = User["role"];

export interface Paged<T> {
  items: T[];
  total: number;
  page: number;
  page_size: number;
}

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

let onUnauthorized: (() => void) | null = null;

/** Викликається, коли сесія завершилась під час роботи (не під час входу). */
export function setUnauthorizedHandler(handler: (() => void) | null) {
  onUnauthorized = handler;
}

const SESSION_PATHS = new Set(["/api/v1/auth/login", "/api/v1/auth/me"]);

export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  if (method !== "GET") {
    headers["X-Requested-With"] = "hookline";
  }
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
  }

  let response: Response;
  try {
    response = await fetch(path, {
      method,
      headers,
      credentials: "same-origin",
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, "network", "Не вдалося з'єднатися із сервером. Перевірте підключення.");
  }

  if (response.status === 204) {
    return undefined as T;
  }

  // Відповідь може бути не JSON (наприклад, 502 від проксі), тому розбираємо обережно.
  const text = await response.text();
  let data: unknown;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = undefined;
    }
  }

  if (!response.ok) {
    if (response.status === 401 && !SESSION_PATHS.has(path)) {
      onUnauthorized?.();
    }
    const problem = (data ?? {}) as { code?: string; message?: string };
    throw new ApiError(response.status, problem.code ?? "error", problem.message ?? `Помилка ${response.status}`);
  }
  return data as T;
}

/** Будує рядок запиту, пропускаючи порожні значення. */
export function query(params: Record<string, string | number | boolean | undefined | null>): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== null && value !== "") {
      search.set(key, String(value));
    }
  }
  const text = search.toString();
  return text ? `?${text}` : "";
}

export interface DeliveryFilters {
  status?: string;
  endpoint_id?: number | string;
  event_type?: string;
  from?: string;
  to?: string;
  page?: number;
  page_size?: number;
}

export interface AuditFilters {
  actor_id?: number | string;
  entity_type?: string;
  action?: string;
  from?: string;
  to?: string;
  page?: number;
  page_size?: number;
}

export const api = {
  me: () => request<User>("GET", "/api/v1/auth/me"),
  login: (email: string, password: string) => request<User>("POST", "/api/v1/auth/login", { email, password }),
  logout: () => request<void>("POST", "/api/v1/auth/logout"),

  dashboard: () => request<Dashboard>("GET", "/api/v1/dashboard"),

  endpoints: (params: { is_active?: boolean; page?: number; page_size?: number } = {}) =>
    request<Paged<Endpoint>>("GET", `/api/v1/endpoints${query(params)}`),
  endpoint: (id: number) => request<Endpoint>("GET", `/api/v1/endpoints/${id}`),
  createEndpoint: (input: { url: string; description?: string; event_types: string[]; secret?: string }) =>
    request<EndpointWithSecret>("POST", "/api/v1/endpoints", input),
  updateEndpoint: (
    id: number,
    patch: { url?: string; description?: string; event_types?: string[]; is_active?: boolean },
  ) => request<Endpoint>("PATCH", `/api/v1/endpoints/${id}`, patch),
  rotateSecret: (id: number) => request<EndpointWithSecret>("POST", `/api/v1/endpoints/${id}/rotate-secret`),

  deliveries: (filters: DeliveryFilters = {}) =>
    request<Paged<DeliverySummary>>("GET", `/api/v1/deliveries${query({ ...filters })}`),
  delivery: (id: number) => request<DeliveryDetail>("GET", `/api/v1/deliveries/${id}`),
  retryDelivery: (id: number) => request<DeliverySummary>("POST", `/api/v1/deliveries/${id}/retry`),

  apiKeys: () => request<{ items: ApiKey[] }>("GET", "/api/v1/api-keys"),
  createApiKey: (name: string) => request<ApiKeyWithSecret>("POST", "/api/v1/api-keys", { name }),
  setApiKeyActive: (id: number, is_active: boolean) =>
    request<ApiKey>("PATCH", `/api/v1/api-keys/${id}`, { is_active }),

  users: () => request<{ items: User[] }>("GET", "/api/v1/users"),
  createUser: (input: { email: string; password: string; role: Role }) =>
    request<User>("POST", "/api/v1/users", input),
  updateUser: (id: number, patch: { role?: Role; is_active?: boolean }) =>
    request<User>("PATCH", `/api/v1/users/${id}`, patch),

  audit: (filters: AuditFilters = {}) =>
    request<Paged<AuditEntry>>("GET", `/api/v1/audit-log${query({ ...filters })}`),
};
