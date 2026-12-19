import assert from 'node:assert/strict';
import {withWorkbench} from './workbench-pipe.mjs';

const pack = process.argv[2];
const forward = (path, method) => method === 'POST'
  ? /^\/api\/launcher\/(launch(-ai-debug)?|install\/[^/]+\/recover)$/.test(path)
  : method === 'GET' && (path === '/api/packs/'+pack+'/run-target' ||
  ['/api/launcher/memory','/api/launcher/installs'].includes(path) || path === '/api/run-sessions' ||
  /^\/api\/run-sessions\/[^/]+\/log$/.test(path) || /^\/api\/tasks(?:\/[^/]+)?$/.test(path));
await withWorkbench(forward, async (page, origin) => {
  const panel = page.locator('aside.tool-panel');
  const log = page.getByRole('region', {name:'运行日志'});
  const launches = [];
  page.on('request', request => {
    const path = new URL(request.url()).pathname;
    if (path.startsWith('/api/launcher/launch')) launches.push(path);
  });
  await page.goto(origin+'/?pack='+pack+'&tool=run&panel=1');
  const recovery = panel.getByRole('button', {name:'恢复安装',exact:true});
  await recovery.waitFor();
  for (const name of [/启动 Minecraft/, 'AI 调试启动']) {
    assert.ok(await panel.getByRole('button', {name}).isDisabled());
  }
  const resumed = page.waitForResponse(r => /^\/api\/launcher\/install\/[^/]+\/recover$/.test(new URL(r.url()).pathname));
  await recovery.click();
  assert.equal((await resumed).status(), 202);
  await page.goto(origin+'/?pack='+pack+'&tool=run&panel=1');
  for (const [mode, name] of [['normal',/启动 Minecraft/],['debug','AI 调试启动']]) {
    await panel.getByRole('button', {name}).click();
    const ready = log.getByText('fixture-ready-'+mode);
    await ready.waitFor();
    await page.getByRole('button', {name:'收起', exact:true}).click();
    await page.getByRole('button', {name:'运行栏', exact:true}).first().click();
    await ready.waitFor();
  }
  assert.deepEqual(launches, ['/api/launcher/launch','/api/launcher/launch-ai-debug']);
});
