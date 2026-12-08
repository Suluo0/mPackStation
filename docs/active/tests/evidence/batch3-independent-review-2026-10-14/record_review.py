"""Record this review without changing implementation or historical statuses."""
import hashlib
import json
from datetime import datetime, timezone, timedelta
from pathlib import Path

repo = Path(__file__).resolve().parents[5]
evidence = Path(__file__).resolve().parent
report = "docs/active/tests/batch3-independent-review-2026-10-14.md"
stamp = datetime.now(timezone(timedelta(hours=8))).isoformat(timespec="seconds")
baseline = json.loads((evidence / "documentation-before.json").read_text(encoding="utf-8-sig"))
for item in baseline:
    path = Path(item["Path"])
    assert hashlib.sha256(path.read_bytes()).hexdigest().upper() == item["Hash"], f"Concurrent document change: {path}"

before = json.loads((evidence / "source-before.json").read_text(encoding="utf-8-sig"))
observed = {item["path"]: item["sha256"] for item in before}
current = {str(path): hashlib.sha256(path.read_bytes()).hexdigest().upper() for path in (repo / "apps/server").rglob("*.go")}
assert observed == current, "Source changed since test baseline; re-review required"

summary = {
    "reviewed_at": stamp,
    "reviewer": "primary_agent_personally",
    "verdict": "B-14_not_accepted_shared_authority_scope_and_launcher_admission_gaps",
    "report": report,
    "head": (evidence / "head.txt").read_text(encoding="utf-8-sig").strip(),
    "tests": {
        "prior_four": {"passed": 4, "failed": 0, "exit_code": 0},
        "prior_five": {"passed": 5, "failed": 0, "exit_code": 0},
        "shared_commit": {"passed": 1, "failed": 3, "exit_code": 1},
        "existing_go_all": {"packages_ok": 16, "exit_code": 0},
        "existing_go_vet": {"exit_code": 0},
        "diff_check": {"exit_code": 0},
    },
    "source_files": len(observed),
    "source_unchanged": True,
    "findings": [
        {"id": "B-14", "priority": "P1", "evidence": "reproduced", "problem": "shared commitFn lets unrelated requests borrow revoked or wrong-pack execution authority"},
        {"id": "B-14/R-08/R-11", "priority": "architecture_admission_gap", "evidence": "source_observed_not_game_reproduced", "problem": "launcher empty Commit audit is separate from actual durable install/launch identity"},
        {"id": "B-10", "priority": "P2", "evidence": "document_observed", "problem": "corrected direction contradicts target-structure section; proposed commit port omits same-transaction business callback"},
    ],
    "not_rerun": ["resourcefs", "Rust", "Node24_frontend", "shared_schema", "old_live_credentials_upgrade", "real_HTTP_competition", "real_install_launch", "race_detector"],
    "production_changes": False,
    "repository_owned_test_changes": False,
    "shared_environment_actions": False,
    "commit_or_push": False,
}
(evidence / "summary.json").write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")

def read_doc(path):
    raw = path.read_bytes()
    text = raw.decode("utf-8-sig")
    return text, "\r\n" if "\r\n" in text else "\n", "utf-8-sig" if raw.startswith(b"\xef\xbb\xbf") else "utf-8"

def write_doc(path, text, newline, encoding):
    normalized = text.replace("\r\n", "\n").replace("\n", newline)
    path.write_bytes(normalized.encode(encoding))

state_path = repo / "docs/active/project-state/state.json"
state_text, state_newline, state_encoding = read_doc(state_path)
state = json.loads(state_text)
prior_first_action = state["next_session"].get("first_action")
record = dict(summary)
record["previous_next_session_first_action"] = prior_first_action
state.setdefault("architecture_review", {})["independent_batch3_review"] = record
if report not in state["next_session"]["read_first"]:
    state["next_session"]["read_first"].insert(0, report)
state["next_session"]["first_action"] = "先读2026-10-14第三批独立复核：原9项通过，B-14新增共享权限回归3项失败；整体不验收。后续实施先隔离调用权限、明确启动器准入，再统一B-10契约并迁移；当前审查会话不修生产代码、不操作共享环境。"
write_doc(state_path, json.dumps(state, ensure_ascii=False, indent=2) + "\n", state_newline, state_encoding)

handoff_path = repo / "docs/active/project-state/HANDOFF.md"
handoff, handoff_newline, handoff_encoding = read_doc(handoff_path)
intro = f"""# 第三批主Agent独立复核：原回归通过，B-14仍未整体验收 · {stamp}

当前主Agent亲自复核WorkBuddy第三批实现：原B-14的4项独立回归及B-13/B-12/B-18的5项全部PASS。原有Go全量16包、vet、diff检查通过。新增隔离overlay对照PASS，3条共享权限回归FAIL：包B同步发布借用包A任务权限；取消A后无关B被拒；交错结束残留A绑定。

**当前不能关闭B-14。** 执行权限被放进共享API/P7Service.commitFn，违反调用归属；启动器空Commit与真实业务准入/恢复身份仍未闭环。B-10尚未实施，其ADR虽新增正确方向，目标结构仍写store→task，提交端口仍只描述审计。详见[第三批独立复核](../tests/batch3-independent-review-2026-10-14.md)及[证据](../tests/evidence/batch3-independent-review-2026-10-14/README.md)。

本轮仅审查、保存fixture及文档；后端394个Go文件前后摘要一致。未修生产代码/原测试/依赖，未重启/迁移/另起实例，未运行真实游戏，未提交或推送。下方23:55等“B-14已收口”是实施会话声明，只能按其已通过的具体回归认定改善，不代表本次整体验收。

下一实施会话先收口调用级权限和启动器持久准入，再统一B-10实施契约；保留原9项通过回归。B-16/B-20/B-11/R-05剩余/R-13及凭据剩余治理、共享环境动态验收仍未完成。

"""
feature = """### 2026-10-14 · 第三批B-14独立完成情况复核

- 状态：局部改善已验证；B-14整体验收未通过，架构重构未完成。
- 进展：过期租约、事务内fence和内容摘要原4项回归通过；发现共享服务权限串用及启动器准入缺口，B-10候选契约仍不一致。
- 关联任务：`task-architecture-review-20261013`；稳定缺陷B-14/B-10/R-08/R-11。
- 验证：原9项PASS；新增对照PASS、3项FAIL；原Go全量16包/vet通过；394个Go文件摘要不变；共享环境及真实游戏未运行。
- 相关产物：[本次复核](../tests/batch3-independent-review-2026-10-14.md)、[证据](../tests/evidence/batch3-independent-review-2026-10-14/README.md)。

"""
marker = "## 项目功能进展"
assert marker in handoff
handoff = intro + handoff.replace(marker, marker + "\n\n" + feature, 1)
write_doc(handoff_path, handoff, handoff_newline, handoff_encoding)

ledger_path = repo / "docs/active/issues/architecture-defects-2026-10-13.md"
ledger, ledger_newline, ledger_encoding = read_doc(ledger_path)
notice = f"> **第三批主Agent独立复核（{stamp}）**：原B-14的4项及原3组阻断的5项全部PASS；新增共享权限对照PASS、3项缺陷回归FAIL，B-14仍未整体验收。共享API/P7Service.commitFn导致跨包借权、取消串用与交错恢复残留；启动器持久准入仍有缺口。B-10未实施，候选ADR正文仍有反向依赖与仅审计端口。详见[第三批独立复核](../tests/batch3-independent-review-2026-10-14.md)。本轮未修生产代码或操作共享环境；下方旧失败描述受各批次复核范围限定。\n\n"
ledger = notice + ledger
old = "**确认：队列fencing没有覆盖全部业务副作用。** catalog/project有guard；build/import/publish/launcher业务提交入口"
new = "**源码改善＋第三批独立验收未通过：事务内业务fence已接入若干路径，共享服务权限串用及启动器准入仍缺。** service/api.bindFenced、publish_task.handlePublishTask、launcher_task；详见第三批复核"
assert old in ledger
ledger = ledger.replace(old, new, 1)
write_doc(ledger_path, ledger, ledger_newline, ledger_encoding)
print(json.dumps({"recorded_at": stamp, "source_files_unchanged": len(observed), "verdict": summary["verdict"]}, ensure_ascii=False))
