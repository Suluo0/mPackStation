// Invoked from TestWorkbenchRecipeRoundTrip. No TCP listener or browser profile.
import assert from 'node:assert/strict';
import {existsSync} from 'node:fs';
import {readFile} from 'node:fs/promises';
import {createInterface} from 'node:readline';
import {extname} from 'node:path';
import {chromium} from 'playwright-core';

const pack = process.argv[2];
const origin = 'https://workbench.test';
const chrome = process.env.MPACK_CHROME_PATH ?? [
  'C:/Program Files/Google/Chrome/Application/chrome.exe',
  'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
  '/usr/bin/chromium', '/usr/bin/google-chrome', '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
].find(existsSync);
const browser = await chromium.launch({headless: true, executablePath: chrome});
const lines = createInterface({input: process.stdin});
const pending = [];
lines.on('line', line => pending.shift()(JSON.parse(line)));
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
    if (!path.startsWith('/api/packs/'+pack+'/catalog/') && !path.startsWith('/api/packs/'+pack+'/project-files/')) {
      if (path === '/api/readyz') return route.fulfill({json:{status:'ready',db:true}});
      return route.fulfill({json:{items:[],packs:[],total:0,next_cursor:null}});
    }
    const headers = Object.fromEntries(Object.entries(request.headers()).filter(([k]) =>
      ['content-type','idempotency-key','if-match','accept'].includes(k)));
    const response = new Promise(resolve => pending.push(resolve));
    process.stdout.write(JSON.stringify({path:path+url.search,method:request.method(),body:request.postData(),headers})+'\n');
    const {status,body,type} = await response;
    await route.fulfill({status,body:Buffer.from(body ?? '', 'base64'),contentType:type || undefined});
  });
  const definition = page.getByLabel('配方定义', {exact:true});
  const choose = async () => {
    await page.locator('.ire-row').filter({hasText:'minecraft:iron_block'}).click();
    return JSON.parse(await definition.inputValue());
  };
  await page.goto(origin+'/?pack='+pack+'&item=minecraft:iron_block&mode=index&panel=0');
  await page.locator('.eh-lens').filter({hasText:/魔改|编辑/}).click();
  const original = await choose();
  assert.equal(original.key['#'].item, 'minecraft:iron_ingot');
  const changed = structuredClone(original);
  changed.key['#'].item = 'minecraft:diamond';
  changed.result.count = 2;
  const button = name => page.getByRole('button', {name,exact:true});
  await definition.fill('{');
  await button('保存项目配方').click();
  await page.locator('.ire-error').waitFor();
  await definition.fill(JSON.stringify(changed,null,2));
  await button('保存项目配方').click();
  await page.getByText('项目配方已保存，目录将自动更新。').waitFor();
  await page.reload();
  assert.deepEqual(await choose(),changed);
  await button('移除项目覆盖').click();
  await button('保留').click();
  assert.deepEqual(JSON.parse(await definition.inputValue()),changed);
  await button('移除项目覆盖').click();
  await button('移除').click();
  await page.getByText('项目配方覆盖已移除，目录将自动更新。').waitFor();
  await page.reload();
  assert.deepEqual(await choose(),original);
  assert.equal(await button('移除项目覆盖').count(),0);
  assert.deepEqual(errors,[]);
} catch (err) {
  console.error(errors, (await page.locator('body').innerText()).slice(-1300));
  throw err;
} finally {
  lines.close();
  await browser.close();
}
