//! 安装编排：锁 + 磁盘预检 + 下载 + 启动

use std::path::{Path, PathBuf};

use mc_launcher_core::core::version::VersionJson;
use mc_launcher_core::install::client::{load_version_json, write_version_json};

use crate::download::{Downloader, Mirror};
use crate::error::LauncherError;
use crate::java::{mc_version_to_java, JavaRegistry};
use crate::launch::{build_command, spawn_detached, JvmTuning, LaunchParams, StreamedGame};
use crate::lock::InstallContext;
use crate::platform::ensure_disk_space;
use crate::protocol::{self, Protocol};
use crate::Result;

/// 安装 Vanilla Minecraft
///
/// 流程：
/// 1. 获取目录锁
/// 2. 磁盘空间预检
/// 3. 解析版本元数据（fetch_vanilla_version）
/// 4. 写入版本 JSON
/// 5. 并发下载 client.jar + libraries + assets（支持 BMCLAPI 镜像）
/// 6. 校验
pub async fn install_vanilla(
    minecraft_dir: &Path,
    version_id: &str,
    mirror: Mirror,
) -> Result<String> {
    let context = InstallContext::acquire(minecraft_dir)?;
    install_vanilla_unlocked(minecraft_dir, version_id, mirror, &context).await
}

/// Internal implementation for callers that already hold the instance lock.
pub(crate) async fn install_vanilla_unlocked(
    minecraft_dir: &Path,
    version_id: &str,
    mirror: Mirror,
    context: &InstallContext,
) -> Result<String> {
    // 2. 磁盘空间预检（预估 500MB，实际可能更多）
    ensure_disk_space(minecraft_dir, 500)?;

    // 3. 解析版本元数据（从 BMCLAPI 获取，避免直连 Mojang）
    Protocol::phase(protocol::phase::RESOLVING_VERSION, "正在解析版本元数据");
    let version = fetch_version_metadata(version_id, mirror).await?;

    // 4. 写入版本 JSON
    let minecraft_dir_owned = minecraft_dir.to_path_buf();
    let version_clone = version.clone();
    let _instance_owner = context.owner();
    tokio::task::spawn_blocking(move || {
        let _owner = _instance_owner;
        write_version_json(&minecraft_dir_owned, &version_clone)
    })
    .await
    .map_err(|e| LauncherError::Internal(format!("写入版本 JSON 任务失败: {}", e)))?
    .map_err(|e| LauncherError::Internal(format!("写入版本 JSON 失败: {}", e)))?;

    // 5. 下载所有文件 + 解压 natives
    complete_version_files(minecraft_dir, &version, version_id, mirror, context).await?;

    Protocol::phase(protocol::phase::VERIFYING, "安装完成");
    // result 只由 main.rs 打一条（protocol.rs 与 docs/active/api/contract.md 的约定是
    // 「整场只有一条 result」）。此前这里和 main 各打一条，Go 侧 scanStdout
    // 恰好取最后一条才没暴露 —— 库函数只发 phase，不发 result。
    Ok(version_id.to_string())
}

/// 下载并校验一个版本的全部文件（client.jar + libraries + assets），并解压 natives。
///
/// 幂等：`FileChecker::should_skip` 会对已存在的文件重算 sha1，对得上的直接跳过，
/// 所以这个函数既能用于首次安装，也能用来补全被中断的实例 —— 补全的代价只有
/// 一次哈希遍历，而不是把几百 MB 重新拉一遍。
///
/// 拆出来是因为「安装」和「补全」曾经是两套逻辑：`install_vanilla` 顺序执行
/// 「写版本 JSON → 下载文件」，而调用方一旦看到版本 JSON 存在就整体跳过。
/// 于是中途被打断的实例（JSON 已落盘、assets 只下了一小半）会被永久当成装好了，
/// 后续每次加载器安装都直勾勾跳过，游戏起来缺贴图缺音效。
pub(crate) async fn complete_version_files(
    minecraft_dir: &Path,
    version: &VersionJson,
    version_id: &str,
    mirror: Mirror,
    context: &InstallContext,
) -> Result<()> {
    // 5. 下载所有文件
    Protocol::phase(
        protocol::phase::DOWNLOADING_LIBRARIES,
        "正在校验并下载游戏文件",
    );
    let owner: std::sync::Arc<dyn Send + Sync> = context.owner();
    let downloader = Downloader::new(mirror).with_instance_owner(owner);
    downloader.download_version(version, minecraft_dir).await?;

    // 5.5 解压 natives（原生库 .dll/.so/.dylib）
    Protocol::phase(protocol::phase::VERIFYING, "正在解压原生库");
    let version_for_natives = version.clone();
    let mc_dir = minecraft_dir.to_path_buf();
    let vid = version_id.to_string();
    let _instance_owner = context.owner();
    tokio::task::spawn_blocking(move || {
        let _owner = _instance_owner;
        mc_launcher_core::install::natives::extract_natives(
            &version_for_natives.libraries,
            &mc_dir,
            &vid,
        )
    })
    .await
    .map_err(|e| LauncherError::Internal(format!("解压 natives 任务失败: {}", e)))?
    .map_err(|e| LauncherError::Internal(format!("解压 natives 失败: {}", e)))?;

    Ok(())
}

/// 补全一个已经写过版本 JSON 的实例（加载器安装前调用）。
///
/// 版本 JSON 存在 ≠ 实例完整：`install_vanilla` 先写 JSON 再下载文件，
/// 中间被取消/断网就会留下「有 JSON、没资源」的残缺实例。
pub(crate) async fn repair_installed_version(
    minecraft_dir: &Path,
    version_id: &str,
    mirror: Mirror,
    context: &InstallContext,
) -> Result<()> {
    let version = load_version_json(minecraft_dir, version_id)
        .map_err(|e| LauncherError::VersionNotFound(format!("{}: {}", version_id, e)))?;
    complete_version_files(minecraft_dir, &version, version_id, mirror, context).await
}

/// 启动 Minecraft
///
/// 流程：
/// 1. 加载版本 JSON
/// 2. 检测系统 Java，选择合适版本
/// 3. 构建启动命令
/// 4. 以 detach 模式启动游戏
/// 启动结果：detach 只有一个 pid，托管模式把进程句柄交回调用方（B2）
///
/// 托管（--wait）时必须把进程交给 main：内核要在输出 result 之后继续读管道，
/// 把游戏的每一行输出转成 log 事件。直接在这里 wait 的话，pid 要等到游戏退出
/// 才能发出去，后端任务就被游戏生命周期拖住了（重回 G-013 的坑）。
pub enum LaunchOutcome {
    Detached(u32),
    Attached(StreamedGame),
}

/// Determine the working directory used by Minecraft and the AI bridge.
pub fn instance_game_directory(minecraft_dir: &Path, version_id: &str) -> Result<PathBuf> {
    if version_id.is_empty()
        || version_id.contains(['/', '\\', ':'])
        || matches!(version_id, "." | "..")
    {
        return Err(LauncherError::InvalidArgument(
            "Invalid Minecraft version ID".into(),
        ));
    }
    let version_root = minecraft_dir.join("versions").join(version_id);
    let has_instance_content = |dir: &Path| {
        ["mods", "config", "defaultconfigs", "saves"]
            .iter()
            .any(|name| dir.join(name).is_dir())
    };
    if version_root
        .join(crate::mrpack::ISOLATED_INSTANCE_MARKER)
        .is_file()
        || (has_instance_content(&version_root) && !has_instance_content(minecraft_dir))
    {
        return Ok(version_root);
    }
    Ok(minecraft_dir.to_path_buf())
}

pub fn launch_game(
    minecraft_dir: &Path,
    version_id: &str,
    username: &str,
    java_path: Option<PathBuf>,
    tuning: JvmTuning,
    detach: bool,
    log_file: Option<PathBuf>,
) -> Result<LaunchOutcome> {
    let game_directory = instance_game_directory(minecraft_dir, version_id)?;
    // 1. 加载版本 JSON
    Protocol::phase(protocol::phase::PREPARING, "正在准备启动");
    let version = load_version_json(minecraft_dir, version_id)
        .map_err(|e| LauncherError::VersionNotFound(format!("{}: {}", version_id, e)))?;

    // 2. 选择 Java
    let java_executable = match java_path {
        Some(path) => {
            if !path.is_file() {
                return Err(LauncherError::JavaNotFound { required: 0 });
            }
            path
        }
        None => {
            let declared_java = version
                .java_version
                .as_ref()
                .and_then(|java| u32::try_from(java.major_version).ok())
                .filter(|major| *major > 0);
            let required_java = match declared_java {
                Some(major) => major,
                // Older version metadata may omit Java. For loader profiles, use the parent MC ID.
                None => mc_version_to_java(version.inherits_from.as_deref().unwrap_or(version_id))?,
            };
            let registry = JavaRegistry::detect();
            let rt = registry
                .find(required_java)
                .ok_or(LauncherError::JavaNotFound {
                    required: required_java,
                })?;
            // registry.find 在「一个都不够格」时会回最高版本（JavaRegistry::find 的
            // 兜底分支）。拿着 Java 17 去跑要求 21 的 1.21.1，游戏会在几毫秒内退出，
            // 而内核这边回的是 success + pid —— 假成功。宁可在这里就报不兼容。
            if rt.major_version < required_java {
                return Err(LauncherError::JavaVersionIncompatible {
                    found: format!("{} ({})", rt.version_string, rt.executable.display()),
                    required: required_java,
                });
            }
            rt.executable.clone()
        }
    };

    // 3. 构建启动命令
    Protocol::phase(protocol::phase::LAUNCHING, "正在启动游戏");
    let mut params = LaunchParams::offline(username, java_executable);
    params.game_directory = Some(game_directory);
    params.tuning = tuning;
    let command = build_command(&version, minecraft_dir, &params)?;
    // log_file 只在 detach 分支有意义（前台模式下游戏输出本来就接着终端）；
    // 未指定时写到实例目录下的 launcher-launch.log，便于事后排查。
    let log_file = match log_file {
        Some(p) => Some(p),
        None if detach => Some(minecraft_dir.join("launcher-launch.log")),
        None => None,
    };

    // 4. 启动
    // 与 install_vanilla 同理：result 归 main.rs，这里只回 pid。
    if detach {
        let pid = spawn_detached(&command, version_id, log_file.as_deref())?;
        Ok(LaunchOutcome::Detached(pid))
    } else {
        // 托管模式：管道接管，进程句柄交回 main 去流式读（B2）。
        // 退出码不再在这里判定 —— 它由 main 读完流之后通过 exit 事件报出，
        // 这样「游戏崩了」也能传出去，而不是让内核自己吞成 Internal 错误。
        let process = StreamedGame::spawn(&command, version_id)?;
        Ok(LaunchOutcome::Attached(process))
    }
}

/// 列出已安装的版本
pub fn list_installed_versions(minecraft_dir: &Path) -> Result<Vec<String>> {
    let versions_dir = minecraft_dir.join("versions");
    if !versions_dir.is_dir() {
        return Ok(Vec::new());
    }

    let mut versions = Vec::new();
    for entry in std::fs::read_dir(&versions_dir)
        .map_err(|e| LauncherError::Internal(format!("读取 versions 目录失败: {}", e)))?
    {
        let entry = entry.map_err(|e| LauncherError::Internal(format!("读取目录项失败: {}", e)))?;
        let path = entry.path();
        if path.is_dir() {
            let version_id = path.file_name().unwrap().to_string_lossy().to_string();
            // 检查是否有 version JSON
            let json_path = path.join(format!("{}.json", version_id));
            if json_path.is_file() {
                versions.push(version_id);
            }
        }
    }

    versions.sort();
    Ok(versions)
}

/// 从镜像源获取版本元数据
///
/// 流程：
/// 1. 下载版本清单（BMCLAPI 或 Mojang）
/// 2. 找到对应版本的 URL
/// 3. 下载版本 JSON（BMCLAPI 时重写域名）
async fn fetch_version_metadata(version_id: &str, mirror: Mirror) -> Result<VersionJson> {
    let manifest_url = match mirror {
        Mirror::Mojang => "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json",
        _ => "https://bmclapi2.bangbang93.com/mc/game/version_manifest_v2.json",
    };

    let client = crate::download::cache::shared_client()?;

    // 1. 下载版本清单
    let manifest: serde_json::Value = client
        .get(manifest_url)
        .send()
        .await
        .map_err(|e| LauncherError::VersionNotFound(format!("清单下载失败: {}", e)))?
        .json()
        .await
        .map_err(|e| LauncherError::VersionNotFound(format!("清单解析失败: {}", e)))?;

    // 2. 找到对应版本的 URL
    let version_url = manifest["versions"]
        .as_array()
        .and_then(|versions| {
            versions
                .iter()
                .find(|v| v["id"].as_str() == Some(version_id))
        })
        .and_then(|v| v["url"].as_str())
        .ok_or_else(|| LauncherError::VersionNotFound(version_id.to_string()))?
        .to_string();

    // 3. BMCLAPI 时重写域名
    let download_url = if mirror != Mirror::Mojang {
        version_url.replace(
            "https://piston-meta.mojang.com",
            "https://bmclapi2.bangbang93.com",
        )
    } else {
        version_url
    };

    // 4. 下载版本 JSON
    let version: VersionJson = client
        .get(&download_url)
        .send()
        .await
        .map_err(|e| LauncherError::VersionNotFound(format!("{}: 网络错误 {}", version_id, e)))?
        .json()
        .await
        .map_err(|e| LauncherError::VersionNotFound(format!("{}: 解析失败 {}", version_id, e)))?;

    Ok(version)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_list_installed_empty_dir() {
        let dir = crate::test_temp_dir("installed-empty").expect("create launcher test directory");
        let versions = list_installed_versions(&dir).unwrap();
        assert!(versions.is_empty());
        let _ = std::fs::remove_dir_all(&dir);
    }
}

#[cfg(test)]
mod instance_directory_tests {
    use super::*;

    #[test]
    fn launch_resolves_root_imports_and_version_isolated_installs() {
        let path =
            std::env::temp_dir().join(format!("mpack-instance-layout-{}", uuid::Uuid::new_v4()));
        let version = "neoforge-21.1.247";
        let isolated = path.join("versions").join(version);
        std::fs::create_dir_all(isolated.join("mods")).unwrap();
        assert_eq!(instance_game_directory(&path, version).unwrap(), isolated);

        std::fs::create_dir_all(path.join("mods")).unwrap();
        assert_eq!(instance_game_directory(&path, version).unwrap(), path);
        std::fs::write(isolated.join(crate::mrpack::ISOLATED_INSTANCE_MARKER), b"1").unwrap();
        assert_eq!(instance_game_directory(&path, version).unwrap(), isolated);
        assert!(instance_game_directory(&path, "../escape").is_err());
        std::fs::remove_dir_all(path).unwrap();
    }
}
