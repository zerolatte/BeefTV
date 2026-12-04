import { createRoot } from "react-dom/client";
import { BrowserRouter, useLocation } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import HomePage from "../../src/pages/home";
import { useUserStore } from "../../src/stores/use-user-store";
import { useCanvasStore } from "../../src/stores/canvas/use-canvas-store";
import { setWorkspaceCapabilitySnapshot } from "../../src/services/workspace-mode";

const scenario = new URLSearchParams(location.search).get("scenario") || "ready";
setWorkspaceCapabilitySnapshot({ contractVersion: 1, profile: "platform", capabilities: { localAssets: true, providerCalls: true } });
useUserStore.setState({ hydrated: true, storageMode: "local", user: { id: "home-test", username: "home-test", displayName: "首页验证", role: "user", status: "active" } });
useCanvasStore.setState({
    hydrated: true,
    projects:
        scenario === "empty"
            ? []
            : Array.from({ length: 10 }, (_, index) => ({
                  id: "canvas-" + index,
                  title: index === 0 ? "雨夜来信 · 第一幕分镜与场景探索" : "画布 " + index,
                  nodes: [],
                  connections: [],
                  chatSessions: [],
                  activeChatId: null,
                  directorScenes: [],
              backgroundMode: "dots" as const,
                  showImageInfo: false,
                  viewport: { x: 0, y: 0, zoom: 1 },
                  revision: 1,
                  createdAt: "2026-12-01T00:00:00Z",
                  updatedAt: new Date(Date.UTC(2026, 11, 4, 12 - index)).toISOString(),
              })),
});
const client = new QueryClient({ defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } } });
function Harness() {
    const location = useLocation();
    return (
        <>
            <output data-testid="destination" hidden>
                {location.pathname + location.search}
            </output>
            <HomePage />
        </>
    );
}
createRoot(document.getElementById("root")!).render(
    <QueryClientProvider client={client}>
        <BrowserRouter>
            <Harness />
        </BrowserRouter>
    </QueryClientProvider>,
);
