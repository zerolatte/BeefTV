import { expect, test } from "bun:test";
import { existsSync } from "node:fs";
import { mkdir, mkdtemp, unlink, rmdir } from "node:fs/promises";
import { join } from "node:path";
import { INSTITUTE_RIDGE_PATH } from "../src/pages/platform/institute-ridge";

// 浏览器协议交给 Node，规避 Windows 上 Bun 的调试管道与 WebSocket 兼容问题。
test("登录场景浏览器行为", async () => {
    const build = await Bun.build({ entrypoints: [import.meta.dir + "/../src/pages/platform/login-scene-animation.ts"], target: "browser" });
    if (!build.success) throw new Error(build.logs.join("\n"));
    const script = await build.outputs[0].text();
    const server = Bun.serve({ port: 0, fetch(request) {
        if (new URL(request.url).pathname === "/animation.js") return new Response(script, { headers: { "Content-Type": "text/javascript" } });
        return new Response(`<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><style>
            body { margin: 0; background: #060d1b; } #interaction { width: 600px; height: 400px; }
            #stage { width: 600px; height: 300px; } canvas { width: 100%; height: 100%; --login-cyan: #75e5ef; --login-scene-blue: #279efb; --login-ink: #eaf3ff; }
            svg { position: absolute; width: 1px; height: 1px; } .spacer { height: 1500px; }
        </style></head><body><section id="interaction"><div id="stage"><svg><path id="ridge" d="${INSTITUTE_RIDGE_PATH}" /></svg><canvas></canvas></div></section><div class="spacer"></div>
        <script type="module">
            import { createLoginSceneAnimation } from '/animation.js';
            const canvas = document.querySelector('canvas');
            window.drawTimes = [];
            const clear = CanvasRenderingContext2D.prototype.clearRect;
            CanvasRenderingContext2D.prototype.clearRect = function(...args) { if (this.canvas === canvas) window.drawTimes.push(performance.now()); return clear.apply(this, args); };
            if (location.search.includes('unavailable')) canvas.getContext = () => null;
            window.control = createLoginSceneAnimation({ canvas, ridge: document.querySelector('#ridge'), stage: document.querySelector('#stage'), interaction: document.querySelector('#interaction'), paused: false, onStateChange: value => document.body.dataset.motion = value });
            window.ready = true;
        </script></body></html>`, { headers: { "Content-Type": "text/html" } });
    } });
    const cache = join(import.meta.dir, "../.playwright");
    await mkdir(cache, { recursive: true });
    const directory = await mkdtemp(join(cache, "login-animation-"));
    const file = join(directory, "runner.mjs");
    try {
        const runner = await Bun.build({ entrypoints: [import.meta.dir + "/helpers/login-scene-browser.ts"], target: "node", packages: "external" });
        if (!runner.success) throw new Error(runner.logs.join("\n"));
        await Bun.write(file, await runner.outputs[0].text());
        const result = Bun.spawn(["node", "--test", file], { env: { ...process.env, LOGIN_SCENE_TEST_ORIGIN: server.url.toString() }, stdout: "pipe", stderr: "pipe" });
        const [stdout, stderr, exitCode] = await Promise.all([new Response(result.stdout).text(), new Response(result.stderr).text(), result.exited]);
        if (stdout) console.log(stdout);
        if (stderr) console.error(stderr);
        expect(exitCode).toBe(0);
    } finally {
        server.stop(true);
        if (existsSync(file)) await unlink(file);
        await rmdir(directory);
    }
}, 60_000);
