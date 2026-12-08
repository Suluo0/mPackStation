//! mPackLauncher - Minecraft 启动器内核
//!
//! 为 mPackStation 提供 Minecraft 版本安装、启动、Java 管理、认证等能力。
//! 通过 CLI 被 Go 后端调用，stdout 输出 JSON Lines 协议事件，stderr 输出日志。

pub mod cli;
pub mod error;
pub mod install;
pub mod lock;
pub mod platform;
pub mod process_output;
pub mod protocol;

pub mod auth;
pub mod download;
pub mod java;
pub mod launch;
pub mod loader;
pub mod mrpack;

/// Allocate an isolated test directory beneath the workspace's ignored `.tmp`
/// folder. `std::env::temp_dir()` can point outside the writable test workspace
/// on Windows runners; returning the I/O error keeps that environmental failure
/// visible instead of turning the test into an implicit skip.
#[cfg(test)]
pub(crate) fn test_temp_dir(tag: &str) -> std::io::Result<std::path::PathBuf> {
    use std::sync::atomic::{AtomicU64, Ordering};
    static NEXT: AtomicU64 = AtomicU64::new(0);

    let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR"))
        .parent()
        .expect("launcherCore has a workspace parent")
        .join(".tmp")
        .join("launcher-core-tests");
    std::fs::create_dir_all(&root)?;
    let id = NEXT.fetch_add(1, Ordering::Relaxed);
    let dir = root.join(format!("{tag}-{}-{id}", std::process::id()));
    std::fs::create_dir(&dir)?;
    Ok(dir)
}

pub use error::{LauncherError, Result};
