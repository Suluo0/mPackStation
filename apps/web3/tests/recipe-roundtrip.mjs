import assert from 'node:assert/strict';
import {withWorkbench} from './workbench-pipe.mjs';

const pack = process.argv[2];
const forward = path => path.startsWith('/api/packs/'+pack+'/catalog/') ||
  path.startsWith('/api/packs/'+pack+'/project-files/');
await withWorkbench(forward, async (page, origin) => {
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
  const afterWrite=()=>page.waitForResponse(r=>r.url().includes('/catalog/resources?')&&r.url().includes('role=output')&&r.ok());
  const savedPage=afterWrite();
  await button('保存项目配方').click();
  await page.getByText('项目配方已保存，目录将自动更新。').waitFor();
  const savedVersion=(await (await savedPage).json()).generation;
  assert.deepEqual(await choose(),changed);
  await page.reload();
  assert.deepEqual(await choose(),changed);
  await button('移除项目覆盖').click();
  await button('保留').click();
  assert.deepEqual(JSON.parse(await definition.inputValue()),changed);
  await button('移除项目覆盖').click();
  const restoredPage=afterWrite();
  await button('移除').click();
  await page.getByText('项目配方覆盖已移除，目录将自动更新。').waitFor();
  assert.notEqual((await (await restoredPage).json()).generation,savedVersion);
  assert.deepEqual(await choose(),original);
  await page.reload();
  assert.deepEqual(await choose(),original);
  assert.equal(await button('移除项目覆盖').count(),0);
});
