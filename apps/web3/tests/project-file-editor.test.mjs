import assert from 'node:assert/strict';
import {mkdtemp,rm,writeFile} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';
import {build} from 'esbuild';

const dir=await mkdtemp(join(tmpdir(),'mpack-project-file-editor-'));
try {
  const result=await build({entryPoints:['src/panels/projectFileEditor.ts'],bundle:true,write:false,platform:'node',format:'esm'});
  const modulePath=join(dir,'editor.mjs');await writeFile(modulePath,result.outputFiles[0].text);
  const editor=await import(pathToFileURL(modulePath).href);
  assert.equal(editor.encodeProjectFileText('竹门').byteLength,6);
  assert.equal(editor.encodeProjectFileText('x'.repeat(1024*1024)).byteLength,1024*1024);
  assert.throws(()=>editor.encodeProjectFileText('竹'.repeat(1024*1024)),/超过 1 MiB/);
} finally {await rm(dir,{recursive:true,force:true});}
