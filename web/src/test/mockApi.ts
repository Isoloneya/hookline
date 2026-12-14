import { vi } from "vitest";

import type { DeliveryDetail, DeliverySummary, Endpoint, Role, User } from "../api/client";

const NOW = "2026-01-02T03:04:05Z";

export function makeUser(role: Role): User {
  return { id: 1, email: `${role}@example.com`, role, is_active: true, created_at: NOW };
}

export function makeEndpoint(overrides: Partial<Endpoint> = {}): Endpoint {
  return {
    id: 1,
    url: "https://example.com/hook",
    description: "orders",
    event_types: ["order.paid"],
    is_active: true,
    created_at: NOW,
    updated_at: NOW,
    ...overrides,
  };
}

export function makeDelivery(overrides: Partial<DeliverySummary> = {}): DeliverySummary {
  return {
    id: 5,
    event_id: 2,
    endpoint_id: 1,
    event_type: "order.paid",
    endpoint_url: "https://example.com/hook",
    status: "dead",
    attempts: 8,
    next_attempt_at: NOW,
    last_status_code: 500,
    last_error: null,
    delivered_at: null,
    created_at: NOW,
    ...overrides,
  };
}

export interface Call {
  method: string;
  path: string;
  body?: unknown;
}

export interface MockState {
  user: User | null;
  endpoints: Endpoint[];
  deliveries: DeliverySummary[];
  calls: Call[];
  /** Якщо задано, наступний запит до цього шляху відповість 401 (імітація завершення сесії). */
  expireSessionOn?: string;
}

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

/** Підміняє fetch простим сервером у пам'яті, що повторює контракт API. */
export function installMockApi(initial: Partial<MockState> = {}): MockState {
  const state: MockState = { user: null, endpoints: [], deliveries: [], calls: [], ...initial };

  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const url = new URL(String(input), "http://localhost");
    const method = init?.method ?? "GET";
    const path = url.pathname;
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    state.calls.push({ method, path: path + url.search, body });

    if (state.expireSessionOn && path === state.expireSessionOn) {
      state.expireSessionOn = undefined;
      state.user = null;
      return json(401, { code: "unauthorized", message: "session expired" });
    }
    if (path === "/health/live") return json(200, { status: "ok" });

    if (path === "/api/v1/auth/me") {
      return state.user ? json(200, state.user) : json(401, { code: "unauthorized", message: "no session" });
    }
    if (path === "/api/v1/auth/login" && method === "POST") {
      if (body.password !== "password123") return json(401, { code: "invalid_credentials", message: "invalid" });
      state.user = makeUser("operator");
      return json(200, state.user);
    }
    if (path === "/api/v1/auth/logout") {
      state.user = null;
      return new Response(null, { status: 204 });
    }
    if (!state.user) return json(401, { code: "unauthorized", message: "no session" });

    if (path === "/api/v1/dashboard") {
      return json(200, { by_status: { dead: 1, delivered: 3 }, dead: 1, attempts_24h: 4, success_rate_24h: 0.75 });
    }
    if (path === "/api/v1/endpoints" && method === "GET") {
      return json(200, { items: state.endpoints, total: state.endpoints.length, page: 1, page_size: 20 });
    }
    if (path === "/api/v1/endpoints" && method === "POST") {
      const created = makeEndpoint({ id: state.endpoints.length + 1, url: body.url, event_types: body.event_types });
      state.endpoints.push(created);
      return json(201, { ...created, secret: "whsec_one_time_secret_value" });
    }
    if (path === "/api/v1/deliveries" && method === "GET") {
      const status = url.searchParams.get("status");
      const items = state.deliveries.filter((item) => !status || item.status === status);
      return json(200, { items, total: items.length, page: 1, page_size: 20 });
    }
    const detail = path.match(/^\/api\/v1\/deliveries\/(\d+)$/);
    if (detail) {
      const found = state.deliveries.find((item) => item.id === Number(detail[1]));
      if (!found) return json(404, { code: "not_found", message: "delivery not found" });
      const full: DeliveryDetail = {
        ...found,
        payload: { order: 42 },
        attempt_log: [
          { id: 1, attempt_number: 1, status_code: 500, response_body: "boom", error: null, duration_ms: 30, created_at: NOW },
        ],
      };
      return json(200, full);
    }
    const retry = path.match(/^\/api\/v1\/deliveries\/(\d+)\/retry$/);
    if (retry && method === "POST") {
      const found = state.deliveries.find((item) => item.id === Number(retry[1]));
      if (!found) return json(404, { code: "not_found", message: "delivery not found" });
      found.status = "pending";
      return json(200, found);
    }
    return json(404, { code: "not_found", message: `no mock for ${method} ${path}` });
  });
  return state;
}
