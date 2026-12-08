// Generate a cross-language oracle from the locked converter and production
// frontend predicate. Run explicitly when intentionally updating search rules.
import {build} from 'esbuild';
import {pinyin} from 'pinyin-pro';
import {readFile,writeFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
const appRoot=fileURLToPath(new URL('../',import.meta.url));
const metadata=JSON.parse(await readFile(new URL('../node_modules/pinyin-pro/package.json',import.meta.url),'utf8'));
if(metadata.version!=='3.29.4')throw Error('Review converter version before regenerating fixture');
const compiled=await build({entryPoints:[appRoot+'src/app/catalogSearch.ts'],bundle:true,write:false,platform:'node',format:'esm'});
const frontend=await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const names=['竹门','悦灵刷怪蛋','铁锭','铜锭','通用机械','音乐唱片','重型机械','重庆','长剑','绿宝石','重量','一生一世','不了','了不起','种子','橡木竹门','长时间','暮色森林','重新开始','转化','转盘','铀矿石','旋转','薄荷','覆盆子','觉醒','深色橡木','合金炉','末地传送门','繁體門','苔藓石砖','会长','行为','銀行','粘液球','混凝土','一把斧子','血祭坛','测试 123 竹 Minecraft 门','Bamboo Door','龘竹门'];
const cases=names.map((name,index)=>{
  const han=[...name].filter(r=>r>='\u4e00'&&r<='\u9fff').join('');
  const syllables=han?pinyin(han,{toneType:'none',type:'array'}).map(s=>s.toLowerCase()):[];
  const full=syllables.join(''),initials=syllables.map(s=>s[0]??'').join('');
  const candidates=new Set(['zhumen','zm','zmen','sgdan','shuaguaidan','yinyue','yycp','tongyong','tyjx','zzzzzz','a1','@zm','竹门',full,initials,full.slice(1,8)]);
  for(let start=0;start<syllables.length;start++){
    candidates.add(syllables.slice(start).map((s,i)=>i%2?s:s[0]).join(''));
    candidates.add(syllables.slice(start).map((s,i)=>i%2?s[0]:s).join(''));
  }
  const item={id:`fixture:resource_${index}`,displayName:name,names:[],tags:[]};
  return {id:item.id,name,syllables,full,initials,queries:[...candidates].filter(Boolean).sort().map(q=>({q,match:frontend.pinyinMatchName(item,q),textMatch:frontend.textMatchItem(item,q)}))};
});
const searchQueries=[...new Set(cases.flatMap(item=>item.queries.map(query=>query.q)))].sort();
const searchCases=searchQueries.map(q=>({q,matches:cases.filter(item=>frontend.textMatchItem({id:item.id,displayName:item.name,names:[],tags:[]},q)).map(item=>item.id).sort()}));
const output={converter:`pinyin-pro@${metadata.version}`,predicate:'apps/web3/src/app/catalogSearch.ts:pinyinMatchName/textMatchItem',cases,searchCases};
await writeFile(new URL('../../server/internal/catalogtext/testdata/frontend-pinyin.json',import.meta.url),JSON.stringify(output,null,2)+'\n');
process.stdout.write(JSON.stringify({converter:output.converter,names:cases.length,queries:cases.reduce((n,c)=>n+c.queries.length,0),searchQueries:searchCases.length})+'\n');
