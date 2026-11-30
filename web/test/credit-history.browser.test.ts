import { expect, test } from "bun:test";
import { existsSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { resolve } from "node:path";
import { spawnSync } from "node:child_process";
import { chromium } from "playwright";
import { compileAppGlobalsStyles, readAppWorkspaceProductSource } from "./helpers/app-styles";

test("积分流水明暗主题、窄窗口、原记录结算刷新及错误重试", async () => {
    const output = mkdtempSync(resolve(tmpdir(), "credit-history-"));
    try {
        const build = await Bun.build({ entrypoints: [import.meta.dir + "/fixtures/credit-history-harness.tsx"], target: "browser", define: { "import.meta.env": "{}", "process.env.NODE_ENV": '"production"' }, plugins: [{ name: "source-alias", setup(builder) {
            builder.onResolve({ filter: /^@\// }, args => ({ path: Bun.resolveSync(resolve(import.meta.dir, "../src", args.path.slice(2)), import.meta.dir) }));
        } }] });
        if (!build.success) throw new Error(build.logs.join("\n"));
        writeFileSync(resolve(output, "app.js"), await build.outputs.find(item => item.path.endsWith(".js"))!.text());
        writeFileSync(resolve(output, "app.css"), [await compileAppGlobalsStyles(), readAppWorkspaceProductSource(), ...await Promise.all(build.outputs.filter(item => item.path.endsWith(".css")).map(item => item.text()))].join("\n"));
        // Node 承载浏览器进程，避免 Windows 下 Bun 调试管道连接挂起。
        const bundledBrowser = chromium.executablePath();
        const result = spawnSync("node", [resolve(import.meta.dir, "fixtures/credit-history-browser.cjs"), output, existsSync(bundledBrowser) ? bundledBrowser : ""], { stdio: "inherit", windowsHide: true, timeout: 90000 });
        if (result.error) throw result.error;
        expect(result.status).toBe(0);
    } finally { rmSync(output, { recursive: true, force: true }); }
}, 120000);
