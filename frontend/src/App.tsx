import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { apiFetch, tokenStore } from "./api/client";
import type { Me } from "./api/types";
import LoginPage from "./pages/LoginPage";
import DashboardPage from "./pages/DashboardPage";
import NewShipmentPage from "./pages/NewShipmentPage";

export default function App() {
  const [loggedIn, setLoggedIn] = useState(() => !!tokenStore.get());
  const [page, setPage] = useState<"dashboard" | "new">("dashboard");

  const me = useQuery({
    queryKey: ["me"],
    queryFn: () => apiFetch<Me>("/api/me"),
    enabled: loggedIn,
    retry: false,
  });

  if (!loggedIn) return <LoginPage onLoggedIn={() => setLoggedIn(true)} />;
  if (me.isLoading) return <p className="p-6">載入中…</p>;
  if (me.isError) {
    tokenStore.clear();
    return <LoginPage onLoggedIn={() => setLoggedIn(true)} />;
  }

  const workspaceId = me.data?.workspaces[0]?.id;
  if (!workspaceId) return <p className="p-6">還沒有工作區</p>;
  if (page === "new")
    return (
      <NewShipmentPage
        workspaceId={workspaceId}
        onDone={() => setPage("dashboard")}
        onCancel={() => setPage("dashboard")}
      />
    );
  return (
    <DashboardPage workspaceId={workspaceId} onNew={() => setPage("new")} />
  );
}
