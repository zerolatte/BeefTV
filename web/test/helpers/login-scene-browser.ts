import { before, after, test } from "node:test";
import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import { chromium, type Browser, type Page } from "playwright";

let browser: Browser;
before(async () => {
 const executablePath = [process.env.CHROME_PATH, "C:/Program Files/Google/Chrome/Application/chrome.exe", "C:/Program Files/Google/Chrome Dev/Application/chrome.exe", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"].find(path => path && existsSync(path));
 browser = await chromium.launch({ executablePath, headless: true, timeout: 15000 });
});
after(async () => { await browser?.close(); });

async function open(reducedMotion: "reduce" | "no-preference" = "no-preference", width = 1000, suffix = "") {
    const page = await browser.newPage({ viewport: { width, height: 700 }, reducedMotion });
    await page.goto(`${process.env.LOGIN_SCENE_TEST_ORIGIN}${suffix}`);
    await page.waitForFunction(() => (window as any).ready);
    return page;
}
const image = (page: Page) => page.locator("canvas").evaluate(canvas => (canvas as HTMLCanvasElement).toDataURL());
const state = (page: Page) => page.locator("body").getAttribute("data-motion");
const draws = (page: Page) => page.evaluate(() => (window as any).drawTimes.length as number);

test("粒子持续绘制、暂停完全冻结、恢复继续播放", async () => {
    const page = await open();
    try {
        await page.waitForFunction(() => document.body.dataset.motion === "running");
        const first = await image(page);
        await page.waitForTimeout(250);
        assert.notEqual(await image(page), first);
        await page.evaluate(() => (window as any).control.setPaused(true));
        assert.equal(await state(page), "paused");
        const frozen = await image(page), count = await draws(page);
        await page.waitForTimeout(200);
        assert.equal(await image(page), frozen);
        assert.equal(await draws(page), count);
        await page.evaluate(() => (window as any).control.setPaused(false));
        await page.waitForTimeout(100);
        assert.notEqual(await image(page), frozen);
    } finally { await page.close(); }
});

test("鼠标产生视差，离开后归位；触摸布局关闭视差并限制帧率", async () => {
    const page = await open();
    try {
        await page.mouse.move(570, 250);
        await page.waitForTimeout(400);
        const stage = page.locator("#stage");
        assert.notEqual(await stage.evaluate(el => getComputedStyle(el).transform), "matrix(1, 0, 0, 1, 0, 0)");
        await page.mouse.move(800, 500);
        await page.waitForTimeout(900);
        const position = await stage.evaluate(el => { const matrix = new DOMMatrix(getComputedStyle(el).transform); return [matrix.m41, matrix.m42]; });
        assert.ok((Math.abs(position[0])) < .1);
        assert.ok((Math.abs(position[1])) < .1);
        await page.setViewportSize({ width: 390, height: 700 });
        await page.waitForTimeout(100);
        await page.mouse.move(300, 200);
        const start = await draws(page);
        await page.waitForTimeout(500);
        assert.ok((await draws(page) - start) <= 16);
        assert.equal(await stage.evaluate(el => new DOMMatrix(getComputedStyle(el).transform).m41), 0);
    } finally { await page.close(); }
});

test("减少动态效果保持完整静帧，运行时切换偏好生效", async () => {
    const page = await open("reduce");
    try {
        assert.equal(await state(page), "reduced");
        const first = await image(page), count = await draws(page);
        await page.waitForTimeout(200);
        assert.equal(await image(page), first);
        assert.equal(await draws(page), count);
        await page.emulateMedia({ reducedMotion: "no-preference" });
        await page.waitForFunction(() => document.body.dataset.motion === "running");
        await page.waitForTimeout(100);
        assert.notEqual(await image(page), first);
        await page.emulateMedia({ reducedMotion: "reduce" });
        await page.waitForFunction(() => document.body.dataset.motion === "reduced");
    } finally { await page.close(); }
});

test("滚出可视区域、页面隐藏均停帧，返回后恢复", async () => {
    const page = await open();
    try {
        await page.evaluate(() => scrollTo(0, 1000));
        await page.waitForFunction(() => document.body.dataset.motion === "paused");
        const count = await draws(page);
        await page.waitForTimeout(100);
        assert.equal(await draws(page), count);
        await page.evaluate(() => scrollTo(0, 0));
        await page.waitForFunction(() => document.body.dataset.motion === "running");
        await page.evaluate(() => { Object.defineProperty(document, "hidden", { configurable: true, value: true }); document.dispatchEvent(new Event("visibilitychange")); });
        assert.equal(await state(page), "paused");
        const hiddenCount = await draws(page);
        await page.waitForTimeout(100);
        assert.equal(await draws(page), hiddenCount);
        await page.evaluate(() => { delete (document as any).hidden; document.dispatchEvent(new Event("visibilitychange")); });
        await page.waitForFunction(() => document.body.dataset.motion === "running");
    } finally { await page.close(); }
});

test("销毁清除帧循环、观察器及事件；Canvas 不可用回退静态", async () => {
    const page = await open();
    try {
        await page.evaluate(() => (window as any).control.dispose());
        const count = await draws(page);
        await page.setViewportSize({ width: 900, height: 650 });
        await page.mouse.move(100, 100);
        await page.emulateMedia({ reducedMotion: "reduce" });
        await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
        await page.waitForTimeout(150);
        assert.equal(await draws(page), count);
        assert.equal(await page.locator("#stage").evaluate(el => el.style.transform), "");
    } finally { await page.close(); }
    const fallback = await open("no-preference", 1000, "?unavailable");
    try { assert.equal(await state(fallback), "unavailable"); assert.equal(await draws(fallback), 0); }
    finally { await fallback.close(); }
});
