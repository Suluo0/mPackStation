"""Record observed performance and gate results without changing historical evidence."""
import datetime
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[5]
EVIDENCE = Path(__file__).resolve().parent
REPORT = "docs/active/tests/catalog-performance-investigation-2026-10-14.md"
now = datetime.datetime.now(datetime.timezone(datetime.timedelta(hours=8))).isoformat(timespec="seconds")
full = json.loads((EVIDENCE / "full-pipeline-result.json").read_text(encoding="utf-8"))
assert full["mods"] == 194 and full["totalMs"] == 661628
go_log = (EVIDENCE / "go-all.log").read_text(encoding="utf-8-sig")
packages = sum(line.startswith("ok  ") for line in go_log.splitlines())
assert packages == 16 and "FAIL" not in go_log
assert "built in" in (EVIDENCE / "frontend-build.log").read_text(encoding="utf-8-sig")
assert "passed" in (EVIDENCE / "http-boundary.log").read_text(encoding="utf-8-sig")
gates = {"go_all_exit": 0, "go_packages_ok": packages, "go_vet_exit": 0,
         "frontend_build_exit": 0, "http_boundary_exit": 0, "diff_check_exit": 0,
         "prior_five_pass": 5, "production_batching_and_atomicity_regressions_exit": 0}

paths = [
    "apps/server/internal/store/catalog_generation_repo.go",
    "apps/server/internal/store/catalog_write_groups.go",
    "apps/server/internal/store/pack_repo.go",
    "apps/server/internal/store/pack_scoped_repo.go",
    "apps/server/internal/store/mod_content_repo.go",
    "apps/server/internal/store/catalog_publisher_batch_regression_test.go",
    "apps/server/internal/service/mod_content_performance_test.go",
]
fingerprints = {p: hashlib.sha256((ROOT / p).read_bytes()).hexdigest() for p in paths}
(EVIDENCE / "source-fingerprints.json").write_text(json.dumps(fingerprints, indent=2) + "\n", encoding="utf-8")
summary = {
    "recorded_at": now, "owner": "current_primary_agent", "report": REPORT,
    "implementation": "production SQL grouping template repair and transaction-local prepared statement reuse",
    "functional_gates": gates, "full_pipeline": full, "probe_exit": 0,
    "requested_threshold_seconds": 60, "threshold_met": False,
    "paired_75_mod_profile_seconds": {"before": 69.3387323, "after": 47.0104617},
    "production_100_item_sql": {"before": 400, "after": 8, "transactions_after": 1, "readable_entries": 100},
    "storage_diagnostic_75_mods": {"definitions": 114174, "legacy_rows": 114174,
       "definition_payload_bytes": 175305578, "legacy_payload_bytes": 175305578, "database_page_bytes": 859652096},
    "diagnostic_ablation_seconds": 41.2139248,
    "ablation_limit": "disposable DB only; not CPU-profiled; cannot attribute time delta solely to invalidation triggers",
    "shared_environment_actions": False, "source_schema": 51, "new_migrations_this_scope": False,
    "real_game_actions": False, "git_commit_or_push": False,
    "performance_limitations": ["one run, not P95", "OS cache and background load uncontrolled",
       "fresh semantic fixture, not shared historical DB", "excludes network, fixture setup, queue and startup scan"],
    "not_claimed": ["race", "Rust rerun", "full frontend contract rerun", "shared dynamic acceptance"],
    "remaining": ["F-02 single immutable source body", "F-05/B-09 shared and incremental source projections",
       "final dependency icon cache", "F-07 reader lifetime and GC", "60-second acceptance"],
}
(EVIDENCE / "summary.json").write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
state_path = ROOT / "docs/active/project-state/state.json"
state = json.loads(state_path.read_text(encoding="utf-8-sig"))
state.setdefault("architecture_review", {})["performance_investigation_20261014"] = summary
state["checkpoint"]["updated_at"] = now
state["next_session"]["first_action"] = "先读catalog-performance-investigation-2026-10-14.md与写放大ADR。当前194模组完整冷语义处理661.628秒，60秒未达；两处局部SQL优化已修且门禁通过。下一架构主线先F-02单份来源正文，再F-05/B-09共享投影与增量绑定，保留完整语义、发布fence和F-07生命周期。不得把9.22秒提取当完成；共享重启/迁移仍需当轮明示。"
read_first = state["next_session"].setdefault("read_first", [])
for path in [REPORT, "docs/active/decisions/ADR-2026-10-14-parse-and-publication-write-amplification.md"]:
    if path not in read_first:
        read_first.insert(0, path)
state_path.write_text(json.dumps(state, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")

handoff_path = ROOT / "docs/active/project-state/HANDOFF.md"
handoff = handoff_path.read_text(encoding="utf-8-sig")
title = "# 主Agent实包性能排查与局部修复"
assert title not in handoff
current = f"""{title} · {now}

完整194模组生产解析→目录发布在空的临时fixture中为**661.628秒（约11分钟）**，60秒未达。拆解：解析入库155.378秒、图标/落盘53.823秒、发布436.216秒；发布包含368.6万逻辑操作、23.54万SQL、3257批写事务，名称排序单独141.298秒/123.6万操作。此前480秒是中止下界，不能当完整基线；9.22秒提取不是整包完成。

主Agent已修真实模板漂移（100物品400→8 SQL、1事务、100条可读）及事务内SQL复用（同75模组CPU采样69.339→47.010秒）。正文双写已量化：75模组各175.3MB正文存两份、库约860MB。F-02/F-05/B-09仍开放，下一结构主线是单份来源事实与共享/增量投影，不继续靠小参数微调宣称60秒。

Go16包/vet、前端tsc/build、HTTP边界、diff、原5项overlay及原子性/批写预算回归全部PASS。未新增migration、未动共享服务/库/原实例、未运行真实游戏、未提交或推送。详见[排查报告](../tests/catalog-performance-investigation-2026-10-14.md)、[证据](../tests/evidence/catalog-performance-investigation-2026-10-14/README.md)、[写放大ADR](../decisions/ADR-2026-10-14-parse-and-publication-write-amplification.md)。下方记录保留各自历史窗口。

"""
feature = """
### 2026-10-14 · 主Agent性能排查、局部写入修复与完整实包计时

- 状态：两处SQL优化已实现并通过门禁；60秒目标及F-02/F-05/B-09结构重构未完成。
- 进展：生产批处理模板统一；已存在key复用；解析事务内prepare缓存，原子性/权限/SecretBox要求保留。
- 验证：100物品400→8 SQL；同75模组采样69.339→47.010秒；194模组完整661.628秒，名称排序141.298秒。Go16包/vet、tsc/build、边界及原5项回归通过。
- 相关产物：[性能排查](../tests/catalog-performance-investigation-2026-10-14.md)、[证据](../tests/evidence/catalog-performance-investigation-2026-10-14/README.md)。

"""
assert "## 项目功能进展" in handoff
handoff = handoff.replace("## 项目功能进展", "## 项目功能进展\n" + feature, 1)
handoff_path.write_text(current + handoff, encoding="utf-8")

history = ROOT / "docs/active/project-state/history/2026-10-14-catalog-performance-investigation.md"
history.write_text(current.replace("../tests/", "../../tests/").replace("../decisions/", "../../decisions/") + "\n功能验证通过与性能目标未达分开记录；用户验收未取得。历史权限/准入修复未撤销，全部52项架构重构没有据此关闭。源码摘要与完整测量/门禁绑定，未提交/推送。\n", encoding="utf-8")
ledger_path = ROOT / "docs/active/issues/architecture-defects-2026-10-13.md"
ledger = ledger_path.read_text(encoding="utf-8-sig")
notice = f"> **性能排查更新（{now}）**：同194模组完整冷语义空库处理661.628秒，60秒未达。生产SQL模板与事务内prepare两处已修（100物品400→8 SQL；同75模组采样69.339→47.010秒），但发布仍368.6万逻辑操作，名称排序141.298秒。75模组175.3MB正文双份存储已量化；F-02/F-05/B-09/F-07继续开放。详见[性能排查](../tests/catalog-performance-investigation-2026-10-14.md)。共享未重启/迁移。\n\n"
ledger = ledger.replace("精确各副本占比未测", "75模组实测175.3MB正文分别保存在definition及兼容mod_content，库约860MB（非全库副本比例）")
ledger_path.write_text(notice + ledger, encoding="utf-8")
old_report = ROOT / "docs/active/tests/primary-repair-and-performance-2026-10-14.md"
old = old_report.read_text(encoding="utf-8-sig")
old_report.write_text("> 本文是权限/准入修复时的历史性能窗口。后续主Agent已修两处SQL问题并取得完整661.628秒实测，见[后续性能排查](catalog-performance-investigation-2026-10-14.md)。本文480秒为预算中止下界，最后recipes的26.303秒为中止时部分阶段，不是完整配方耗时；不能作为后续完整耗时的前后对照。\n\n" + old, encoding="utf-8")
print(json.dumps({"recorded_at": now, "packages_ok": packages, "source_fingerprints": len(fingerprints), "full_seconds": full["totalMs"] / 1000}, ensure_ascii=False))
