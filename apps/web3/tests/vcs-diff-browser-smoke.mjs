// Browser contract smoke with intercepted HTTP; no listening service.
import assert from 'node:assert/strict';
import {fileURLToPath} from 'node:url';
import {build} from 'esbuild';
import {chromium} from 'playwright-core';

const web=fileURLToPath(new URL('../',import.meta.url));
const compiled=await build({stdin:{contents:[
  "import React from 'react';import {createRoot} from 'react-dom/client';",
  "import {MemoryRouter} from 'react-router-dom';import {VcsPanel} from './src/panels/VcsPanel';",
  "createRoot(document.getElementById('root')).render(<MemoryRouter initialEntries={['/?pack=fixture']}><VcsPanel/></MemoryRouter>);",
].join(''),loader:'tsx',resolveDir:web},bundle:true,write:false,platform:'browser',format:'iife',jsx:'automatic',define:{'process.env.NODE_ENV':'"production"'}});
const path='kubejs/data/minecraft/recipe/iron_block.json';
const definition='{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"minecraft:diamond"}],"result":{"id":"minecraft:iron_block"}}';
const patch='--- /dev/null\n+++ b/'+path+'\n@@ -0,0 +1,1 @@\n+'+definition+'\n';
const browser=await chromium.launch({executablePath:process.env.MPACK_CHROME_PATH||'C:/Program Files/Google/Chrome/Application/chrome.exe',headless:true});
try{
  const page=await browser.newPage();
  const errors=[];
  let reads=0;
  page.on('pageerror',error=>errors.push(error.message));
  await page.route('http://vcs.test/**',async route=>{
    assert.equal(route.request().method(),'GET');
    const url=new URL(route.request().url());
    if(url.pathname==='/')return route.fulfill({contentType:'text/html',body:'<div id="root"></div>'});
    const reply=(body,status=200)=>route.fulfill({status,contentType:'application/json',body:JSON.stringify(body)});
    if(url.pathname.endsWith('/status'))return reply({initialized:true,available:true,dir:'fixture',branch:'main',materialized:true,changes:[{path,status:'??'}]});
    assert.equal(url.pathname,'/api/packs/fixture/vcs/diff');
    assert.equal(url.searchParams.get('path'),path);
    if(++reads===1)return reply({error:{code:'vcs_diff_unavailable',message:'差异暂不可读'}},422);
    return reply({path,patch});
  });
  await page.goto('http://vcs.test/');
  await page.addScriptTag({content:compiled.outputFiles[0].text});
  const trigger=page.getByRole('button',{name:'查看差异 '+path});
  const modal=page.getByRole('dialog',{name:'文件差异'});
  await trigger.click();
  await modal.getByRole('alert').getByText('差异暂不可读').waitFor();
  await modal.getByRole('button',{name:'重试'}).click();
  await modal.getByLabel('差异内容').waitFor();
  assert.equal(await modal.getByLabel('差异内容').textContent(),patch);
  await page.keyboard.press('Escape');
  await modal.waitFor({state:'detached'});
  await trigger.click();
  await modal.getByLabel('差异内容').waitFor();
  await modal.getByRole('button',{name:'关闭'}).click();
  await modal.waitFor({state:'detached'});
  assert.equal(await page.getByRole('checkbox',{name:'选择 '+path}).isChecked(),false);
  assert.equal(reads,3);
  assert.deepEqual(errors,[]);
  console.log('VCS diff fixture: opening, failure, retry, exact text, Esc, reopen and close passed.');
}finally{await browser.close();}
