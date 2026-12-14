import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

import { App } from "./App";
import { AuthProvider } from "./auth/AuthContext";
import { installMockApi, makeDelivery, makeEndpoint, makeUser } from "./test/mockApi";
import type { Role } from "./api/client";

function renderApp(path: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <AuthProvider>
          <App />
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const asRole = (role: Role) => ({ user: makeUser(role) });

describe("sign in", () => {
  it("redirects anonymous visitors to the login page", async () => {
    installMockApi();
    renderApp("/deliveries");
    expect(await screen.findByRole("button", { name: "Увійти" })).toBeInTheDocument();
  });

  it("shows a friendly message for wrong credentials and lets the user in with the right ones", async () => {
    installMockApi();
    const user = userEvent.setup();
    renderApp("/");
    await user.type(await screen.findByLabelText("Email"), "operator@example.com");
    await user.type(screen.getByLabelText("Пароль"), "wrong-password");
    await user.click(screen.getByRole("button", { name: "Увійти" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Невірний email або пароль");

    await user.clear(screen.getByLabelText("Пароль"));
    await user.type(screen.getByLabelText("Пароль"), "password123");
    await user.click(screen.getByRole("button", { name: "Увійти" }));
    expect(await screen.findByRole("heading", { name: "Огляд" })).toBeInTheDocument();
    expect(await screen.findByText("75%")).toBeInTheDocument();
  });

  it("returns to the login page when the session expires while working", async () => {
    const state = installMockApi({ ...asRole("operator") });
    renderApp("/");
    await screen.findByRole("heading", { name: "Огляд" });
    state.expireSessionOn = "/api/v1/dashboard";
    const user = userEvent.setup();
    await user.click(screen.getByRole("link", { name: "Доставки" }));
    await user.click(screen.getByRole("link", { name: "Огляд" }));
    expect(await screen.findByRole("button", { name: "Увійти" })).toBeInTheDocument();
  });
});

describe("roles", () => {
  it("hides write actions and admin sections from a viewer", async () => {
    installMockApi({ ...asRole("viewer"), endpoints: [makeEndpoint()] });
    renderApp("/endpoints");
    expect(await screen.findByText("https://example.com/hook")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Нова підписка" })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "API-ключі" })).not.toBeInTheDocument();
  });

  it("lets an operator create endpoints but sends them away from admin pages", async () => {
    installMockApi({ ...asRole("operator") });
    renderApp("/audit");
    expect(await screen.findByRole("heading", { name: "Огляд" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Журнал дій" })).not.toBeInTheDocument();
  });

  it("shows the admin sections to an administrator", async () => {
    installMockApi({ ...asRole("admin") });
    renderApp("/");
    expect(await screen.findByRole("link", { name: "Журнал дій" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "API-ключі" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Користувачі" })).toBeInTheDocument();
  });
});

describe("endpoints", () => {
  it("creates an endpoint and shows the secret exactly once", async () => {
    const state = installMockApi({ ...asRole("operator") });
    const user = userEvent.setup();
    renderApp("/endpoints");
    await user.click(await screen.findByRole("button", { name: "Нова підписка" }));
    await user.type(screen.getByLabelText(/Адреса отримувача/), "https://shop.example.com/webhooks");
    await user.type(screen.getByLabelText("Типи подій"), "order.paid, order.refunded order.paid");
    await user.click(screen.getByRole("button", { name: "Створити" }));

    const reveal = await screen.findByText("whsec_one_time_secret_value");
    expect(reveal).toBeInTheDocument();
    const post = state.calls.find((call) => call.method === "POST" && call.path === "/api/v1/endpoints");
    expect(post?.body).toMatchObject({
      url: "https://shop.example.com/webhooks",
      event_types: ["order.paid", "order.refunded"],
    });

    await user.click(screen.getByRole("button", { name: "Я зберіг, закрити" }));
    expect(screen.queryByText("whsec_one_time_secret_value")).not.toBeInTheDocument();
  });

  it("shows server validation errors", async () => {
    installMockApi({ ...asRole("operator") });
    const fetchSpy = vi.mocked(globalThis.fetch);
    const original = fetchSpy.getMockImplementation()!;
    fetchSpy.mockImplementation(async (input, init) => {
      if (String(input) === "/api/v1/endpoints" && init?.method === "POST") {
        return new Response(JSON.stringify({ code: "validation_error", message: "url must not point to a local or private network" }), { status: 422 });
      }
      return original(input, init);
    });
    const user = userEvent.setup();
    renderApp("/endpoints");
    await user.click(await screen.findByRole("button", { name: "Нова підписка" }));
    await user.type(screen.getByLabelText(/Адреса отримувача/), "http://127.0.0.1/hook");
    await user.type(screen.getByLabelText("Типи подій"), "a");
    await user.click(screen.getByRole("button", { name: "Створити" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("local or private network");
  });
});

describe("deliveries", () => {
  it("filters by status from the URL", async () => {
    installMockApi({
      ...asRole("viewer"),
      deliveries: [makeDelivery({ id: 1, status: "delivered" }), makeDelivery({ id: 2, status: "dead", event_type: "invoice.created" })],
    });
    renderApp("/deliveries?status=dead");
    expect(await screen.findByText("invoice.created")).toBeInTheDocument();
    expect(screen.queryByText("order.paid")).not.toBeInTheDocument();
  });

  it("lets an operator retry a dead delivery after confirmation", async () => {
    const state = installMockApi({ ...asRole("operator"), deliveries: [makeDelivery()] });
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
    const user = userEvent.setup();
    renderApp("/deliveries/5");
    await user.click(await screen.findByRole("button", { name: "Повторити вручну" }));
    expect(confirm).toHaveBeenCalled();
    await waitFor(() => expect(state.calls.some((call) => call.method === "POST" && call.path === "/api/v1/deliveries/5/retry")).toBe(true));
    // після повтору доставка в черзі, тож кнопка зникає
    await waitFor(() => expect(screen.queryByRole("button", { name: "Повторити вручну" })).not.toBeInTheDocument());
  });

  it("does not retry when the confirmation is declined", async () => {
    const state = installMockApi({ ...asRole("operator"), deliveries: [makeDelivery()] });
    vi.spyOn(window, "confirm").mockReturnValue(false);
    const user = userEvent.setup();
    renderApp("/deliveries/5");
    await user.click(await screen.findByRole("button", { name: "Повторити вручну" }));
    expect(state.calls.some((call) => call.path.endsWith("/retry"))).toBe(false);
  });

  it("offers no retry to viewers or for delivered deliveries, and shows attempts and payload", async () => {
    installMockApi({ ...asRole("viewer"), deliveries: [makeDelivery()] });
    const first = renderApp("/deliveries/5");
    expect(await screen.findByRole("heading", { name: "Доставка №5" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Повторити вручну" })).not.toBeInTheDocument();
    const attempts = within(screen.getByRole("table"));
    expect(attempts.getByText("boom")).toBeInTheDocument();
    expect(screen.getByText(/"order": 42/)).toBeInTheDocument();
    first.unmount();

    installMockApi({ ...asRole("operator"), deliveries: [makeDelivery({ status: "delivered" })] });
    renderApp("/deliveries/5");
    await screen.findByRole("heading", { name: "Доставка №5" });
    expect(screen.queryByRole("button", { name: "Повторити вручну" })).not.toBeInTheDocument();
  });

  it("shows a not found message for an unknown delivery", async () => {
    installMockApi({ ...asRole("operator") });
    renderApp("/deliveries/99");
    expect(await screen.findByRole("alert")).toHaveTextContent("delivery not found");
  });
});
