// Production React UI against intercepted HTTP fixtures. No listener, real game,
// application database, or user account is needed.
import assert from 'node:assert/strict';
import {existsSync} from 'node:fs';
import {readFile} from 'node:fs/promises';
import {extname, resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
import {setTimeout as delay} from 'node:timers/promises';
import {chromium} from 'playwright-core';

const dist = process.env.MPACK_ACCEPT_DIST ?? fileURLToPath(new URL('../dist/', import.meta.url));
const candidates = {
  win32: ['C:/Program Files/Google/Chrome/Application/chrome.exe', 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'],
  darwin: ['/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'],
  linux: ['/usr/bin/chromium', '/usr/bin/google-chrome'],
};
const executablePath = process.env.MPACK_CHROME_PATH ?? candidates[process.platform]?.find(existsSync);
const origin = 'http://workbench.test';
const stamp = '2026-11-16T00:00:00.000Z';
const version = 'neoforge-21.1.247';
const instance = 'C:/Fixture/Instances/AE2';
const pack = {
  id: 'qa', name: 'AE2 验收包', iconUrl: null, mcVersion: '1.21.1', loader: 'neoforge', packVersion: '0.1.0',
  modCount: {total: 3, installed: 3, selected: 3}, conflicts: {pending: 0, resolved: 0},
  edits: {recipes: 0, structures: 0, ores: 0, quests: 0}, alerts: {crashes: 0, updatable: 0},
  createdAt: stamp, lastEditedAt: stamp,
};
const steps = {firstPack: true, firstMod: true, curseforgeKey: true, prismAccount: true, launcherReady: true};
const empty = {items: [], next_cursor: null, total: 0};
const memory = {
  total_mb: 32_768, available_mb: 20_000, mod_count: 3, need_mb: 2_048, ceiling_mb: 16_384,
  min_mb: 2_048, recommended_mb: 4_096, max_mb: 8_192, xms_mb: 1_024, jvm_args: [], notes: [],
};
const mime = {'.html': 'text/html', '.css': 'text/css', '.js': 'text/javascript', '.svg': 'image/svg+xml'};
const latestTask = (id, type) => ({
  id, type, title: id === 'recovery-task' ? '恢复安装任务' : '启动 Minecraft',
  packId: pack.id, packName: pack.name, status: 'success', progress: 100, error: null,
  startedAt: stamp, finishedAt: stamp,
});

const browser = await chromium.launch({headless: true, executablePath});
try {
  const page = await browser.newPage({viewport: {width: 1280, height: 850}});
  // This fixture checks the Windows keyboard labels on all CI hosts.
  await page.addInitScript(() => Object.defineProperty(navigator, 'platform', {value: 'Win32'}));
  page.setDefaultTimeout(7_500);
  const errors = [], launchRequests = [], stopRequests = [], recoverRequests = [], exportWrites = [];
  page.on('pageerror', error => errors.push(error.message));
  let scenario = 'bound';
  let onboarding = {...steps};
  let task = null;
  let sessions = [];
  let memoryFails = false;
  let holdDirectory;

  const session = (id, status, overrides = {}) => ({
    id, packId: pack.id, minecraftDir: instance, versionId: version, pid: 4011, status,
    startedAt: 1780000000000 + launchRequests.length * 1000,
    endedAt: status === 'exited' ? 1780000100000 : null, exitCode: status === 'exited' ? 0 : null,
    lineCount: 1, observing: false, ...overrides,
  });

  await page.route('**/*', async route => {
    const request = route.request();
    const url = new URL(request.url());
    const {pathname: path} = url;
    if (url.origin !== origin) return route.abort();
    if (!path.startsWith('/api/')) {
      const filename = path === '/' ? 'index.html' : path.slice(1);
      const body = await readFile(resolve(dist, filename));
      return route.fulfill({contentType: mime[extname(filename)] ?? 'application/octet-stream', body});
    }

    let status = 200;
    let body;
    if (path === '/api/dashboard') body = {packs: [pack], lastEditedPackId: pack.id, todayResolvedCount: 0};
    else if (path === '/api/readyz') body = {status: 'ready', db: true};
    else if (path.endsWith('/catalog/stats')) body = {generation: 'qa-catalog', stale: false, completeness: 'complete', items: 0, recipes: 0, craftableItems: 0};
    else if (path.endsWith('/catalog/status')) body = {sourceRevision: 1, builtRevision: 1, status: 'succeeded', builtAt: 1763000000, lastError: '', warnings: [], stale: false};
    else if (path.endsWith('/catalog/resources')) body = {generation: 'qa-catalog', stale: false, completeness: 'complete', resources: [], nextCursor: '', previousCursor: '', total: 0, locale: 'zh_cn'};
    else if (path.endsWith('/catalog/namespaces')) body = {generation: 'qa-catalog', stale: false, completeness: 'complete', kind: 'item', registry: 'item', prefix: '', nextCursor: '', namespaces: []};
    else if (path === '/api/tasks') body = task ? {...empty, items: [task], total: 1} : empty;
    else if (path === '/api/packs/qa/health') body = {packId: pack.id, mods: 3, installed: 3, pendingWarnings: 0, pendingErrors: 0, healthy: true};
    else if (path === '/api/meta/mc-versions') body = [pack.mcVersion];
    else if (path === '/api/onboarding') body = {steps: onboarding};
    else if (path === '/api/system/health') body = {
      curseforgeKeyConfigured: false, modrinthReachable: true, curseforgeReachable: false,
      storageWritable: true, storageFreeBytes: 99_999_999,
    };
    else if (path === '/api/packs/qa/run-target') {
      const dir = url.searchParams.get('minecraftDir') ?? instance;
      if (dir !== instance && holdDirectory) await holdDirectory;
      body = {
        minecraftDir: dir, source: dir !== instance ? 'selected' : scenario === 'fresh' ? 'default' : 'bound',
        loader: pack.loader, mcVersion: pack.mcVersion, loaderVersion: '21.1.247', launcherReady: scenario !== 'missing',
        // Older Go responses are valid: source=bound with no version field.
        ...(dir === instance && scenario === 'installed' ? {installedVersionId: version} : {}),
        ...(scenario === 'recover' ? {installPending: true, recoverInstallTaskId: 'previous-task'} : {}),
      };
    } else if (path === '/api/launcher/installs') {
      const rows = [{
        id: 'install-qa', minecraftDir: instance, versionId: version, loader: pack.loader, mcVersion: pack.mcVersion,
        packId: pack.id, taskId: 'install-task-qa', installedAt: stamp,
      }];
      body = {installs: url.searchParams.get('minecraftDir') === instance && scenario !== 'fresh' ? rows : []};
    } else if (path === '/api/launcher/memory') {
      if (memoryFails) {
        memoryFails = false;
        status = 503;
        body = {error: {code: 'fixture_memory_busy', message: '暂时无法读取内存建议'}};
      } else body = memory;
    } else if (path === '/api/fs/browse') {
      const dir = url.searchParams.get('path') ?? 'C:/Fixture';
      body = {
        path: dir, parent: dir === 'C:/Fixture' ? '' : 'C:/Fixture',
        directories: dir === 'C:/Fixture' ? [{name: '备选游戏目录', path: 'C:/Fixture/Other'}] : [],
        files: [], suggested: [],
      };
    } else if (path === '/api/export-dirs' && request.method() === 'POST') {
      exportWrites.push(request.postDataJSON());
      status = 400; body = {error: {code: 'fixture_unexpected_write', message: '运行目录不注册成产物目录'}};
    } else if (['/api/launcher/launch', '/api/launcher/launch-ai-debug'].includes(path) && request.method() === 'POST') {
      launchRequests.push({path, input: request.postDataJSON()});
      const id = `run-${launchRequests.length}`;
      task = latestTask(`task-${id}`, 'launcher_launch');
      sessions.unshift(session(id, 'exited'));
      status = 202; body = {taskId: task.id};
    } else if (path === '/api/launcher/install/previous-task/recover' && request.method() === 'POST') {
      recoverRequests.push(path);
      task = latestTask('recovery-task', 'launcher_install');
      scenario = 'installed';
      status = 202; body = {taskId: task.id};
    } else if (path === '/api/run-sessions/recovered/stop' && request.method() === 'POST') {
      stopRequests.push(path);
      body = session('recovered', 'exited');
      sessions = [body];
    } else if (path === '/api/run-sessions') body = {sessions};
    else if (path.startsWith('/api/run-sessions/') && path.endsWith('/log')) {
      const id = path.split('/')[3];
      body = {lines: [{seq: 1, at: 1780000000001, stream: 'stdout', level: 'INFO', text: `QA 会话 ${id}`}],
        replayGap: false, earliestSeq: 1, nextSeq: 1, throughSeq: 1};
    } else if (path.startsWith('/api/tasks/') && path.endsWith('/log')) {
      return route.fulfill({body: '', contentType: 'application/x-ndjson'});
    } else if (/\/(folders|locks|conflicts|mods|activities)$/.test(path)) body = empty;
    else {
      status = 404;
      body = {error: {code: 'fixture_not_found', message: '该辅助接口未载入测试样例'}};
    }
    return route.fulfill({status, body: JSON.stringify(body), contentType: 'application/json'});
  });

  const panel = page.locator('aside.tool-panel');
  const normal = panel.getByRole('button', {name: /启动 Minecraft/});
  const debug = panel.getByRole('button', {name: 'AI 调试启动', exact: true});
  const install = panel.getByRole('button', {name: '安装游戏文件', exact: true});
  const log = page.getByRole('region', {name: '运行日志'});
  const openRun = async (state, query = '?pack=qa&tool=run&panel=1') => {
    scenario = state;
    await page.goto(origin + '/' + query);
  };
  const waitEnabled = async button => {
    await button.waitFor();
    const until = Date.now() + 6_500;
    while (!await button.isEnabled() && Date.now() < until) await delay(50);
    assert.equal(await button.isEnabled(), true);
  };

  await page.goto(origin + '/');
  const recent = page.getByRole('button', {name: '继续 AE2 验收包'});
  await recent.waitFor();
  assert.equal(await page.getByLabel('上手步骤').count(), 0, 'completed onboarding should not occupy the welcome screen');
  assert.equal(await page.getByRole('button', {name: 'Ctrl+K', exact: true}).isVisible(), true);
  await page.keyboard.press('Control+k');
  const palette = page.getByRole('dialog', {name: '命令面板'});
  await palette.waitFor();
  await page.keyboard.press('Control+k');
  await palette.waitFor({state: 'hidden'});

  onboarding = {...steps, firstMod: false, launcherReady: false};
  await page.reload();
  await page.getByRole('button', {name: '确认启动配置', exact: true}).waitFor();
  assert.equal(await page.getByLabel('上手步骤').count(), 1);
  await page.getByRole('button', {name: '确认启动配置', exact: true}).click();
  await waitEnabled(normal);
  assert.equal(await debug.isEnabled(), true);
  assert.equal(await panel.getByRole('textbox', {name: '游戏目录'}).inputValue(), instance);
  onboarding = {...steps};

  await openRun('fresh');
  await waitEnabled(install);
  assert.equal(await normal.isEnabled(), false);
  assert.equal(await debug.isEnabled(), false);
  await openRun('missing');
  await panel.getByText(/启动器不可用/).waitFor();
  assert.equal(await normal.isEnabled(), false);
  assert.equal(await debug.isEnabled(), false);
  assert.equal(await panel.getByRole('button', {name: /安装游戏文件/}).isEnabled(), false);

  await page.setViewportSize({width: 390, height: 780});
  await openRun('installed', '?pack=qa&panel=0');
  await page.getByRole('button', {name: '运行', exact: true}).click();
  await waitEnabled(debug);
  const box = await debug.boundingBox();
  const panelBox = await panel.boundingBox();
  assert.ok(box && panelBox && box.x >= panelBox.x && box.x + box.width <= Math.min(390, panelBox.x + panelBox.width));
  await page.setViewportSize({width: 1280, height: 850});

  await panel.getByRole('button', {name: '浏览…'}).click();
  const picker = page.getByRole('dialog', {name: '选择游戏目录'});
  await picker.getByRole('button', {name: '进入', exact: true}).click();
  await picker.getByText('C:/Fixture/Other', {exact: true}).waitFor();
  let releaseDirectory;
  holdDirectory = new Promise(release => { releaseDirectory = release; });
  await picker.getByRole('button', {name: '用这个目录', exact: true}).click();
  await picker.waitFor({state: 'hidden'});
  assert.equal(await install.isEnabled(), false, 'previous target cannot authorize installing in the selected directory');
  assert.equal(await debug.isEnabled(), false);
  holdDirectory = undefined;
  releaseDirectory();
  await waitEnabled(install);
  assert.equal(await panel.getByRole('textbox', {name: '游戏目录'}).inputValue(), 'C:/Fixture/Other');
  assert.deepEqual(exportWrites, []);

  memoryFails = true;
  await openRun('installed');
  await panel.getByText('无法读取内存建议。启动时自动分配。').waitFor();
  assert.equal(await panel.getByRole('slider').count(), 0);
  assert.doesNotMatch(await panel.innerText(), /自动 8 GB/);
  await panel.getByRole('button', {name: '重试内存检测'}).click();
  await panel.getByText('自动 4 GB', {exact: true}).waitFor();

  await normal.click();
  await log.getByText('QA 会话 run-1').waitFor();
  await page.getByRole('button', {name: '收起', exact: true}).click();
  await page.getByRole('button', {name: '运行栏', exact: true}).first().click();
  await log.getByText('QA 会话 run-1').waitFor();
  await debug.click();
  await log.getByText('QA 会话 run-2').waitFor();
  assert.deepEqual(launchRequests.map(request => request.path), ['/api/launcher/launch', '/api/launcher/launch-ai-debug']);
  assert.ok(launchRequests.every(({input}) => input.version === '' && input.minecraft_dir === instance));

  await openRun('recover');
  const recovery = panel.getByRole('button', {name: '恢复安装', exact: true});
  await waitEnabled(recovery);
  assert.equal(await normal.isEnabled(), false);
  await recovery.click();
  await page.getByText('恢复安装任务', {exact: true}).first().waitFor();
  assert.equal(new URL(page.url()).searchParams.get('task'), 'recovery-task');
  assert.equal(recoverRequests.length, 1);

  sessions = [session('recovered', 'running', {canStop: true})];
  await openRun('installed', '?pack=qa&dock=1&dtab=run');
  const stop = page.getByRole('button', {name: '强制结束游戏'});
  const warning = [];
  page.once('dialog', async dialog => { warning.push(dialog.message()); await dialog.dismiss(); });
  await stop.click();
  assert.match(warning[0], /未保存/);
  assert.deepEqual(stopRequests, []);
  page.once('dialog', async dialog => dialog.accept());
  await stop.click();
  await stop.waitFor({state: 'hidden'});
  await page.getByText(/已结束 · neoforge/).waitFor();
  assert.equal(stopRequests.length, 1);
  assert.deepEqual(errors, []);
  console.log('Run workbench browser regression passed.');
} finally {
  await browser.close();
}
