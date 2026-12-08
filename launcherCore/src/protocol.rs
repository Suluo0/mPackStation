use serde_json::{json, Value};
use std::io::{self, Write};

use crate::error::LauncherError;

/// stdout JSON 事件协议输出
///
/// 与日志（tracing → stderr）完全分离。
/// 事件类型：
/// - `phase`：阶段变化
/// - `log`：托管模式（--wait）下游戏进程的一行输出（B2）
/// - `exit`：游戏进程退出，带退出码（B2，顺带解 G-008「崩溃也报 success」）
/// - `result`：最终结果
pub struct Protocol;

impl Protocol {
    /// 输出阶段变化事件到 stdout
    pub fn phase(phase: &str, message: &str) {
        let event = json!({
            "type": "phase",
            "phase": phase,
            "message": message,
        });
        Self::emit_to(&event, &mut io::stdout().lock());
    }

    /// 输出游戏进程的一行输出到 stdout（B2 实时日志流）
    ///
    /// stream 为 `stdout` / `stderr`，调用方据此着色。
    /// 行内不含换行（JSON 字符串会转义），因此一条事件 = 一行日志，
    /// 后端可以直接按 NDJSON 逐行解析，不需要自己做行缓冲。
    pub fn log(stream: &str, line: &str) {
        let event = json!({
            "type": "log",
            "stream": stream,
            "line": line,
        });
        Self::emit_to(&event, &mut io::stdout().lock());
    }

    /// 输出游戏退出事件（B2）
    ///
    /// 托管模式下游戏是我们 fork 的子进程，退出码只有这里拿得到。
    /// detach 模式没有这个事件 —— 那时我们立刻放手，不再跟踪。
    pub fn exit(code: i32) {
        let event = json!({
            "type": "exit",
            "code": code,
        });
        Self::emit_to(&event, &mut io::stdout().lock());
    }

    /// Emit a user action request that does not complete the command, such as
    /// Microsoft's device-code prompt. Consumers must continue waiting for the
    /// eventual terminal result.
    pub fn action_required(data: Value) {
        let event = json!({
            "type": "action_required",
            "data": data,
        });
        Self::emit_to(&event, &mut io::stdout().lock());
    }

    /// 输出成功结果到 stdout
    pub fn success(data: Value) {
        let event = json!({
            "type": "result",
            "success": true,
            "data": data,
        });
        Self::emit_to(&event, &mut io::stdout().lock());
    }

    /// 输出失败结果到 stdout
    pub fn failure(error: &LauncherError) {
        let mut event = json!({
            "type": "result",
            "success": false,
            "error": error.error_type(),
            "message": error.to_string(),
        });
        if let Some(s) = error.suggestion() {
            event["suggestion"] = json!(s);
        }
        Self::emit_to(&event, &mut io::stdout().lock());
    }

    /// 写入事件到指定 writer（用于测试捕获）
    pub fn emit_to<W: Write>(event: &Value, writer: &mut W) {
        let _ = writeln!(
            writer,
            "{}",
            serde_json::to_string(event).unwrap_or_default()
        );
    }

    /// 构建 log 事件（不输出，用于测试）
    pub fn build_log(stream: &str, line: &str) -> Value {
        json!({
            "type": "log",
            "stream": stream,
            "line": line,
        })
    }

    /// 构建 exit 事件（不输出，用于测试）
    pub fn build_exit(code: i32) -> Value {
        json!({
            "type": "exit",
            "code": code,
        })
    }

    pub fn build_action_required(data: Value) -> Value {
        json!({ "type": "action_required", "data": data })
    }

    /// 构建 phase 事件（不输出，用于测试）
    pub fn build_phase(phase: &str, message: &str) -> Value {
        json!({
            "type": "phase",
            "phase": phase,
            "message": message,
        })
    }

    /// 构建 success 事件（不输出，用于测试）
    pub fn build_success(data: Value) -> Value {
        json!({
            "type": "result",
            "success": true,
            "data": data,
        })
    }

    /// 构建 failure 事件（不输出，用于测试）
    pub fn build_failure(error: &LauncherError) -> Value {
        let mut event = json!({
            "type": "result",
            "success": false,
            "error": error.error_type(),
            "message": error.to_string(),
        });
        if let Some(s) = error.suggestion() {
            event["suggestion"] = json!(s);
        }
        event
    }
}

/// 阶段标识常量
pub mod phase {
    pub const RESOLVING_VERSION: &str = "resolving_version";
    pub const DOWNLOADING_LIBRARIES: &str = "downloading_libraries";
    pub const DOWNLOADING_ASSETS: &str = "downloading_assets";
    pub const INSTALLING_LOADER: &str = "installing_loader";
    pub const VERIFYING: &str = "verifying";
    pub const PREPARING: &str = "preparing";
    pub const LAUNCHING: &str = "launching";
}
