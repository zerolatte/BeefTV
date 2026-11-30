import { createRoot } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { App, ConfigProvider } from "antd";
import { getAntThemeConfig } from "@/lib/app-theme";
import { applySkinTheme } from "@/lib/skin-themes";
import CreditsPage from "@/pages/platform/credits";

const dark = location.search.includes("dark");
document.documentElement.classList.toggle("dark", dark);
applySkinTheme("classic", dark ? "dark" : "light");
const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
createRoot(document.getElementById("root")!).render(
    <ConfigProvider theme={getAntThemeConfig(dark, "classic")}>
        <App><QueryClientProvider client={client}><CreditsPage /></QueryClientProvider></App>
    </ConfigProvider>,
);
