import { chromium } from "playwright";
import { spawn } from "node:child_process";
import { existsSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createServer } from "node:net";

// 使用独立配置目录和 TCP 调试连接，避开 Windows 的浏览器管道启动问题。
const executable = [process.env.CHROME_PATH, chromium.executablePath(), "C:/Program Files/Google/Chrome Dev/Application/chrome.exe"].find(path => path && existsSync(path));
if (!executable) throw new Error("未安装测试浏览器，请设置 CHROME_PATH");
const reservation = createServer();
await new Promise(resolve => reservation.listen(0, "127.0.0.1", resolve));
const port = reservation.address().port;
await new Promise(resolve => reservation.close(resolve));
const profile = mkdtempSync(join(tmpdir(), "beeftv-production-browser-"));
const child = spawn(executable, ["--headless=new", `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`, "--no-first-run", "--no-default-browser-check", ...(process.platform === "linux" ? ["--no-sandbox"] : []), "about:blank"], { windowsHide: true, stdio: "ignore" });
process.on("SIGTERM", () => { child.kill(); process.exit(); });
child.on("error", error => { console.error(error.message); process.exit(1); });
const endpoint = `http://127.0.0.1:${port}`;
let ready = false;
for (let attempt = 0; attempt < 90; attempt++) {
    try { if ((await fetch(`${endpoint}/json/version`)).ok) { ready = true; break; } } catch {}
    if (child.exitCode !== null) throw new Error(`测试浏览器退出：${child.exitCode}`);
    await new Promise(resolve => setTimeout(resolve, 500));
}
if (!ready) { child.kill(); throw new Error("测试浏览器调试端口未就绪"); }
console.log(endpoint);
