import type {ModContentItem} from '../api/modContent';

export type Languages=Map<string,string>;
export const object=(v:unknown):Record<string,unknown>|null=>v!==null&&typeof v==='object'&&!Array.isArray(v)?v as Record<string,unknown>:null;
const string=(v:unknown)=>typeof v==='string'?v:'';

/** Plain text only: never execute component click events or render markup. */
export function componentText(value:unknown,language:Languages,depth=0):string {
  if(depth>32)return '（文字层级过深，请查看完整定义）';
  if(typeof value==='string'||typeof value==='number'||typeof value==='boolean')return String(value);
  if(Array.isArray(value))return value.map(v=>componentText(v,language,depth+1)).join('');
  const part=object(value);if(!part)return '';
  let text=string(part.text);
  if(typeof part.translate==='string') {
    const args=Array.isArray(part.with)?part.with.map(v=>componentText(v,language,depth+1)):[];
    let sequential=0;
    text=(language.get(part.translate)??(string(part.fallback)||`［缺少译文：${part.translate}］`)).replace(/%%|%(?:(\d+)\$)?s/g,(match,index)=>match==='%%'?'%':args[index?Number(index)-1:sequential++]??match);
  }
  if(!text && (part.selector||part.score||part.nbt))text='（游戏中动态显示的文字）';
  return text+(Array.isArray(part.extra)?part.extra.map(v=>componentText(v,language,depth+1)).join(''):'');
}

export type Advancement={id:string;source:ModContentItem;title:string;description:string;parent:string;icon:string;frame:string;hidden:boolean;category:'game'|'recipe'|'hidden';criteria:Map<string,{label:string;trigger:string;conditions:unknown;custom:boolean}>;groups:string[][];issues:string[];rewards:Record<string,unknown>};
const triggers:Record<string,string>={
  'minecraft:inventory_changed':'背包发生变化','minecraft:recipe_unlocked':'解锁配方','minecraft:impossible':'由指令或其它机制授予',
  'minecraft:location':'到达指定位置','minecraft:player_killed_entity':'击杀生物','minecraft:entity_killed_player':'被生物击杀',
  'minecraft:consume_item':'食用或使用物品','minecraft:enter_block':'进入方块','minecraft:changed_dimension':'切换维度',
  'minecraft:tick':'检查玩家状态','minecraft:enchanted_item':'为物品附魔','minecraft:used_ender_eye':'使用末影之眼',
  'minecraft:placed_block':'放置方块','minecraft:interact_with_entity':'与生物交互','minecraft:tame_animal':'驯服动物',
  'minecraft:bred_animals':'繁殖动物','minecraft:filled_bucket':'装满桶','minecraft:fishing_rod_hooked':'钓竿钩住目标',
  'minecraft:killed_by_crossbow':'用弩击杀目标','minecraft:avoid_vibration':'避免产生振动','minecraft:slept_in_bed':'在床上睡觉',
};
export function advancement(item:ModContentItem,language:Languages):Advancement {
  const payload=object(item.payload),display=object(payload?.display),criteria=new Map<string,{label:string;trigger:string;conditions:unknown;custom:boolean}>(),issues:string[]=[];
  if(item.parseError||!payload)issues.push('这条进度的定义无法完整读取。');
  for(const [id,value] of Object.entries(object(payload?.criteria)??{})) {
    const criterion=object(value),trigger=string(criterion?.trigger);
    const custom=trigger.includes(':')&&!trigger.startsWith('minecraft:');
    const label=triggers[trigger]??(trigger?custom?`模组条件：${trigger}`:`触发器：${trigger}`:'未提供触发条件');
    criteria.set(id,{label,trigger,custom,conditions:criterion?.conditions??{}});
    if(!trigger)issues.push('有条件没有提供触发方式。');
  }
  let groups:string[][]=[];
  if(payload?.requirements===undefined)groups=[...criteria.keys()].map(id=>[id]);
  else if(Array.isArray(payload.requirements)&&payload.requirements.length&&payload.requirements.every(g=>Array.isArray(g)&&g.length&&g.every(id=>typeof id==='string')))
    groups=payload.requirements as string[][];
  else issues.push('达成条件组的定义不完整，请查看完整定义。');
  if(!criteria.size)issues.push('尚未读到可用的达成条件。');
  if(groups.some(g=>g.some(id=>!criteria.has(id))))issues.push('条件组引用了未定义的条件。');
  const rewards=object(payload?.rewards)??{},icon=object(display?.icon);
  const category=display?'game':Array.isArray(rewards.recipes)&&rewards.recipes.length?'recipe':'hidden';
  return {id:item.key,source:item,title:display?componentText(display.title,language)||'未命名进度':category==='recipe'?`配方解锁 · ${item.key.split('/').pop()?.replace(/_/g,' ')}`:'隐藏进度',
    description:componentText(display?.description,language),parent:string(payload?.parent),icon:string(icon?.id)||string(icon?.item),frame:string(display?.frame)||'task',hidden:display?.hidden===true,
    category,criteria,groups,issues:[...new Set(issues)],rewards};
}

export function ancestry(id:string,byId:Map<string,Advancement>):{nodes:Advancement[];missing:string;cycle:boolean} {
  const nodes:Advancement[]=[],seen=new Set<string>();let next=id;
  while(next) {
    if(seen.has(next))return {nodes:nodes.reverse(),missing:'',cycle:true};seen.add(next);
    const node=byId.get(next);if(!node)return {nodes:nodes.reverse(),missing:next,cycle:false};
    nodes.push(node);next=node.parent;
  }
  return {nodes:nodes.reverse(),missing:'',cycle:false};
}

export function advancementRows(nodes:Advancement[]):{node:Advancement;depth:number}[] {
  const ids=new Set(nodes.map(n=>n.id)),children=new Map<string,Advancement[]>(),result:{node:Advancement;depth:number}[]=[],seen=new Set<string>();
  for(const node of nodes){const parent=ids.has(node.parent)?node.parent:'';const list=children.get(parent)??[];list.push(node);children.set(parent,list);}
  const walk=(root:Advancement)=>{const stack=[{node:root,depth:0}];while(stack.length){const row=stack.pop()!;if(seen.has(row.node.id))continue;seen.add(row.node.id);result.push(row);for(const child of [...(children.get(row.node.id)??[])].reverse())stack.push({node:child,depth:row.depth+1});}};
  for(const root of children.get('')??[])walk(root);
  for(const node of nodes)if(!seen.has(node.id))walk(node);
  return result;
}

export const CONDITION_FIELDS:Record<string,string>={player:'玩家',items:'物品',item:'物品',entity:'生物',predicate:'要求',location:'位置',biomes:'群系',dimension:'维度',effects:'效果',enchantments:'附魔',count:'数量',min:'至少',max:'至多',type:'类型',condition:'判定方式',block:'方块',distance:'距离',damage:'伤害',amount:'数值',unique_entity_types:'生物种类数',recipes:'配方',recipe_id:'配方',advancements:'玩家进度',slots:'背包位置',nbt:'附加数据',equipment:'装备',min_level:'最低等级',max_level:'最高等级',source_entity:'来源生物',target_entity:'目标生物',level:'等级',durability:'耐久',components:'物品属性',entity_type:'生物种类'};
export function resourceName(id:string,language:Languages,items:ReadonlyMap<string,{displayName:string}>):string {
  const item=items.get(id);if(item)return item.displayName;
  const [namespace,path]=id.split(':');if(!path)return id;
  for(const kind of ['entity','biome','effect','enchantment','dimension','block','item']) {
    const name=language.get(`${kind}.${namespace}.${path.replace(/\//g,'.')}`);if(name)return name;
  }
  return id;
}
