import { readdir, readFile } from "node:fs/promises";

const build = await Bun.build({
    entrypoints: [import.meta.dir + "/chapter-asset-extraction-harness.tsx"],
    target: "browser",
    plugins: [{ name: "source-alias", setup(builder) {
        // 模型图标的 Vite glob 与状态条行为无关，沿用其他产品夹具的图标替身。
        builder.onResolve({ filter: /^@\/components\/model-logo$/ }, () => ({ path: "model-logo", namespace: "test-icons" }));
        builder.onLoad({ filter: /.*/, namespace: "test-icons" }, () => ({ contents: "export function ModelLogo() { return null; }", loader: "js" }));
        builder.onResolve({ filter: /^@\// }, args => ({ path: Bun.resolveSync("../../src/" + args.path.slice(2), import.meta.dir) }));
        builder.onResolve({ filter: /\?url$/ }, args => ({ path: args.path, namespace: "test-url" }));
        builder.onLoad({ filter: /.*/, namespace: "test-url" }, () => ({ contents: "export default ''", loader: "js" }));
        builder.onLoad({ filter: /\.(css|svg|png|jpe?g|woff2?)$/ }, () => ({ contents: "export default ''", loader: "js" }));
    } }],
    define: { "process.env.NODE_ENV": '"production"', "import.meta.env": '{"DEV":false,"PROD":true,"MODE":"production","VITE_CANVAS_BACKEND_URL":"/api"}' },
});
if (!build.success) throw new Error(build.logs.join("\n"));
const script = await build.outputs.find(output => output.path.endsWith(".js"))!.text();
const staticPath = import.meta.dir + "/../../dist/static";
const stylesheet = (await readdir(staticPath)).find(name => /^index-.*\.css$/.test(name));
const css = stylesheet ? await readFile(staticPath + "/" + stylesheet, "utf8") : "";
const server = Bun.serve({ hostname: "127.0.0.1", port: Number(process.env.CHAPTER_STATUS_TEST_PORT || 0), fetch(request) {
    const path = new URL(request.url).pathname;
    if (path === "/harness.js") return new Response(script, { headers: { "Content-Type": "text/javascript" } });
    if (path === "/style.css") return new Response(css, { headers: { "Content-Type": "text/css" } });
    return new Response('<meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/style.css"><div id="root"></div><script type="module" src="/harness.js"></script>', { headers: { "Content-Type": "text/html" } });
} });
console.log(`章节资产状态回归页面：${server.url}`);
