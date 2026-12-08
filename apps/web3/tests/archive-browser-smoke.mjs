// Headless UI smoke using intercepted HTTP fixtures; binds no service or port.
import assert from 'node:assert/strict';
import {readFile,mkdir,writeFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
import {resolve,join} from 'node:path';
import {build} from 'esbuild';
import {chromium} from 'playwright-core';

const web=fileURLToPath(new URL('../',import.meta.url));
const output=resolve(web,'../../docs/active/tests/evidence/archive-index-production-2026-10-26');
await mkdir(output,{recursive:true});
const fixture=JSON.parse(await readFile(join(web,'src/api/fixtures/archive.json'),'utf8'));
const source=fixture.search.items[0].source,sha=fixture.directory.revision;
const compiled=await build({stdin:{contents:`import React from 'react';import {createRoot} from 'react-dom/client';import {ArchiveBrowser} from './src/panels/ArchiveBrowser';import './src/styles/base.css';import './src/app/frame.css';import './src/styles/tokens.css';import './src/styles/themes.css';import './src/ui/ui.css';import './src/panels/panels.css';createRoot(document.getElementById('root')).render(<ArchiveBrowser pack="fixture-pack" source=${JSON.stringify(source)} label="实包文件浏览"/>);`,loader:'tsx',resolveDir:web},bundle:true,write:false,platform:'browser',format:'iife',jsx:'automatic',outdir:join(web,'.tmp/archive-browser-smoke'),define:{'process.env.NODE_ENV':'"production"'}});
const browser=await chromium.launch({executablePath:process.env.MPACK_CHROME_PATH||'C:/Program Files/Google/Chrome/Application/chrome.exe',headless:true});
try{
  const page=await browser.newPage({viewport:{width:1180,height:800}});
  const calls=[],errors=[];let searches=0;
  page.on('pageerror',e=>errors.push(e.message));
  const directory=path=>({items:[{name:path.split('/').at(-1),path,directory:!path.endsWith('.json'),ambiguous:false}],next_cursor:null,total:1,revision:sha});
  await page.route('http://archive.test/**',async route=>{
    const u=new URL(route.request().url());
    if(u.pathname==='/'){await route.fulfill({contentType:'text/html',body:'<html data-theme="dark"><body style="margin:0;background:var(--mc-bg);color:var(--mc-text)"><div id="root"></div></body></html>'});return;}
    calls.push(u.pathname+u.search);
    let body;
    if(u.pathname.endsWith('/preview')){
      assert.equal(u.searchParams.get('revision'),sha);body=fixture.preview;
    }else if(u.pathname.endsWith('/search')){
      searches++;body=searches===1?{...fixture.search,complete:false,ready:[],pending:[source],items:[],total:0}:fixture.search;
    }else{
      const path=u.searchParams.get('path')||'';
      body=path===''?fixture.directory:path==='data'?directory('data/testmod'):path==='data/testmod'?directory('data/testmod/recipe'):directory('data/testmod/recipe/simple.json');
    }
    await route.fulfill({contentType:'application/json',body:JSON.stringify(body)});
  });
  await page.goto('http://archive.test/');
  for(const file of compiled.outputFiles.filter(f=>f.path.endsWith('.css')))await page.addStyleTag({content:file.text});
  await page.addStyleTag({content:'*{box-sizing:border-box}body{font:13px system-ui}.archive-browser{box-sizing:border-box}'});
  await page.addScriptTag({content:compiled.outputFiles.find(f=>f.path.endsWith('.js')).text});
  await page.getByRole('button',{name:'浏览原文件',exact:true}).click();
  await page.getByRole('button',{name:'data',exact:true}).click();
  await page.getByRole('button',{name:'testmod',exact:true}).click();
  await page.getByRole('button',{name:'recipe',exact:true}).click();
  await page.getByRole('button',{name:'simple.json',exact:true}).click();
  const text=page.getByLabel('原文件预览').locator('pre');await text.waitFor();assert.equal(await text.textContent(),fixture.preview.text);
  assert.equal(calls.some(c=>c.includes('/search')),false,'browsing should not require indexing');
  await page.getByLabel('搜索原包文件').fill('simple');
  await page.getByRole('status').waitFor();
  await page.getByRole('button',{name:'data/testmod/recipe/simple.json',exact:true}).waitFor();
  assert.ok(searches>=2,'partial search must refresh to completed results');
  await page.screenshot({path:join(output,'browser-desktop.png')});
  await page.setViewportSize({width:390,height:844});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,'mobile horizontal overflow');
  await page.screenshot({path:join(output,'browser-mobile.png')});
  await page.keyboard.press('Escape');await page.getByLabel('原包文件列表').waitFor({state:'detached'});
  assert.equal(calls.some(c=>c.includes('/parse')||c.includes('/catalog')),false);
  assert.deepEqual(errors,[]);
  const result={pass:true,checks:['original directory navigation before indexing','revision-pinned preview','partial-to-complete search','desktop/mobile layout','Escape cleanup','no semantic parse/catalog requests'],httpFixtureRequests:calls.length,scope:'headless Chromium with intercepted Go route fixtures; no running development service'};
  await writeFile(join(output,'browser.json'),JSON.stringify(result,null,2)+'\n');console.log(JSON.stringify(result));
}finally{await browser.close();}
