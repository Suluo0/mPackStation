// The built workbench talks to the in-process Go router over stdin/stdout.
import assert from 'node:assert/strict';
import {existsSync} from 'node:fs';
import {readFile} from 'node:fs/promises';
import {createInterface} from 'node:readline';
import {extname} from 'node:path';
import {chromium} from 'playwright-core';


export async function withWorkbench(forward, drive) {
  const origin = 'https://workbench.test';
  const chrome = process.env.MPACK_CHROME_PATH ?? [
    'C:/Program Files/Google/Chrome/Application/chrome.exe',
    'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
    '/usr/bin/chromium', '/usr/bin/google-chrome', '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  ].find(existsSync);
  const browser = await chromium.launch({headless: true, executablePath: chrome});
  const lines = createInterface({input: process.stdin});
  // The Go side processes one request then writes the entire response.
  // Windows stdout pipes can block synchronously during a burst of icons,
  // preventing stdin from draining. Keep only one exchange on the wire.
  const pending = [];
  const send = () => process.stdout.write(pending[0].line);
  lines.on('line', line => {
    pending.shift().resolve(JSON.parse(line));
    if (pending.length) send();
  });
  const errors = [];
  const page = await browser.newPage({viewport: {width: 1440, height: 960}});
  page.setDefaultTimeout(8000);
  page.on('pageerror', err => errors.push(err.message));
  try {
    await page.route('**/*', async route => {
      const request = route.request();
      const url = new URL(request.url());
      const path = url.pathname;
      if (url.origin !== origin) return route.abort();
      if (!path.startsWith('/api/')) {
        const file = path === '/' ? '/index.html' : path;
        const type = {'.js':'text/javascript','.css':'text/css','.html':'text/html','.svg':'image/svg+xml'}[extname(file)];
        if (!type) return route.abort();
        return route.fulfill({contentType:type, body:await readFile(new URL('../dist'+file, import.meta.url))});
      }
      if (!forward(path, request.method())) {
        if (path === '/api/readyz') return route.fulfill({json:{status:'ready',db:true}});
        return route.fulfill({json:{items:[],packs:[],total:0,next_cursor:null}});
      }
      const headers = Object.fromEntries(Object.entries(request.headers()).filter(([k]) =>
        ['content-type','idempotency-key','if-match','accept'].includes(k)));
      const line = JSON.stringify({path:path+url.search,method:request.method(),body:request.postData(),headers})+'\n';
      const {status,body,type} = await new Promise(resolve => {
        if (pending.push({line,resolve}) === 1) send();
      });
      await route.fulfill({status,body:Buffer.from(body ?? '', 'base64'),contentType:type || undefined});
    });
    await drive(page, origin);
    assert.deepEqual(errors,[]);
  } catch (err) {
    console.error(errors, (await page.locator('body').innerText()).slice(-1300));
    throw err;
  } finally {
    lines.close();
    await browser.close();
  }
}
