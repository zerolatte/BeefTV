import { afterAll, beforeAll, expect, test } from "bun:test";
import type { BunPlugin } from "bun";
import { existsSync, mkdirSync } from "node:fs";
import { chromium, type Browser, type Page } from "playwright";
import { compileAppGlobalsStyles, readAppWorkspaceProductSource } from "./helpers/app-styles";

let browser: Browser;
let page: Page;
let server: ReturnType<typeof Bun.serve>;
let scenario = "ready";
let projectReads = 0;
let writes = 0;
const pageErrors: string[] = [];
const summaries = ["雨夜来信", "一封迟到的信与一段尚未结束的旅程".repeat(3), "旧时光", "新的故事"].map((name, index) => ({
    project: { id: "drama-" + index, name, status: index === 2 ? "archived" : "active", aspectRatio: "9:16", updatedAt: "2026-12-04T00:00:00Z", coverResourceId: index === 3 ? "missing-cover" : undefined },
    unitCount: index === 3 ? 0 : 4,
    completedUnitCount: index === 1 ? 4 : index === 3 ? 0 : 1,
    canvasCount: 1,
    assetCount: 2,
}));

beforeAll(async () => {
    const plugin: BunPlugin = {
        name: "首页测试依赖",
        setup(builder) {
            builder.onResolve({ filter: /^@\// }, (args) => ({ path: Bun.resolveSync("../src/" + args.path.slice(2), import.meta.dir) }));
            builder.onLoad({ filter: /\.(css|svg|png|jpe?g|gif|webp|woff2?)$/ }, () => ({ contents: "export default ''", loader: "js" }));
        },
    };
    const build = await Bun.build({
        entrypoints: [import.meta.dir + "/fixtures/home-dashboard-harness.tsx"],
        plugins: [plugin],
        target: "browser",
        define: {
            "import.meta.env.DEV": "true",
            "import.meta.env.PROD": "false",
            "import.meta.env.MODE": '"development"',
            "import.meta.env.VITE_CANVAS_BACKEND_URL": '"/api"',
            "process.env.NODE_ENV": '"development"',
        },
    });
    if (!build.success) throw new Error(build.logs.join("\n"));
    const script = await build.outputs[0].text();
    const css = [await compileAppGlobalsStyles(), readAppWorkspaceProductSource(), await Bun.file(import.meta.dir + "/../src/pages/home/home-dashboard.css").text()].join("\n");
    server = Bun.serve({
        port: 0,
        async fetch(request) {
            const url = new URL(request.url);
            if (url.pathname === "/harness.js") return new Response(script, { headers: { "Content-Type": "text/javascript" } });
            if (url.pathname === "/style.css") return new Response(css, { headers: { "Content-Type": "text/css" } });
            if (url.pathname === "/api/projects") {
                projectReads++;
                if (request.method !== "GET") writes++;
                if (url.searchParams.get("pageSize") !== "4" || url.searchParams.get("page") !== "1") return new Response("分页参数不正确", { status: 400 });
                if (scenario === "loading") await Bun.sleep(1000);
                if (scenario === "error") return Response.json({ code: 500, data: null, msg: "暂不可用" }, { status: 500 });
                return Response.json({ code: 0, data: { projects: scenario === "empty" ? [] : summaries, total: summaries.length, page: 1, pageSize: 4, hasMore: false } });
            }
            if (url.pathname.startsWith("/api/")) return new Response("不存在", { status: 404 });
            return new Response(
                '<html><head><meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/style.css"><style>html,body,#root{height:100%;margin:0}#root{min-width:0}</style></head><body><div id="root" class="app-user-workspace app-product-workspace app-institute-workspace"></div><script>globalThis.Bun={}</script><script type="module" src="/harness.js"></script></body></html>',
                { headers: { "Content-Type": "text/html" } },
            );
        },
    });
    const executablePath = [process.env.CHROME_PATH, "C:/Program Files/Google/Chrome/Application/chrome.exe", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"].find((p): p is string => Boolean(p && existsSync(p)));
    browser = await chromium.launch({ headless: true, executablePath, timeout: 15_000 });
    page = await browser.newPage();
    page.on("pageerror", (e) => pageErrors.push(e.message));
}, 60_000);

afterAll(async () => {
    await browser?.close();
    server?.stop(true);
});
async function open(state = "ready") {
    scenario = state;
    // 每个场景使用独立浏览器存储，避免上一场景的画布缓存覆盖夹具。
    await page.close();
    page = await browser.newPage();
    page.on("pageerror", (e) => pageErrors.push(e.message));
    await page.goto(server.url + "?scenario=" + state);
    await page.getByRole("heading", { name: "短剧工作流", exact: true }).waitFor();
    if (state === "error") await page.getByRole("alert").waitFor();
    else if (state === "empty") await page.getByText("开始你的第一部短剧").waitFor();
    else if (state !== "loading") await page.locator("progress").first().waitFor();
}

async function expectDestination(path: string) {
    await page.waitForFunction((expected) => document.querySelector('[data-testid="destination"]')?.textContent === expected, path);
    expect(await page.getByTestId("destination").textContent()).toBe(path);
}

test("首页按摘要展示短剧进度与最近八张画布，入口导航正确且不产生写入", async () => {
    await open();
    const dramas = page.getByRole("region", { name: "最近短剧项目" });
    const canvases = page.getByRole("region", { name: "最近画布" });
    expect(await dramas.locator(".beeftv-recent-card").count()).toBe(4);
    expect(await canvases.locator(".beeftv-recent-card").count()).toBe(8);
    expect(await dramas.locator("progress").evaluateAll((nodes) => nodes.map((n) => (n as HTMLProgressElement).value))).toEqual([25, 100, 25, 0]);
    expect(await dramas.getByText("已归档", { exact: true }).count()).toBe(1);
    expect(await dramas.getByText("准备故事", { exact: true }).count()).toBe(1);
    await dramas.getByText("封面暂不可用").waitFor();
    expect(await canvases.locator(".beeftv-recent-card").first().getAttribute("href")).toBe("/canvas/canvas-0");
    for (const [name, path] of [
        ["创建短剧项目", "/projects?create=1"],
        ["新建画布创作", "/canvas?mode=new"],
        ["查看全部短剧项目", "/projects"],
        ["查看全部画布", "/canvas"],
    ]) {
        await page.getByRole("link", { name, exact: true }).click();
        await expectDestination(path);
    }
    const tools = page.getByRole("navigation", { name: "创作能力" });
    expect(await tools.locator("a").count()).toBe(5);
    for (const [name, path] of [
        ["图片生成", "/canvas?mode=new&add=image"],
        ["视频生成", "/canvas?mode=new&add=video"],
        ["音频生成", "/canvas?mode=new&add=audio"],
        ["3D 导演台", "/canvas?mode=new&start=director"],
        ["资产库", "/assets"],
    ]) {
        await tools.getByRole("link", { name: new RegExp(name) }).click();
        await expectDestination(path);
    }
    await dramas.locator(".beeftv-recent-card").first().click();
    await expectDestination("/projects/drama-0/overview");
    await canvases.locator(".beeftv-recent-card").first().click();
    await expectDestination("/canvas/canvas-0");
    expect(writes).toBe(0);
    expect(pageErrors).toEqual([]);
}, 30_000);

test("加载、空态与错误独立呈现，重试恢复短剧列表", async () => {
    await open("loading");
    expect(await page.getByRole("status", { name: "正在加载最近短剧项目" }).count()).toBe(1);
    expect(await page.getByRole("region", { name: "最近画布" }).locator(".beeftv-recent-card").count()).toBe(8);
    await open("empty");
    expect(await page.getByText("开始你的第一部短剧").count()).toBe(1);
    expect(await page.getByText("给灵感一张自由画布").count()).toBe(1);
    await open("error");
    expect(await page.getByRole("alert").count()).toBe(1);
    expect(await page.getByRole("region", { name: "最近画布" }).locator(".beeftv-recent-card").count()).toBe(8);
    const before = projectReads;
    scenario = "ready";
    await page.getByRole("button", { name: "重新加载" }).click();
    await page.getByRole("alert").waitFor({ state: "detached" });
    await page.locator("progress").first().waitFor();
    expect(projectReads).toBe(before + 1);
}, 30_000);

test("明暗主题和五档窗口无横向溢出，卡片尺寸可读", async () => {
    await open();
    for (const dark of [false, true]) {
        await page.evaluate((d) => document.documentElement.classList.toggle("dark", d), dark);
        for (const width of [1920, 1440, 1024, 720, 390]) {
            await page.setViewportSize({ width, height: 1000 });
            const layout = await page.evaluate(() => {
                const main = document.querySelector<HTMLElement>(".beeftv-home")!;
                const card = document.querySelector<HTMLElement>(".beeftv-recent-card")!;
                const grid = document.querySelector<HTMLElement>(".beeftv-recent-grid")!;
                return { overflow: main.scrollWidth - main.clientWidth, bodyOverflow: document.body.scrollWidth - innerWidth, cardWidth: card.getBoundingClientRect().width, columns: getComputedStyle(grid).gridTemplateColumns.split(" ").length };
            });
            expect(layout.overflow).toBeLessThanOrEqual(1);
            expect(layout.bodyOverflow).toBeLessThanOrEqual(1);
            expect(layout.cardWidth).toBeGreaterThan(200);
            expect(layout.columns).toBe(width > 1100 ? 4 : width > 480 ? 2 : 1);
        }
        const contrasts = await page.evaluate(() => {
            const luminance = (rgb: number[]) =>
                rgb
                    .slice(0, 3)
                    .map((c) => c / 255)
                    .map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
                    .reduce((sum, c, i) => sum + c * [0.2126, 0.7152, 0.0722][i], 0);
            return [".beeftv-home-action.is-primary", ".beeftv-capability small", ".beeftv-recent-meta time"].map((selector) => {
                const element = document.querySelector(selector)!;
                const foreground = getComputedStyle(element).color;
                let parent: Element | null = element;
                let background = "";
                while (parent) {
                    background = getComputedStyle(parent).backgroundColor;
                    if (background !== "rgba(0, 0, 0, 0)") break;
                    parent = parent.parentElement;
                }
                const a = luminance(foreground.match(/[\d.]+/g)!.map(Number));
                const b = luminance(background.match(/[\d.]+/g)!.map(Number));
                return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
            });
        });
        contrasts.forEach((contrast) => expect(contrast).toBeGreaterThan(4.5));
    }
    // 模拟展开和折叠侧栏后的可用宽度，首页按内容容器重排。
    await page.setViewportSize({ width: 1280, height: 1000 });
    for (const sidebarWidth of [240, 64, 0]) {
        const overflow = await page.evaluate((width) => {
            document.getElementById("root")!.style.width = `calc(100% - ${width}px)`;
            const main = document.querySelector<HTMLElement>(".beeftv-home")!;
            return main.scrollWidth - main.clientWidth;
        }, sidebarWidth);
        expect(overflow).toBeLessThanOrEqual(1);
    }
    await page.getByRole("link", { name: "新建画布创作" }).focus();
    expect(await page.locator(":focus-visible").count()).toBe(1);
    await page.setViewportSize({ width: 1440, height: 1100 });
    await page.evaluate(() => {
        document.documentElement.classList.remove("dark");
        document.querySelector(".beeftv-home")!.scrollTop = 0;
    });
    if (process.env.HOME_SCREENSHOT_DIR) {
        mkdirSync(process.env.HOME_SCREENSHOT_DIR, { recursive: true });
        await page.screenshot({ path: process.env.HOME_SCREENSHOT_DIR + "/home-light.png" });
        await page.evaluate(() => document.documentElement.classList.add("dark"));
        await page.screenshot({ path: process.env.HOME_SCREENSHOT_DIR + "/home-dark.png" });
        await page.setViewportSize({ width: 390, height: 1000 });
        await page.screenshot({ path: process.env.HOME_SCREENSHOT_DIR + "/home-mobile.png" });
    }
}, 30_000);
