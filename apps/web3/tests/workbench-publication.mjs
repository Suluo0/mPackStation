import assert from 'node:assert/strict';

// Only the browser's intercepted fixture is used. Simulate a lost receipt,
// a failed list refresh, reopening the panel and an explicit retry of a
// different, previously rejected version.
export async function exercisePublication(page, origin, packId, stamp) {
  const prefix = `/api/packs/${packId}`;
  const listing = items => ({items, total: items.length, next_cursor: null});
  const version = {
    id: 'v-current', packId, version: '1.2.0', channel: 'release', changelog: '', source: 'manual',
    lockId: '', createdAt: stamp, updatedAt: stamp,
  };
  const artifact = {
    id: 'ready-mrpack', packId, packVersionId: version.id, kind: 'mrpack', status: 'ready',
    fileName: 'current.mrpack', sizeBytes: 123, sha256: 'a'.repeat(64), sourceFingerprint: 'b'.repeat(64),
    createdAt: stamp, latestBuild: true,
  };
  // Undo can reuse older bytes. The list still comes newest-created first.
  const newer = {...artifact, id:'intermediate', fileName:'before-undo.mrpack', latestBuild: false};
  const previous = {
    id: 'rejected', provider: 'modrinth', packId, packVersionId: 'v-previous', status: 'failed',
    artifactId: 'older', remoteId: '', idempotencyKey: 'older-key', createdAt: stamp, updatedAt: stamp,
    remoteState: JSON.stringify({request: {projectId:'canonical', versionId:'1.1.0'}}),
    errorCode:'publish_failed', errorMessage:'',
  };
  let current;
  let unavailable = true;
  let filesUnavailable = false;
  const writes = [];
  const pattern = origin + '/api/**';
  const handler = async route => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    const send = (json, status = 200) => route.fulfill({json, status});
    if (req.method() === 'GET') {
      if (path === prefix + '/versions') return send(listing([version]));
      if (path === prefix + '/artifacts') {
        if (filesUnavailable) return send({error:{code:'unavailable', message:'文件暂时不可用'}}, 503);
        return send(listing([newer, artifact]));
      }
      if (path === prefix + '/delivery-checks' || path === '/api/export-dirs') return send(listing([]));
      if (path === prefix + '/releases') {
        if (unavailable) return send({error:{code:'unavailable', message:'无法读取'}}, 503);
        return send(listing(current ? [current, previous] : [previous]));
      }
    }
    if (req.method() === 'POST' && path === prefix + '/publish/modrinth') {
      const input = req.postDataJSON();
      writes.push({path, input});
      current = {...previous, id:'awaiting', artifactId:input.artifactId, packVersionId:input.packVersionId,
        status:'publishing', idempotencyKey:input.idempotencyKey, errorCode:'publish_outcome_unknown',
        remoteState:JSON.stringify({request:{projectId:'canonical', submittedProjectId:input.projectId, versionId:input.versionId}})};
      return send(current);
    }
    if (req.method() === 'POST' && path === '/api/releases/awaiting/poll') {
      writes.push({path});
      current = {...current, status:'succeeded', remoteId:'remote-current', errorCode:''};
      return send(current);
    }
    if (req.method() === 'POST' && path === '/api/releases/rejected/retry') {
      writes.push({path});
      previous.status = 'succeeded';
      previous.remoteId = 'remote-previous';
      previous.errorCode = '';
      return send(previous);
    }
    return route.fallback();
  };
  await page.route(pattern, handler);
  try {
    const panel = page.locator('aside.tool-panel');
    const address = origin + '/?pack=' + packId + '&tool=build&panel=1';
    const input = panel.getByRole('textbox', {name:'Modrinth 项目'});
    const file = panel.getByRole('combobox', {name:'发布产物'});
    const publish = panel.getByRole('button', {name:'发布 1.2.0', exact:true});
    const button = name => panel.getByRole('button', {name, exact:true});
    await page.goto(address);
    await panel.getByText('未能读取发布记录。').waitFor();
    assert.equal(await file.inputValue(), artifact.id);
    await file.selectOption(newer.id);
    assert.equal(await file.inputValue(), newer.id);
    await file.selectOption(artifact.id);
    assert.equal(await panel.getByText('还没有发布记录。').count(), 0);
    await input.fill('demo-slug');
    assert.equal(await publish.isEnabled(), false);
    unavailable = false;
    await button('重新读取').click();
    await panel.getByText('Modrinth · canonical · 1.1.0').waitFor();
    await publish.click();
    await panel.getByText('Modrinth · demo-slug · 1.2.0').waitFor();
    await button('核对结果').waitFor();
    assert.equal(await publish.isEnabled(), false);
    assert.equal(writes.length, 1);
    const submitted = writes[0].input;
    assert.equal(submitted.artifactId, artifact.id);
    assert.equal(submitted.packVersionId, version.id);
    assert.equal(submitted.versionId, version.version);
    assert.equal(submitted.projectId, 'demo-slug');
    assert.ok(submitted.idempotencyKey);
    await page.reload();
    await button('核对结果').waitFor();
    assert.equal(await file.inputValue(), artifact.id);
    await input.fill('canonical');
    assert.equal(await publish.isEnabled(), false);
    await button('核对结果').click();
    await panel.getByText('已发布 · remote-current').waitFor();
    assert.equal(await publish.isEnabled(), false);
    await button('重试').click();
    await panel.getByText('已发布 · remote-previous').waitFor();
    assert.deepEqual(writes.map(w => w.path), [
      prefix + '/publish/modrinth', '/api/releases/awaiting/poll', '/api/releases/rejected/retry',
    ]);
    artifact.latestBuild = false;
    filesUnavailable = true;
    await page.reload();
    await panel.getByText('已发布 · remote-current').waitFor();
    await panel.getByText('未能读取构建文件。').waitFor();
    assert.equal(await publish.count(), 0);
    filesUnavailable = false;
    await button('重新读取文件').click();
    await input.fill('another-project');
    assert.equal(await file.inputValue(), '');
    assert.equal(await publish.isEnabled(), false);
    await file.selectOption(newer.id);
    assert.equal(await publish.isEnabled(), true);
    assert.equal(writes.length, 3);
  } finally {
    await page.unroute(pattern, handler);
  }
}
