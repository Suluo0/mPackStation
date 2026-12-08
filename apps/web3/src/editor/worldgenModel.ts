import type {ModContentItem} from '../api/modContent';
import {object,type Languages} from './advancementModel';

const labels: Record<string,string> = {
  biome: '群系', configured_feature: '已配置地形特征', placed_feature: '地形特征放置',
  noise_settings: '噪声设置', density_function: '密度函数', noise: '噪声参数',
  configured_carver: '地形雕刻', world_preset: '世界预设', flat_level_generator_preset: '超平坦预设',
  structure_set: '结构集合', processor_list: '结构处理器', template_pool: '结构模板池',
};

export function describeWorldgen(item: ModContentItem, language: Languages) {
  const subkind = item.path.match(/\/worldgen\/([^/]+)\//)?.[1] ?? '';
  const [namespace, key] = item.key.split(':', 2);
  const translation = key && subkind === 'biome' ? language.get(`biome.${namespace}.${key.replace(/\//g, '.')}`) : undefined;
  const payload = object(item.payload);
  const facts: {label: string; value: string}[] = [];
  if (payload && !item.parseError) {
    const number = (value: unknown): value is number => typeof value === 'number' && Number.isFinite(value);
    const temperature = payload.temperature, downfall = payload.downfall;
    if (subkind === 'biome') {
      if (number(temperature)) facts.push({label: '温度', value: String(temperature)});
      if (number(downfall)) facts.push({label: '降水量参数', value: String(downfall)});
      if (typeof payload.has_precipitation === 'boolean') {
        facts.push({label: '允许降水', value: payload.has_precipitation ? '是' : '否'});
      } else if (typeof payload.precipitation === 'string') {
        facts.push({label: '降水类型', value: ({rain:'雨',snow:'雪',none:'无'} as Record<string,string>)[payload.precipitation] ?? payload.precipitation});
      }
      const effects = object(payload.effects);
      for (const [field,label] of Object.entries({sky_color:'天空颜色',fog_color:'雾颜色',water_color:'水颜色',water_fog_color:'水雾颜色'})) {
        const value = effects?.[field];
        if (number(value) && Number.isInteger(value) && value >= 0 && value <= 0xFFFFFF) {
          facts.push({label, value: '#' + value.toString(16).padStart(6,'0').toUpperCase()});
        }
      }
    }
    if (typeof payload.type === 'string') facts.push({label:'定义类型',value:payload.type});
    if (typeof payload.feature === 'string') facts.push({label:'地形特征',value:payload.feature});
    if (Array.isArray(payload.placement)) facts.push({label:'放置规则数',value:String(payload.placement.length)});
  }
  return {name:translation ?? (item.key || item.id), translated:!!translation, category:labels[subkind] ?? (subkind || '其它地形资源'), facts};
}

