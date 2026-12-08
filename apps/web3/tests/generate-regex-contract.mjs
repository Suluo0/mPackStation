// Explicit oracle generation from the production frontend predicate and Node's
// RegExp. Never invoked by a production build or a runtime catalog request.
import {build} from 'esbuild';
import {writeFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
const root=fileURLToPath(new URL('../',import.meta.url));
const compiled=await build({entryPoints:[root+'src/app/catalogSearch.ts'],bundle:true,write:false,platform:'node',format:'esm'});
const search=await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const labels=['竹门','Bamboo Door','door','DOOR','door\n','door\r\n','door\r','door\u2028','door\u2029','door door','doordoor','铁锭','Door_12','123','abc','aaa','aaab','bb','ab','aab','abbb','é','É','ſ','s','K','k','σ','ς','Σ','ß','ẞ','İ','i\u0307','😀','𠀀','x😀y','😀😀','  door  ','\t','\u00a0','\ufeff','',':door','a\nb','door/','a_b','\\door','qdoor','\\'];
const items=labels.map((label,i)=>({id:`${i%2===0?'minecraft':'demo'}:item_${String(i).padStart(3,'0')}`,displayName:label||`demo:item_${i}`,names:[{locale:'zh_cn',name:label},{locale:'en_us',name:i===0?'Bamboo Door':label},{locale:'fr_fr',name:i===1?'Porte bambou':label}],tags:i<10?['demo:doors']:[],iconStatus:'missing'}));
const patterns=[String.raw``,String.raw`door`,String.raw`DOOR`,String.raw`^door$`,String.raw`door$`,String.raw`^.$`,String.raw`^..$`,String.raw`^...$`,String.raw`.`,String.raw`[\s\S]`,String.raw`\s`,String.raw`\S`,String.raw`\w`,String.raw`\W`,String.raw`\d`,String.raw`\D`,String.raw`\bdoor\b`,String.raw`\Bdoor`,String.raw`^minecraft:.*item`,String.raw`(?<=:)item_00\d$`,String.raw`(?<!:)door`,String.raw`^(?!minecraft:).*item`,String.raw`(?=door)door`,String.raw`(?=door)*`,String.raw`(?:door|竹门)`,String.raw`[a-z]{2,4}`,String.raw`(door)\1`,String.raw`(?<word>door)\k<word>`,String.raw`(a|(b))\2`,String.raw`(?=(a+))a*b\1`,String.raw`(a)?\1`,String.raw`(a|(b))+\2`,String.raw`(?<a>a)|(?<a>b)`,String.raw`(a)(?:\1)`,String.raw`\1(a)`,String.raw`\2(a)`,String.raw`\8`,String.raw`\qdoor`,String.raw`\a`,String.raw`\x64oor`,String.raw`\u0064oor`,String.raw`\ud83d\ude00`,String.raw`[\ud800-\udfff]`,String.raw`^😀$`,String.raw`^[😀]$`,String.raw`😀+`,String.raw`\😀`,String.raw`^𠀀$`,String.raw`\u{1f600}`,String.raw`[\u{1f600}]`,String.raw`^s$`,String.raw`^k$`,String.raw`^σ$`,String.raw`^ß$`,String.raw`^é$`,String.raw`^i$`,String.raw`^İ$`,String.raw`[^]`,String.raw`[]`,String.raw`[a-b-c]`,String.raw`[z-a]`,String.raw`[`,String.raw`(`,'\\',String.raw`*`,String.raw`(?i)door`,String.raw`(?i:door)`,String.raw`(?>door)`,String.raw`(?#comment)door`,String.raw`(?'word'door)`,String.raw`(?P<word>door)`,String.raw`(?(1)a|b)`,String.raw`[[:digit:]]`,String.raw`a{2,1}`,String.raw`door/`,String.raw` door `,String.raw`(?:nonexistent)?door`,String.raw`(?:door)?`,String.raw`(?:bamboo|door)`,String.raw`bamboo.*door`,String.raw`(?<=bamboo )door`,String.raw`(?<!bamboo )door`,String.raw`[b]amboo`,String.raw`(?=bamboo)bamboo`,String.raw`a\r?$`,String.raw`\\door`,String.raw`\cA`,String.raw`\p{Letter}`];
patterns.push(String.raw`(?-i:door)`,String.raw`(?m:^door$)`,String.raw`(?s:^a.b$)`,String.raw`(?i-:door)`,String.raw`(?ii:door)`,String.raw`(?u:door)`,String.raw`(?i-i:door)`,String.raw`(?-:door)`,String.raw`(?<k>k)\k<k>`,String.raw`(?<s>σ)\k<s>`,String.raw`^ΟΣ$`);
for (const letter of 'abcdefghijklmnopqrstuvwxyz') patterns.push('\\'+letter);
const cases=[];
for(const pattern of patterns)for(const f of ['', '@mine:1','#doors:1']){
  const q='/'+pattern;
  const {conds,mode}=search.parseFilterSpec(f,'and');
  const matches=search.applyFilter(items,conds,mode).filter(item=>search.textMatchItem(item,q)).map(item=>item.id).sort();
  const query={text:q,filterMode:'and',filters:f==='@mine:1'?[{field:'namespace',text:'mine'}]:f==='#doors:1'?[{field:'tag',text:'doors'}]:[]};
  cases.push({q,f,query,matches});
}
for(const expression of ['/door','/(?<=:)item_','/(door)\\1','/[','/bamboo.*door','/竹门'])for(const mode of ['and','or']){
  const f=expression+':1,@mine:1',q='';const parsed=search.parseFilterSpec(f,mode);
  const filters=parsed.conds.filter(c=>c.on).map(c=>({field:search.condKind(c.value)==='ns'?'namespace':search.condKind(c.value),text:search.condQuery(c.value)}));
  cases.push({q,f,query:{text:q,filterMode:mode,filters},matches:search.applyFilter(items,parsed.conds,parsed.mode).map(i=>i.id).sort()});
}
const terms=items.flatMap(item=>[item.id,item.displayName,...item.names.map(name=>name.name)]);
const matcherCases=patterns.map(pattern=>({expression:pattern.trim().toLowerCase(),matches:terms.map(value=>{try{return new RegExp(pattern.trim().toLowerCase(),'i').test(value);}catch{return false;}})}));
const output={source:'production catalogSearch.ts:textMatchItem/applyFilter and Node RegExp(pattern,i)',nodeVersion:process.version,items,terms,matcherCases,cases};
await writeFile(new URL('../../server/internal/store/testdata/frontend-regex.json',import.meta.url),JSON.stringify(output)+'\n');
process.stdout.write(JSON.stringify({items:items.length,patterns:patterns.length,matcherChecks:terms.length*patterns.length,queries:cases.length})+'\n');
