import json, re, hashlib
from pathlib import Path
from datetime import datetime, timezone, timedelta

root=Path(__file__).resolve().parents[5]
evidence=Path(__file__).resolve().parent
stamp=datetime.now(timezone(timedelta(hours=8))).isoformat(timespec='seconds')
report='docs/active/tests/primary-repair-and-performance-2026-10-14.md'
fingerprints=json.loads((evidence/'source-fingerprints.json').read_text())
assert all(hashlib.sha256((root/x['path']).read_bytes()).hexdigest()==x['sha256'] for x in fingerprints)

summary={
 'recorded_at':stamp,'owner':'current_primary_agent','authorization':'user explicitly requested primary agent repair; WorkBuddy not delegated',
 'report':report,'implementation':'invocation-local authority, launcher durable admission, B-10 candidate contract correction',
 'functional_gates':{'go_all_exit':0,'go_packages_ok':16,'go_vet_exit':0,'frontend_build_exit':0,'http_boundary_exit':0,'resourcefs_packages_ok':2,'diff_check_exit':0,'prior_four_pass':4,'prior_five_pass':5,'schema49_50_to51_pass':True},
 'performance':{'requested_threshold_seconds':60,'threshold_met':False,'scope':'194 selected installed mod JARs and cached vanilla; fresh disposable DB; shared DB untouched; OS cache uncontrolled',
   'archives':194,'bytes':1174738291,'extraction_seconds':9.220,'raw_read_seconds':1.156,'hash_seconds':2.185,'extract_icons_seconds':5.878,
   'parse_error_count':1333,'persist_75_mods_seconds':63.770,'full_pipeline_observed_seconds':480.036,'full_pipeline_completed':False,'probe_exit':1,'probe_stop_reason':'8-minute context budget exhausted during catalog publication',
   'catalog_stage_ms':{'vanilla_input':9420,'source_snapshot':4033,'resolve_content':4531,'render_icons_and_blobs':52774,'generation_publish_partial':202880},
   'publication_phase_ms':{'fingerprint':1260,'inputs_and_winners':2745,'project_recipes':30922,'items':77692,'blocks':63955,'recipes':26303}},
 'source_schema':51,'shared_schema_read_only_observation':49,
 'shared_environment_actions':False,'real_game_actions':False,'git_commit_or_push':False,
 'remaining':['B-10 SQL migration','R-08 complete immutable installation plan/journal/recovery','R-11 instance-level and cross-operation lifecycle','B-14 other domains and complete input/side-effect recovery','F-02/F-05 performance architecture','B-16','B-20','B-11','R-05 remaining','R-13'],
 'not_claimed':['race (CGO_ENABLED=0)','Rust rerun','full frontend contract rerun','shared environment dynamic acceptance','complete real-pack finish time or 60s compliance'],
}
(evidence/'summary.json').write_text(json.dumps(summary,ensure_ascii=False,indent=2)+'\n',encoding='utf-8')

def read_doc(path):
 raw=path.read_bytes();text=raw.decode('utf-8-sig')
 return text,'\r\n' if '\r\n' in text else '\n','utf-8-sig' if raw.startswith(b'\xef\xbb\xbf') else 'utf-8'
def write_doc(path,text,newline,encoding):
 path.write_bytes(text.replace('\r\n','\n').replace('\n',newline).encode(encoding))

p=root/'docs/active/project-state/state.json'
text,nl,enc=read_doc(p);state=json.loads(text)
state.setdefault('architecture_review',{})['primary_repair_20261014']=summary
state['checkpoint']['updated_at']=stamp
state['checkpoint']['note']='用户授权当前主Agent直接修本轮阻断；调用级权限隔离及启动器准入源码/fixture已接入，Go/vet/build及原9项通过。当前194模组提取9.22秒，临时库完整解析/入库/发布跑到480秒未完成，60秒目标未达标。共享schema49未重启/迁移，源码51；B-10只统一契约未搬SQL，完整恢复及性能架构仍未完成。'
if report not in state['next_session']['read_first']:state['next_session']['read_first'].insert(0,report)
state['next_session']['first_action']='先读2026-10-14主Agent修复/性能报告：本轮权限隔离和启动器持久准入已接入并通过fixture；共享环境未加载。性能为当前重点：194模组提取9.22秒，但完整冷语义流程480秒尚未发布完，60秒未达标。先设计F-02/F-05统一持久事实、包引用/增量投影和依赖摘要图标缓存，保留完整语义/预算/原子发布；B-10完整迁移及R-08恢复仍需后续实施。共享环境动作需当轮明示授权。'
state['next_session']['architecture_repairs']='authorized_primary_agent_current_review_scope; broader remaining scope recorded separately'
write_doc(p,json.dumps(state,ensure_ascii=False,indent=2)+'\n',nl,enc)

p=root/'docs/active/project-state/HANDOFF.md';text,nl,enc=read_doc(p)
intro=f'''# 主Agent接手修复与当前性能结论 · {stamp}

用户明确授权“你直接修”，当前主Agent亲自完成本轮调用级权限隔离、启动器持久准入及B-10候选契约修正，没有交给WorkBuddy/子代理。正式回归、原9项overlay、Go16包/vet、前端tsc/build、HTTP边界、schema49/50→51 fixture通过。源码51，共享只读确认仍49，未起停或迁移服务，未运行真实游戏，未提交或推送。

**用户重点的一分钟目标当前未达标**：194模组1.17GB单纯读取/校验/提取9.220秒；生产解析/持久化/目录发布在空的临时fixture库中跑到480.036秒仍未完成，8分钟预算耗尽。75模组解析+入库已63.770秒；包级图标约52.774秒，items发布77.692秒、blocks63.955秒。不能用9秒提取冒充完整目录可用，不能把历史555秒当成当前完整结束秒数。

详见[本轮修复与性能报告](../tests/primary-repair-and-performance-2026-10-14.md)、[证据](../tests/evidence/primary-repair-2026-10-14/README.md)及[准入ADR](../decisions/ADR-2026-10-14-invocation-authority-and-launcher-admission.md)。完整B-14/R-08/R-11/B-10及性能架构仍未完成，未知operation当前拒绝同task重放而不是自动修复。下一重点是F-02/F-05的数据布局/重复持久化/增量投影，不能承诺尚未验证的60秒。

下方“只审查不修复”和第三批失败是历史窗口；本段用户授权与实际修复更新其范围，原失败fixture及审查证据保留。

'''
feature='''### 2026-10-14 · 主Agent接手权限/准入修复及实包计时

- 状态：本轮源码与fixture改善；完整架构/动态验收未完成，60秒性能目标失败。
- 进展：每轮独享authority；安装/启动前持久准入，session共事务、失败不启动、未知不重复。B-10只统一实施契约。
- 验证：原9项及正式回归PASS；Go16包/vet、tsc/build、schema49/50→51通过。实包194模组提取9.22秒，空库完整处理480秒仍未完成。
- 相关产物：[交付/性能报告](../tests/primary-repair-and-performance-2026-10-14.md)、[证据](../tests/evidence/primary-repair-2026-10-14/README.md)。

'''
assert '## 项目功能进展' in text
write_doc(p,intro+text.replace('## 项目功能进展','## 项目功能进展\n\n'+feature,1),nl,enc)

p=root/'docs/active/issues/architecture-defects-2026-10-13.md';text,nl,enc=read_doc(p)
notice=f'> **主Agent直接修复与性能核查（{stamp}）**：用户授权接手。B-14共享权限串用已改为调用级独享视图；启动器持久准入/会话共事务、未知拒绝同task重放已接入schema51并通过fixture；原9项仍PASS。B-10只修候选契约未搬SQL，完整恢复/全部副作用仍未验收。当前194模组提取9.22秒，但临时空库完整处理480秒仍未完成，60秒目标未达；F-02/F-05等性能架构仍待推进。详见[修复/性能报告](../tests/primary-repair-and-performance-2026-10-14.md)。共享schema49未重启/迁移；旧失败记录保留为历史。\n\n'
old='**源码改善＋第三批独立验收未通过：事务内业务fence已接入若干路径，共享服务权限串用及启动器准入仍缺。** service/api.bindFenced、publish_task.handlePublishTask、launcher_task；详见第三批复核'
new='**源码改善：调用级权限隔离及启动器持久准入已接入；全部副作用/固定输入/恢复仍未整体验收。** service/api.withFencedCommit、launcher_admission、store.launcher_operations；详见2026-10-14修复/性能报告'
assert old in text
text=text.replace(old,new,1)
text=text.replace('**源码改善+缺口：全实例锁已贯穿，安装无持久提交/恢复。**','**源码改善+缺口：全实例锁、后端单次准入已接入，内核安装提交/固定计划/恢复仍欠缺。**',1)
write_doc(p,notice+text,nl,enc)

history=f'''# 2026-10-14 主Agent接手修复与实包性能核查

用户授权直接修复，未再派给WorkBuddy。当前主Agent完成调用级权限隔离、启动器持久operation准入及会话共事务，补充取消/回滚/未知结果拒重复/旧库升级测试；B-10修正候选契约，源码SQL迁移未实施。

Go全量16包/vet、前端tsc/build、HTTP边界、原9项、schema49/50→51 fixture通过。完整恢复/全部架构没有因此完成。

用户关注的一分钟目标没有达到：当前194模组1.17GB提取9.220秒；临时空库生产解析/持久化/目录发布480.036秒仍未完成。持久化、包级图标和全量投影是当前主线，JEI使用已加载游戏注册表的成本边界不同。下一步先推进统一持久事实/包引用/增量投影及依赖摘要图标缓存设计，不用提取耗时冒充完整可用。

[交付报告](../../tests/primary-repair-and-performance-2026-10-14.md) / [证据](../../tests/evidence/primary-repair-2026-10-14/README.md)。源码51仅fixture加载，共享仍49；没有共享环境动作、真实游戏、提交或推送。记录时间{stamp}。
'''
(root/'docs/active/project-state/history/2026-10-14-primary-repair-and-performance.md').write_text(history,encoding='utf-8')
print(json.dumps({'recorded_at':stamp,'functional_gates':'passed','performance_60s':'failed','full_pipeline_completed':False},ensure_ascii=False))
