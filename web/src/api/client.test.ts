import { afterEach, describe, expect, it, vi } from "vitest";

import { ApiError, query, request, setUnauthorizedHandler } from "./client";

function respond(status: number, body?: unknown, raw?: string) {
  const text = raw ?? (body === undefined ? "" : JSON.stringify(body));
  return vi.spyOn(globalThis, "fetch").mockImplementation(async () => new Response(status === 204 ? null : text, { status }));
}

afterEach(() => setUnauthorizedHandler(null));

describe("request", () => {
  it("sends the CSRF header only for non-GET requests", async () => {
    const spy = respond(200, {});
    await request("GET", "/api/v1/dashboard");
    await request("POST", "/api/v1/endpoints", { url: "x" });
    const [getInit, postInit] = spy.mock.calls.map((call) => call[1] as RequestInit);
    expect((getInit.headers as Record<string, string>)["X-Requested-With"]).toBeUndefined();
    expect((postInit.headers as Record<string, string>)["X-Requested-With"]).toBe("hookline");
    expect((postInit.headers as Record<string, string>)["Content-Type"]).toBe("application/json");
    expect(postInit.body).toBe('{"url":"x"}');
    expect(postInit.credentials).toBe("same-origin");
  });

  it("returns undefined for 204 responses", async () => {
    respond(204);
    await expect(request<void>("POST", "/api/v1/auth/logout")).resolves.toBeUndefined();
  });

  it("turns API errors into ApiError with code and message", async () => {
    respond(422, { code: "validation_error", message: "url is required" });
    const error = await request("POST", "/api/v1/endpoints", {}).catch((caught) => caught);
    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({ status: 422, code: "validation_error", message: "url is required" });
  });

  it("copes with non-JSON error pages", async () => {
    respond(502, undefined, "<html>Bad gateway</html>");
    const error = await request("GET", "/api/v1/dashboard").catch((caught) => caught);
    expect(error).toMatchObject({ status: 502, code: "error", message: "Помилка 502" });
  });

  it("reports network failures", async () => {
    vi.spyOn(globalThis, "fetch").mockRejectedValue(new TypeError("Failed to fetch"));
    const error = await request("GET", "/api/v1/dashboard").catch((caught) => caught);
    expect(error).toMatchObject({ status: 0, code: "network" });
  });

  it("calls the unauthorized handler on 401, except for login and the session check", async () => {
    const handler = vi.fn();
    setUnauthorizedHandler(handler);
    respond(401, { code: "unauthorized", message: "no session" });
    await request("GET", "/api/v1/deliveries").catch(() => undefined);
    expect(handler).toHaveBeenCalledTimes(1);
    await request("GET", "/api/v1/auth/me").catch(() => undefined);
    await request("POST", "/api/v1/auth/login", {}).catch(() => undefined);
    expect(handler).toHaveBeenCalledTimes(1);
  });
});

describe("query", () => {
  it("skips empty values", () => {
    expect(query({ a: "x", b: "", c: undefined, d: null, e: 0, f: false })).toBe("?a=x&e=0&f=false");
    expect(query({})).toBe("");
  });
});
