// Production React UI against intercepted HTTP fixtures. No listener, real game,
// application database, or user account is needed.
import assert from 'node:assert/strict';
import {existsSync} from 'node:fs';
import {readFile} from 'node:fs/promises';
import {extname, resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
import {setTimeout as delay} from 'node:timers/promises';
import {chromium} from 'playwright-core';
import {exercisePublication} from './workbench-publication.mjs';

const dist = process.env.MPACK_ACCEPT_DIST ?? fileURLToPath(new URL('../dist/', import.meta.url));
const candidates = {
  win32: ['C:/Program Files/Google/Chrome/Application/chrome.exe', 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'],
  darwin: ['/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'],
  linux: ['/usr/bin/chromium', '/usr/bin/google-chrome'],
};
const executablePath = process.env.MPACK_CHROME_PATH ?? candidates[process.platform]?.find(existsSync);
// Playwright intercepts every request. Match the secure context of loopback
// so browser-generated idempotency keys use the real crypto.randomUUID API.
const origin = 'https://workbench.test';
const stamp = '2026-11-16T00:00:00.000Z';
const version = 'neoforge-21.1.247';
const earlyArchive = JSON.parse(await readFile(new URL('../src/api/fixtures/archive.json', import.meta.url), 'utf8'));
const laterPreview = { ...earlyArchive.preview, path: 'data/testmod/recipe/later.json', revision: 'f'.repeat(64), text: '{"type":"testmod:later"}' };
const scopedRecipes = {
  source: earlyArchive.search.items[0].source,
  revision: earlyArchive.preview.revision,
  items: [{...earlyArchive.search.items[0], type: 'minecraft:crafting_shapeless', parseStatus: 'parsed'}],
  next_cursor: null,
};
const catalogDetails = JSON.parse(await readFile(new URL('../src/api/fixtures/catalog-resource-detail.json', import.meta.url), 'utf8'));
const catalogPage = JSON.parse(await readFile(new URL('../src/api/fixtures/catalog-query-page.json', import.meta.url), 'utf8'));
const canonicalItem = {...catalogPage.resources[0], id:'minecraft:stick', keyId: catalogDetails.names.resolved[0].keyId,
  displayName: 'Stick', kind: 'item_model', registry: 'item', relations: []};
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
  const errors = [], launchRequests = [], stopRequests = [], recoverRequests = [], installRequests = [], exportWrites = [];
  page.on('pageerror', error => errors.push(error.message));
  let scopedSearch = false;
  let failRecipeRead = false;
  const recipeRequests = [], indexActivity = [], broadRequests = [], prepareRequests = [], relationRequests = [];
  let failRelationRead = true, staleRelationCursor = false;
  let catalogScenario = 'cold';
  let sourceRevision = 1;
  let generation = 'qa-catalog';
  let admissionFails = false;
  let heavyModReads = 0;
  const fixtureMod = (id, canonicalModId, displayName, nameZh) => ({
    id, canonicalModId, displayName, nameZh, packId: pack.id, selectionId: id, source: 'local',
    projectId: null, versionId: null, fileName: canonicalModId + '.jar', sha1: 'a'.repeat(40), status: 'installed',
    required: true, mirrorSource: null, mirrorProjectId: null, origin: 'manual',
    addedAt: stamp, updatedAt: stamp, description: null, contentKinds: {},
  });
  const modSources = [fixtureMod(scopedRecipes.source, 'testmod', 'Test Mod', '测试模组'),
    fixtureMod('mod-second', '', 'Second Mod', null), fixtureMod('mod-chests', 'ironchests', 'Iron Chests', null)];
  let scenario = 'bound';
  let latestArchive = 'edited-archive';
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
    else if (path === '/api/index-activity') {
      assert.equal(request.method(), 'POST');
      indexActivity.push(Date.now());
      return route.fulfill({status: 204});
    } else if (path === '/api/packs/qa/mods/search-sources') {
      body = {items: modSources.map(({id, packId, canonicalModId, displayName, nameZh, fileName, status, origin}, i) => ({
        id, packId, namespaceIds: i === 0 ? [canonicalModId, 'testmod_alias'] : [i === 1 ? 'second' : canonicalModId],
        displayName, nameZh: nameZh ?? '', fileName, status, origin,
      }))};
    } else if (path === '/api/packs/qa/mods' && scopedSearch) {
      heavyModReads++;
      body = {...empty, items: modSources, total: modSources.length};
    } else if (path.endsWith('/catalog/stats') && scopedSearch && (catalogScenario === 'cold' || catalogScenario === 'network')) {
      status = catalogScenario === 'cold' ? 409 : 503;
      body = {error: {code: catalogScenario === 'cold' ? 'catalog_not_built' : 'unavailable', message: '整包目录尚未准备好'}};
    } else if (path.endsWith('/catalog/prepare-search')) {
      assert.equal(request.method(), 'POST');
      prepareRequests.push(Date.now());
      status = admissionFails ? 503 : 202;
      body = admissionFails ? {error: {code: 'fixture_busy', message: '稍后再试'}}
        : {accepted: true, state: catalogScenario === 'ready' ? 'ready' : catalogScenario === 'attempted' ? 'attempted' : 'pending'};
    } else if (path.endsWith('/catalog/search-coverage')) {
      assert.equal(request.method(), 'GET');
      body = {current: catalogScenario !== 'stale', missingModSources: catalogScenario === 'vanilla-only'};
    } else if (path.endsWith('/archive/recipe-relations')) {
      const item = url.searchParams.get('item');
      const role = url.searchParams.get('role');
      const poll = url.searchParams.get('poll') === '1';
      const cursor = url.searchParams.get('cursor');
      assert.equal(request.method(), 'GET');
      assert.equal(url.searchParams.get('limit'), '30');
      assert.match(item, /^(testmod:simple|testmod_alias:another|minecraft:stick)$/);
      assert.ok(role === 'input' || role === 'output');
      relationRequests.push({item, role, poll, cursor});
      if (role === 'input' && failRelationRead) {
        failRelationRead = false;
        status = 503;
        body = {error: {code: 'archive_busy', message: '暂时无法读取原包配方'}};
      } else if (cursor && staleRelationCursor) {
        staleRelationCursor = false;
        status = 409;
        body = {error: {code: 'archive_changed', message: '原包来源已变化'}};
      } else {
        const hit = {...earlyArchive.search.items[0], id: role === 'input' ? 'testmod:use' : 'testmod:simple'};
        const pageable = item === 'testmod:simple' && role === 'output';
        const wasSettled = relationRequests.some(call => call.item === item && call.role === role && call.poll);
        const complete = role === 'output' ? wasSettled : poll;
        const items = cursor
          ? [{...hit, id: 'testmod:later', source: modSources[1].id, revision: laterPreview.revision, path: laterPreview.path}]
          : pageable ? [hit, ...Array.from({length: 29}, (_, i) => ({...hit, id: `testmod:extra_${i}`, path: `data/testmod/recipe/extra_${i}.json`}))] : [hit];
        if (cursor) assert.equal(cursor, 'opaque-later-page');
        body = {...earlyArchive.search, items, total: pageable ? 31 : 1, complete,
          ...(pageable && complete && !cursor ? {next_cursor: 'opaque-later-page'} : {}),
          ready: complete ? modSources.slice(0, 2).map(mod => mod.id) : [modSources[0].id],
          pending: complete ? [] : [modSources[1].id],
          failed: role === 'input' ? {[modSources[2].id]: 'fixture archive unavailable'} : {}};
      }
    } else if (path.endsWith('/archive/search')) {
      const q = url.searchParams.get('q');
      const poll = url.searchParams.get('poll') === '1';
      assert.equal(url.searchParams.has('source'), false);
      broadRequests.push({q, poll});
      const complete = q === 'steel' && poll && Date.now() - indexActivity.at(-1) >= 3800;
      const items = [{...earlyArchive.search.items[0], id: 'testmod:steel'}];
      if (complete) items.push({...items[0], source: modSources[1].id, id: 'second:steel'});
      body = {...earlyArchive.search, items, total: items.length, complete,
        ready: complete ? modSources.map(mod => mod.id) : [modSources[0].id],
        pending: complete ? [] : [modSources[1].id]};
    } else if (path.endsWith('/archive/recipes')) {
      const mod = modSources.find(row => path.includes('/mods/' + row.id + '/'));
      assert.ok(mod, path);
      const q = url.searchParams.get('q') ?? '';
      recipeRequests.push({mod: mod.id, q});
      if (failRecipeRead) {
        failRecipeRead = false;
        status = 503;
        body = {error: {code: 'fixture_busy', message: '暂时无法读取配方'}};
      } else {
        const matching = mod === modSources[0] && (!q || q === 'minecraft:dirt' || q === 'simple');
        const next = q === 'simple' && !url.searchParams.has('cursor') ? earlyArchive.preview.path : null;
        if (url.searchParams.has('cursor')) assert.equal(url.searchParams.get('revision'), earlyArchive.preview.revision);
        body = {...scopedRecipes, source: mod.id, items: matching ? scopedRecipes.items : [], next_cursor: next};
      }
    } else if (path.endsWith('/archive/preview')) {
      const requested = url.searchParams.get('path');
      body = requested === laterPreview.path ? laterPreview : earlyArchive.preview;
      assert.equal(requested, body.path);
      assert.equal(url.searchParams.get('revision'), body.revision);
      if (body === laterPreview) assert.ok(path.includes('/mods/' + modSources[1].id + '/'));

    }
    else if (path.endsWith('/catalog/stats')) body = {generation, stale: scopedSearch && catalogScenario === 'stale',
      completeness: catalogScenario === 'partial-relations' ? 'partial' : 'complete', items: 0, recipes: 0, craftableItems: 0};
    else if (path.endsWith('/catalog/status')) body = {sourceRevision, builtRevision: 1, status: 'succeeded', builtAt: 1763000000, lastError: '', warnings: [], stale: false};
    else if (path.endsWith('/catalog/names')) {
      const ids = url.searchParams.get('ids').split(',');
      const resolved = catalogScenario === 'partial-relations' ? catalogDetails.names.resolved.filter(row => ids.includes(row.id)) : [];
      body = {generation, stale: false, completeness: 'complete', locale: 'zh_cn', kind: 'item_model', registry: 'item',
        resolved, missing: ids.filter(id => !resolved.some(row => row.id === id))};
    } else if (path.endsWith('/catalog/resources')) {
      const role = url.searchParams.get('role');
      const relatedTo = url.searchParams.get('relatedTo');
      const resources = catalogScenario === 'partial-relations'
        ? relatedTo === canonicalItem.id && role === 'output' ? catalogPage.resources
          : url.searchParams.get('kind') === 'item_model' ? [canonicalItem] : [] : [];
      body = {generation, stale: false, completeness: catalogScenario === 'partial-relations' ? 'partial' : 'complete', resources,
        nextCursor: '', previousCursor: '', total: resources.length, locale: 'zh_cn'};
    } else if (path.endsWith('/catalog/resources/' + catalogDetails.recipeDetail.keyId)) {
      body = {...catalogDetails.recipeDetail, generation};
    }
    else if (path.endsWith('/catalog/namespaces')) body = {generation, stale: false, completeness: 'complete', kind: 'item', registry: 'item', prefix: '', nextCursor: '', namespaces: []};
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
        ...(dir === instance && (scenario === 'rebuilt' || scenario === 'recover') ? {
          artifactId: latestArchive, install: {id:'previous-install',minecraftDir:dir,versionId:version,
            loader:pack.loader,mcVersion:pack.mcVersion,packId:pack.id,taskId:'first-install',installedAt:stamp},
        } : {}),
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
      } else body = scenario === 'fresh' ? {...memory, notes: null} : memory;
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
    } else if (path === '/api/launcher/install' && request.method() === 'POST') {
      installRequests.push(request.postDataJSON());
      task = latestTask('updated-pack-task', 'launcher_install');
      status = 202; body = {taskId: task.id};
    } else if (path === '/api/launcher/install/previous-task/recover' && request.method() === 'POST') {
      recoverRequests.push(path);
      task = latestTask('recovery-task', 'launcher_install');
      scenario = 'installed';
      status = 202; body = {taskId: task.id};
    } else if (path === '/api/run-sessions/recovered/stop' && request.method() === 'POST') {
      stopRequests.push(path);
      body = session('recovered', 'exited', {stoppedByUser:true,exitCode:0x4d505354});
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
  await panel.getByText('自动 4 GB', {exact: true}).waitFor();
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

  const updatePack = panel.getByRole('button',{name:'安装最新构建',exact:true});
  assert.equal(await updatePack.count(), 0);
  await openRun('rebuilt');
  await waitEnabled(updatePack);
  const warnings = [];
  page.once('dialog', async dialog => { warnings.push(dialog.message()); await dialog.dismiss(); });
  await updatePack.click();
  assert.ok(warnings[0].includes(instance));
  assert.equal(installRequests.length,0);
  latestArchive = 'reused-archive';
  page.once('dialog', async dialog => dialog.accept());
  const updateSent = page.waitForResponse(r => new URL(r.url()).pathname === '/api/launcher/install');
  await updatePack.click();
  await updateSent;
  assert.deepEqual(installRequests.map(r => [r.minecraft_dir,r.artifact_id,r.pack_id,r.version]),[[instance,'reused-archive',pack.id,'']]);

  await openRun('recover');
  await panel.getByRole('button',{name:'恢复安装',exact:true}).waitFor();
  assert.equal(await updatePack.count(),0,'a pending installation must recover its own artifact');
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
  await page.getByText(/已强制结束 · neoforge/).waitFor();
  assert.doesNotMatch(await page.locator('.run-tools').innerText(), /退出码/);
  assert.equal(stopRequests.length, 1);
  await exercisePublication(page, origin, pack.id, stamp);
  // Enter through the production toolbar while the pack catalog is unavailable.
  scopedSearch = true;
  await page.goto(origin + '/?pack=qa&panel=0');
  const indexSearch = page.getByRole('textbox', {name: '索引搜索'});
  await indexSearch.fill('Test Mod');
  const firstMatch = page.getByRole('button', {name: /Test Mod · 查看配方/});
  await firstMatch.waitFor();
  assert.deepEqual(recipeRequests, [], 'source suggestions do not scan an archive');
  assert.equal(heavyModReads, 0, 'ordinary search uses the lightweight source list');
  await page.waitForFunction(() => document.querySelector('input[aria-label="索引搜索"]')?.value === 'Test Mod');
  assert.ok(indexActivity.length > 0, 'local mod lookup signals typing before an archive request');
  await indexSearch.fill('@testmod_alias minecraft:dirt');
  failRecipeRead = true;
  await firstMatch.click();
  const scoped = page.locator('.archive-browser');
  const recipeQuery = scoped.getByRole('textbox', {name: '搜索模组配方'});
  assert.equal(await recipeQuery.inputValue(), 'minecraft:dirt');
  await scoped.getByText('暂时无法读取配方', {exact: false}).waitFor();
  await scoped.getByRole('button', {name: '重试', exact: true}).click();
  await scoped.getByRole('button', {name: 'testmod:simple', exact: true}).click();
  await scoped.locator('pre').getByText(/testmod:magic_dirt/).waitFor();
  assert.deepEqual(recipeRequests.map(row => row.q), ['minecraft:dirt', 'minecraft:dirt']);
  assert.ok(recipeRequests.every(row => row.mod === modSources[0].id));
  await recipeQuery.fill('abandoned-keyword');
  await scoped.getByRole('button', {name: '清除搜索', exact: true}).click();
  await scoped.getByRole('button', {name: 'testmod:simple', exact: true}).waitFor();
  assert.equal(await recipeQuery.inputValue(), '');
  assert.equal(await scoped.locator('pre').count(), 0);
  assert.ok(recipeRequests.every(row => row.q !== 'abandoned-keyword'));
  await scoped.getByRole('button', {name: '关闭模组配方', exact: true}).click();
  await scoped.waitFor({state: 'hidden'});

  await indexSearch.fill('testmod:simple');
  await firstMatch.click();
  assert.equal(await recipeQuery.inputValue(), 'simple');
  const recipeList = scoped.getByRole('navigation', {name: '模组配方列表'});
  await recipeList.getByRole('button', {name: 'testmod:simple', exact: true}).waitFor();
  assert.deepEqual(recipeRequests.at(-1), {mod: modSources[0].id, q: 'simple'});
  assert.equal(await recipeList.getByRole('button').first().innerText(), 'testmod:simple');
  await recipeList.getByRole('button', {name: '下一页', exact: true}).click();
  await recipeList.getByRole('button', {name: '返回首页', exact: true}).waitFor();
  await scoped.getByRole('button', {name: '关闭模组配方', exact: true}).click();

  await indexSearch.fill('second:missing');
  await page.getByRole('button', {name: /Second Mod · 查看配方/}).click();
  await scoped.getByText('没有找到配方。', {exact: true}).waitFor();
  assert.deepEqual(recipeRequests.at(-1), {mod: modSources[1].id, q: 'missing'});
  await page.keyboard.press('Escape');
  await scoped.waitFor({state: 'hidden'});

  await page.keyboard.press('Control+k');
  await palette.getByRole('textbox').fill('测试模组');
  await palette.getByRole('button', {name: /Test Mod · 查看配方/}).click();
  await scoped.getByRole('button', {name: 'testmod:simple', exact: true}).click();
  await scoped.locator('pre').getByText(/testmod:magic_dirt/).waitFor();
  await palette.waitFor({state: 'hidden'});
  await scoped.getByRole('button', {name: '关闭模组配方', exact: true}).click();
  await page.goto(origin + '/?pack=qa&tool=sources&panel=1');
  await panel.getByRole('button', {name: '搜索模组或物品', exact: true}).click();
  await panel.getByPlaceholder('搜模组或物品…').fill('testmod:minecraft:dirt');
  await panel.getByRole('button', {name: /Test Mod · 查看配方/}).click();
  assert.equal(await recipeQuery.inputValue(), 'minecraft:dirt');
  await scoped.getByRole('button', {name: 'testmod:simple', exact: true}).click();
  await scoped.locator('pre').getByText(/testmod:magic_dirt/).waitFor();
  await scoped.getByRole('button', {name: '关闭模组配方', exact: true}).click();
  await delay(250); // Let any trailing activity from the last input settle.
  const activityAfterClose = indexActivity.length;
  await delay(500);
  assert.equal(indexActivity.length, activityAfterClose, 'a closed search emits no refresh or heartbeat');
  assert.deepEqual(broadRequests, [], 'explicit mod queries only read the selected archive');
  assert.deepEqual(prepareRequests, [], 'explicit mod queries do not request semantic indexing');

  await page.goto(origin + '/?pack=qa&panel=0');
  await indexSearch.fill('steel');
  const broad = page.getByRole('region', {name: '整包原文件搜索结果'});
  await broad.getByRole('button', {name: /testmod:steel/}).waitFor();
  await broad.getByText(/一个来源仍在准备|1 个来源仍在准备/).waitFor();
  assert.deepEqual(broadRequests[0], {q: 'steel', poll: false});
  await broad.getByRole('button', {name: /testmod:steel/}).click();
  await page.locator('.archive-preview-only pre').getByText(/testmod:magic_dirt/).waitFor();
  await page.getByRole('button', {name: '关闭原文件预览', exact: true}).click();
  await broad.getByRole('button', {name: /second:steel/}).waitFor();
  assert.equal(await broad.getByText(/仍在准备/).count(), 0);
  assert.ok(broadRequests.slice(1).every(call => call.poll && call.q === 'steel'));
  assert.equal(prepareRequests.length, 1);

  await indexSearch.fill('waiting');
  await broad.getByText(/仍在准备/).waitFor();
  const waitingCount = broadRequests.filter(call => call.q === 'waiting').length;
  await indexSearch.fill('Second Mod');
  await broad.waitFor({state: 'hidden'});
  await page.getByRole('button', {name: /Second Mod · 查看配方/}).waitFor();
  await delay(1400);
  assert.equal(broadRequests.filter(call => call.q === 'waiting').length, waitingCount, 'switching to a mod cancels pending cross-source polls');
  await page.getByRole('button', {name: '清除搜索', exact: true}).click();
  await page.waitForFunction(() => document.querySelector('input[aria-label="索引搜索"]')?.value === '');
  assert.equal(prepareRequests.length, 1, 'multiple terms share one semantic demand');

  const receivedAdmission = status => page.waitForResponse(
    response => response.url().endsWith('/catalog/prepare-search') && response.status() === status);
  // A fast semantic batch can finish between the first two task snapshots.
  await indexSearch.fill('transition');
  await broad.getByText(/仍在准备/).waitFor();
  const finishedAdmission = receivedAdmission(202);
  catalogScenario = 'ready';
  task = latestTask('semantic-search', 'parse_mod_content');
  await broad.waitFor({state: 'hidden'});
  await finishedAdmission;
  task = null;

  catalogScenario = 'stale';
  sourceRevision = 2;
  admissionFails = true;
  const refreshCatalog = () => page.evaluate(() => window.dispatchEvent(new Event('mpack:service-reconnected')));
  const beforeRevisionChange = prepareRequests.length;
  const failedAdmission = receivedAdmission(503);
  await refreshCatalog();
  await broad.getByRole('button', {name: /testmod:steel/}).waitFor();
  await failedAdmission;
  assert.equal(prepareRequests.length, beforeRevisionChange + 1, 'a new source revision triggers a fresh admission request');
  admissionFails = false;
  const retriedAdmission = receivedAdmission(202);
  await indexSearch.fill('retried ordinary search');
  await retriedAdmission;
  assert.equal(prepareRequests.length, beforeRevisionChange + 2, 'a rejected admission can retry on the next search');
  const verifiedCoverage = receivedAdmission(202);
  catalogScenario = 'ready';
  generation = 'qa-full';
  await refreshCatalog();
  await verifiedCoverage;
  await broad.waitFor({state: 'hidden'});
  await indexSearch.fill('same current generation');
  await delay(850);
  assert.equal(prepareRequests.length, beforeRevisionChange + 3, 'after a new generation checks coverage, further typing does not readmit it');

  for (const scenario of ['network', 'ready']) {
    catalogScenario = scenario;
    const before = broadRequests.length;
    await page.goto(origin + '/?pack=qa&panel=0');
    const readyAdmission = scenario === 'ready' ? receivedAdmission(202) : null;
    await indexSearch.fill('ordinary query');
    if (readyAdmission) await readyAdmission;
    await delay(350);
    assert.equal(await broad.isVisible(), false);
    assert.equal(broadRequests.length, before, `${scenario} must not start raw fallback`);
  }
  // A vanilla-only generation is queryable but does not cover all installed mods.
  catalogScenario = 'vanilla-only';
  generation = 'qa-vanilla';
  const beforeFuzzySearch = broadRequests.length;
  const beforeFuzzyAdmission = prepareRequests.length;
  await page.goto(origin + '/?pack=qa&panel=0');
  await indexSearch.fill('iron');
  await page.getByRole('button', {name: /Iron Chests · 查看配方/}).waitFor();
  await delay(850);
  assert.equal(broadRequests.length, beforeFuzzySearch, 'fuzzy mod suggestions do not silently request a broad search');
  assert.equal(prepareRequests.length, beforeFuzzyAdmission);
  await page.getByRole('button', {name: '在整包中搜索', exact: true}).click();
  await broad.getByText('物品目录还在补齐，现有目录结果可先使用。').waitFor();
  await broad.getByRole('button', {name: /testmod:steel/}).waitFor();
  assert.deepEqual(broadRequests[beforeFuzzySearch], {q: 'iron', poll: false});
  await page.getByRole('button', {name: /Iron Chests · 查看配方/}).waitFor();

  const attempted = receivedAdmission(202);
  catalogScenario = 'attempted';
  generation = 'qa-vanilla-attempted';
  await refreshCatalog();
  await attempted;
  await broad.getByText('物品目录尚未覆盖所有模组，可先查看原文件。').waitFor();

  const completeCoverage = receivedAdmission(202);
  catalogScenario = 'ready';
  generation = 'qa-full-after-vanilla';
  await refreshCatalog();
  await completeCoverage;
  await broad.waitFor({state: 'hidden'});
  const beforeRelationAdmission = prepareRequests.length;
  catalogScenario = 'cold';
  await page.goto(origin + '/?pack=qa&panel=0');
  await indexSearch.fill('testmod:bad:id');
  await page.getByRole('button', {name: /Test Mod · 查看配方/}).waitFor();
  assert.equal(await page.getByRole('region', {name: '按物品 ID 查看配方'}).count(), 0);
  await indexSearch.fill('testmod:simple');
  await page.getByRole('button', {name: /Test Mod · 查看配方/}).waitFor();
  await page.getByRole('button', {name: '在整包中搜索', exact: true}).waitFor();
  await page.getByRole('button', {name: '查看合成 R'}).click();
  const originalOutput = page.getByRole('region', {name: '原包配方 · 作为产物'});
  const originalInput = page.getByRole('region', {name: '原包配方 · 作为原料'});
  const resultButton = originalOutput.getByRole('button', {name: /testmod:simple/});
  const pager = originalOutput.getByRole('navigation', {name: '原包配方分页'});
  await originalOutput.getByText(/来源在准备/).waitFor();
  assert.equal(await pager.getByRole('button', {name: '下一页', exact: true}).isDisabled(), true);
  await resultButton.click();
  const rawPreview = page.getByLabel('配方原文', {exact: true}).locator('pre');
  await rawPreview.getByText(/testmod:magic_dirt/).waitFor();
  await page.getByRole('button', {name: '关闭原文件预览', exact: true}).click();
  await rawPreview.waitFor({state: 'detached'});
  await resultButton.click();
  await rawPreview.getByText(/testmod:magic_dirt/).waitFor();
  await page.getByRole('button', {name: '关闭原文件预览', exact: true}).click();
  await originalOutput.getByText(/来源在准备/).waitFor({state: 'hidden'});
  assert.ok(relationRequests.some(call => call.item === 'testmod:simple' && call.role === 'output' && call.poll));

  await pager.getByRole('button', {name: '下一页', exact: true}).click();
  await pager.getByText('第 31—31 条 / 共 31 条', {exact: true}).waitFor();
  await originalOutput.getByRole('button', {name: /testmod:later/}).click();
  await rawPreview.getByText(/testmod:later/).waitFor();
  await page.getByRole('button', {name: '关闭原文件预览', exact: true}).click();
  await pager.getByRole('button', {name: '上一页', exact: true}).click();
  await resultButton.waitFor();
  staleRelationCursor = true;
  await pager.getByRole('button', {name: '下一页', exact: true}).click();
  await originalOutput.getByText('配方来源已变化，已返回第一页。').waitFor();
  await resultButton.waitFor();
  await pager.getByRole('button', {name: '下一页', exact: true}).click();
  await originalOutput.getByRole('button', {name: /testmod:later/}).waitFor();

  await page.getByRole('group', {name: '关系方向'}).getByRole('button', {name: /作为原料/}).click();
  await originalInput.getByRole('alert').getByText(/暂时无法读取原包配方/).waitFor();
  await originalInput.getByRole('button', {name: '重试查找原包配方'}).click();
  await originalInput.getByRole('button', {name: /testmod:use/}).waitFor();
  await originalInput.getByText(/1 个来源读取失败/).waitFor();
  const inputReads = relationRequests.filter(call => call.role === 'input').length;
  await page.getByRole('group', {name: '关系方向'}).getByRole('button', {name: /作为产物/}).click();
  await originalInput.waitFor({state: 'detached'});
  await resultButton.waitFor();
  await delay(1350);
  assert.equal(relationRequests.filter(call => call.role === 'input').length, inputReads, 'changing direction cancels the earlier poll');
  await pager.getByRole('button', {name: '下一页', exact: true}).click();
  await originalOutput.getByRole('button', {name: /testmod:later/}).waitFor();
  await page.locator('.eh-lenses').getByRole('button', {name: '索引', exact: true}).click();
  await indexSearch.fill('testmod_alias:another');
  await page.getByRole('button', {name: '查看用途 U'}).click();
  await originalInput.getByRole('button', {name: /testmod:use/}).waitFor();
  assert.deepEqual(relationRequests.find(call => call.item === 'testmod_alias:another'),
    {item: 'testmod_alias:another', role: 'input', poll: false, cursor: null});

  for (const scenario of ['ready', 'vanilla-only', 'stale']) {
    catalogScenario = scenario;
    const before = relationRequests.length;
    await page.goto(origin + '/?pack=qa&panel=0');
    await indexSearch.fill('testmod_alias:another');
    await page.getByRole('button', {name: /Test Mod · 查看配方/}).waitFor();
    await page.getByRole('button', {name: '查看用途 U'}).click();
    if (scenario === 'ready') {
      await page.getByText('此目录没有以它为原料的配方。').waitFor();
      assert.equal(await originalInput.count(), 0, 'fully sourced canonical catalog does not request raw candidates');
      assert.equal(relationRequests.length, before);
    } else {
      await originalInput.getByRole('button', {name: /testmod:use/}).waitFor();
    }
  }
  catalogScenario = 'partial-relations';
  generation = 'qa-full-source-partial-semantics';
  await page.goto(origin + '/?pack=qa&panel=0&mode=graph&item=testmod_alias%3Aanother&rd=in');
  await page.getByText('此目录没有以它为原料的配方。').waitFor();
  await originalInput.getByRole('button', {name: /testmod:use/}).waitFor();
  await page.getByRole('button', {name:'收起原包配方', exact:true}).click();
  await originalInput.waitFor({state:'hidden'});

  const beforeNonempty = relationRequests.length;
  await page.goto(origin + '/?pack=qa&panel=0&mode=graph&item=minecraft%3Astick');
  await page.getByText(/第 1 \/ 1 条/).waitFor();
  await delay(350);
  assert.equal(relationRequests.length, beforeNonempty, 'current nonempty canonical direction does not scan raw archives automatically');
  await page.getByRole('button', {name:'查看原包配方', exact:true}).click();
  await resultButton.waitFor();
  await resultButton.click();
  await rawPreview.getByText(/testmod:magic_dirt/).waitFor();
  await page.getByRole('button', {name:'关闭原文件预览', exact:true}).click();
  await page.getByText(/第 1 \/ 1 条/).waitFor();

  await page.goto(origin + '/?pack=qa&panel=0');
  await page.getByRole('gridcell', {name:/Stick/}).click();
  const quick = page.locator('.qv');
  await quick.getByText('目录配方 · 作为产物', {exact:false}).waitFor();
  await quick.getByRole('button', {name:'查看原包配方', exact:true}).first().click();
  await quick.getByRole('region', {name:'原包配方 · 作为产物'}).getByRole('button', {name:/testmod:simple/}).click();
  await rawPreview.getByText(/testmod:magic_dirt/).waitFor();
  await page.getByRole('button', {name:'关闭原文件预览', exact:true}).click();
  assert.equal(await quick.isVisible(), true, 'closing the raw preview keeps the quick view open');
  assert.ok(relationRequests.some(call => call.item === 'testmod_alias:another' && call.role === 'input' && call.cursor === null),
    'exact resource namespace stays intact while the JAR alias remains discoverable');
  assert.equal(prepareRequests.length, beforeRelationAdmission, 'R/U and exact item navigation do not request semantic indexing');
  assert.deepEqual(errors, []);
  console.log('Run workbench browser regression passed.');
} finally {
  await browser.close();
}
