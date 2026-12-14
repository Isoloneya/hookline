import { NavLink, Outlet } from "react-router-dom";

import { useAuth } from "../auth/AuthContext";
import { ROLE_LABELS, isAdmin } from "../lib/format";

export function Layout() {
  const { user, logout } = useAuth();
  const links: [string, string][] = [
    ["/", "Огляд"],
    ["/endpoints", "Підписки"],
    ["/deliveries", "Доставки"],
  ];
  if (isAdmin(user?.role)) {
    links.push(["/api-keys", "API-ключі"], ["/users", "Користувачі"], ["/audit", "Журнал дій"]);
  }

  return (
    <div className="shell">
      <header className="topbar">
        <strong className="brand">Hookline</strong>
        <nav aria-label="Основна навігація">
          {links.map(([to, label]) => (
            <NavLink key={to} to={to} end={to === "/"}>
              {label}
            </NavLink>
          ))}
        </nav>
        <div className="who">
          <span>
            {user?.email} · {user ? ROLE_LABELS[user.role] : ""}
          </span>
          <button type="button" className="secondary" onClick={() => void logout()}>
            Вийти
          </button>
        </div>
      </header>
      <main className="content">
        <Outlet />
      </main>
    </div>
  );
}
