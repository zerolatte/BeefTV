const { chromium } = require('playwright');
const { existsSync, readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const assert = require('node:assert/strict');

(async () => {
    const script = readFileSync(resolve(process.argv[2], 'app.js'), 'utf8');
    const css = readFileSync(resolve(process.argv[2], 'app.css'), 'utf8');
    const executablePath = [process.env.CHROME_PATH, process.argv[3], '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', 'C:/Program Files/Google/Chrome/Application/chrome.exe', 'C:/Program Files/Google/Chrome Dev/Application/chrome.exe'].find(p => p && existsSync(p));
    const browser = await chromium.launch({ executablePath, headless: true, timeout: 20000 });
    try {
        for (const theme of ['light', 'dark']) for (const width of [1280, 390]) {
            const page = await browser.newPage({ viewport: { width, height: 844 } });
            let settled = false, failed = false, reads = 0;
            const errors = [];
            page.on('pageerror', error => errors.push(error.message));
            try {
                await page.route('http://credit-history.test/**', async route => {
                    const url = new URL(route.request().url());
                    if (url.pathname === '/app.js') return route.fulfill({ contentType: 'text/javascript', body: script });
                    if (url.pathname === '/app.css') return route.fulfill({ contentType: 'text/css', body: css });
                    if (url.pathname === '/api/credits') return route.fulfill({ json: { code: 0, data: { available: 10, frozen: settled ? 0 : 6 } } });
                    if (url.pathname === '/api/credits/ledger') {
                        reads++;
                        return route.fulfill({ status: failed ? 503 : 200, json: failed ? { code: 503, msg: '流水暂时无法读取' } : { code: 0, data: { total: 3, items: [
                            { id: 'task:one', taskId: 'one', kind: 'generation', state: settled ? 'settled' : 'reserved', reserved: 6, amount: settled ? -2 : 0, refunded: settled ? 4 : 0, reason: settled ? '按已持久化有效产出结算' : '', createdAt: '2026-01-01T00:00:00Z' },
                            { id: 'task:two', kind: 'generation', state: 'settled', reserved: 2, amount: 0, refunded: 2, reason: '保留的历史依据', createdAt: '2026-01-01T00:00:00Z' },
                            { id: 'adjust:one', kind: 'adjust', state: 'settled', reserved: 0, amount: 10, refunded: 0, reason: '积分发放', createdAt: '2026-01-01T00:00:00Z' },
                        ] } } });
                    }
                    return route.fulfill({ contentType: 'text/html', body: '<!doctype html><meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/app.css"><div id="root"></div><script type="module" src="/app.js"></script>' });
                });
                await page.clock.install();
                await page.goto(`http://credit-history.test/?${theme}`);
                const row = page.locator('tr[data-row-key="task:one"]');
                await row.getByText('预占 6', { exact: true }).waitFor();
                assert.equal(await page.locator('tr[data-row-key]').count(), 3);
                assert.match(await row.innerText(), /待自动结算/);
                assert.match(await page.locator('tr[data-row-key="adjust:one"]').innerText(), /\+10/);
                assert.match(await page.locator('tr[data-row-key="task:two"]').innerText(), /预占 2，退回 2/);
                settled = true;
                const before = reads;
                await page.clock.runFor(10100);
                await row.getByText('已结算', { exact: true }).waitFor();
                assert(reads > before);
                assert.match(await row.innerText(), /-2/);
                assert.match(await row.innerText(), /预占 6，退回 4/);
                assert.equal(await page.locator('tr[data-row-key]').count(), 3);
                assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth));
                if (process.env.CREDIT_SCREENSHOT_DIR) await page.screenshot({ path: resolve(process.env.CREDIT_SCREENSHOT_DIR, `history-${theme}-${width}.png`) });
                failed = true;
                await page.clock.runFor(10100);
                await page.getByRole('alert').getByText('流水暂时无法读取', { exact: true }).waitFor();
                failed = false;
                await page.getByRole('button', { name: /重\s*试/ }).click();
                await page.getByRole('alert').waitFor({ state: 'hidden' });
                assert.deepEqual(errors, []);
                console.log(`${theme} ${width}：单条流水、自动刷新、退款说明、错误重试通过`);
            } finally { await page.close(); }
        }
    } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
