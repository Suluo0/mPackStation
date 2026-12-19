import assert from 'node:assert/strict';
import {withWorkbench} from './workbench-pipe.mjs';

const pack = process.argv[2];
const base = '/api/packs/'+pack+'/';
const forward = path => path.startsWith(base+'catalog/') || path.startsWith(base+'archive/') ||
  (path.startsWith(base+'mods/') && path.includes('/archive'));

await withWorkbench(forward, async (page, origin) => {
  page.setDefaultTimeout(15000);
  const index = origin+'/?pack='+pack+'&mode=index&panel=0';
  const search = page.getByLabel('索引搜索');
  const button = name => page.getByRole('button', {name,exact:true});
  const range = page.locator('.ed-window-nav .sub');
  const steel = page.locator('[data-item-id="mekanism:steel_casing"]');
  const locale = page.getByLabel('目录语言');
  await page.goto(index);
  await range.filter({hasText:/第 1—200 项 . 共 37,?446 项/}).waitFor();
  await button('加载更多').click();
  await range.filter({hasText:/—400 项/}).waitFor();
  await button('表格').click();
  await button('最后面').click();
  await range.filter({hasText:/—37,?446 项/}).waitFor();
  await button('最前面').click();
  await range.filter({hasText:/第 1—200 项/}).waitFor();
  for (const sort of ['name', 'type', 'id']) {
    const read = page.waitForResponse(r => r.url().includes('/catalog/resources?') &&
      new URL(r.url()).searchParams.get('sort') === sort);
    await page.locator('select[title="排序"]').selectOption(sort);
    assert.ok((await read).ok());
    await range.filter({hasText:/第 1—200 项 . 共 37,?446 项/}).waitFor();
  }
  await button('网格').click();
  await search.fill('#ingots/osmium');
  await range.filter({hasText:/共 2 项/}).waitFor();
  await page.locator('[data-item-id="mekanism:ingot_osmium"]').waitFor();
  await page.locator('[data-item-id="nuclearcraft:osmium_ingot"]').waitFor();
  await page.locator('button[title^="高级搜索"]').click();
  await page.locator('input.fs-val').fill('@mekanism');
  await button('添加').click();
  await range.filter({hasText:/共 1 项/}).waitFor();
  await page.locator('[data-item-id="mekanism:ingot_osmium"]').waitFor();
  await button('删除条件').click();
  await range.filter({hasText:/共 2 项/}).waitFor();
  await button('关闭高级搜索').click();
  for (const text of ['钢质机壳','gangzhijike','gzjk','gangzjk','/steel_casing$']) {
    const response = page.waitForResponse(r => r.url().includes('/catalog/resources?') &&
      [...new URL(r.url()).searchParams.values()].includes(text));
    await search.fill(text);
    assert.ok((await response).ok());
    await steel.waitFor();
  }
  await search.fill('mekanism:steel_casing');
  await range.filter({hasText:/共 1 项/}).waitFor();
  await steel.locator('img').waitFor();
  await locale.selectOption('en_us');
  await steel.filter({hasText:'Steel Casing'}).waitFor();
  await locale.selectOption('zh_cn');
  await steel.filter({hasText:'钢质机壳'}).waitFor();
  await search.blur();
  await steel.hover();
  await page.keyboard.press('r');
  await page.locator('.rg-focus-id').filter({hasText:'mekanism:steel_casing'}).waitFor();
  await page.locator('.rg-pos').filter({hasText:/1 \/ 1/}).waitFor();
  const deepLink = page.url();
  await page.goto(deepLink);
  await page.locator('.rg-pos').waitFor();
  if (await button('查看原包配方').isVisible()) await button('查看原包配方').click();
  await page.locator('button.archive-file[title="data/mekanism/recipe/steel_casing.json"]').click({timeout: 45000});
  await page.locator('pre').filter({hasText:'mekanism:steel_casing'}).waitFor();
  await button('关闭原文件预览').click();
  await page.locator('pre').filter({hasText:'mekanism:steel_casing'}).waitFor({state:'hidden'});
  await page.goto(index+'&q=mekanism%3Asteel_casing');
  await search.blur();
  await steel.hover();
  await page.keyboard.press('u');
  await page.locator('[aria-label="关系方向"] .on-view').filter({hasText:/作为原料 21/}).waitFor();
  console.error('194-mod mounted catalog browser passed, including sorts, filter, original preview, 21 uses and 1 output');
});
