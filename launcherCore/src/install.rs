//! 安装编排：锁 + 磁盘预检 + 下载 + 启动

use std::path::{Path, PathBuf};

use mc_launcher_core::core::version::VersionJson;
use mc_launcher_core::install::client::{load_version_json, write_version_json};

use crate::download::{Downloader, Mirror};
use crate::error::LauncherError;
use crate::java::{JavaRegistry, JavaRequirement};
use crate::launch::{build_command, spawn_detached, JvmTuning, LaunchParams, StreamedGame};
use crate::lock::InstallContext;
use crate::mrpack::{archive::checked_target, validate_version_component};
use crate::platform::ensure_disk_space;
use crate::protocol::{self, Protocol};
use crate::Result;

pub(crate) mod journal;
pub use journal::lock_ready_instance;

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
    validate_version_component(version_id)?;
    let identity = journal::source_identity(&["vanilla", version_id, &format!("{mirror:?}")]);
    let transaction = journal::InstallTransaction::begin(minecraft_dir, identity)?;
    if let Some(receipt) = transaction.completed()? {
        return Ok(receipt);
    }
    let version = install_vanilla_unlocked(
        &transaction.stage(),
        version_id,
        mirror,
        &transaction.context,
    )
    .await?;
    transaction.commit(&version)?;
    Ok(version)
}

/// Internal implementation for callers that already hold the instance lock.
pub(crate) async fn install_vanilla_unlocked(
    minecraft_dir: &Path,
    version_id: &str,
    mirror: Mirror,
    context: &InstallContext,
) -> Result<String> {
    validate_version_component(version_id)?;
    checked_target(minecraft_dir, &Path::new("versions").join(version_id), true)?;
    // 2. 磁盘空间预检（预估 500MB，实际可能更多）
    ensure_disk_space(minecraft_dir, 500)?;

    // 3. 按镜像选择解析并验证版本元数据。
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
    validate_version_component(version_id)?;
    checked_target(minecraft_dir, &Path::new("versions").join(version_id), true)?;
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
    launch_game_with_args(
        minecraft_dir,
        version_id,
        username,
        java_path,
        tuning,
        detach,
        log_file,
        &[],
    )
}

pub fn launch_game_with_args(
    minecraft_dir: &Path,
    version_id: &str,
    username: &str,
    java_path: Option<PathBuf>,
    tuning: JvmTuning,
    detach: bool,
    log_file: Option<PathBuf>,
    game_args: &[String],
) -> Result<LaunchOutcome> {
    let game_directory = instance_game_directory(minecraft_dir, version_id)?;
    // 1. 加载版本 JSON
    Protocol::phase(protocol::phase::PREPARING, "正在准备启动");
    let version = load_version_json(minecraft_dir, version_id)
        .map_err(|e| LauncherError::VersionNotFound(format!("{}: {}", version_id, e)))?;

    // 2. 选择 Java
    let required = JavaRequirement::from_version(&version, version_id)?;
    let registry = JavaRegistry::for_path(java_path.as_deref())?;
    let java_executable = registry.select(&required)?.executable.clone();

    // 3. 构建启动命令
    Protocol::phase(protocol::phase::LAUNCHING, "正在启动游戏");
    let mut params = LaunchParams::offline(username, java_executable);
    params.game_directory = Some(game_directory);
    params.tuning = tuning;
    let mut command = build_command(&version, minecraft_dir, &params)?;
    command.args.extend_from_slice(game_args);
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

/// Resolve installer Java with the same metadata and validation as a launch.
pub fn installed_java_requirement(
    minecraft_dir: &Path,
    version_id: &str,
) -> Result<JavaRequirement> {
    let version = load_version_json(minecraft_dir, version_id)
        .map_err(|error| LauncherError::VersionNotFound(format!("{version_id}: {error}")))?;
    JavaRequirement::from_version(&version, version_id)
}

/// 列出已安装的版本
pub fn list_installed_versions(minecraft_dir: &Path) -> Result<Vec<String>> {
    let _recovery = if minecraft_dir.join(".mpack-install/pending.json").exists() {
        Some(lock_ready_instance(minecraft_dir)?)
    } else {
        None
    };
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
    select_version_source(mirror, |source| fetch_version_from(version_id, source)).await
}

// Each source must validate its own catalog entry and profile before winning.
// Dropping the other future cancels the losing reads without a detached task.
async fn select_version_source<T, F>(mirror: Mirror, fetch: impl Fn(Mirror) -> F) -> Result<T>
where
    F: std::future::Future<Output = Result<T>>,
{
    if mirror != Mirror::Auto {
        return fetch(mirror).await;
    }
    let sources = [fetch(Mirror::Bmclapi), fetch(Mirror::Mojang)];
    futures_util::future::select_ok(sources.map(Box::pin))
        .await
        .map(|(validated, _)| validated)
}

async fn fetch_version_from(version_id: &str, mirror: Mirror) -> Result<VersionJson> {
    let manifest_url = match mirror {
        Mirror::Mojang => "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json",
        _ => "https://bmclapi2.bangbang93.com/mc/game/version_manifest_v2.json",
    };

    use crate::download::{cache::fetch_metadata, item::verify_sha1_bytes};
    let manifest: serde_json::Value = serde_json::from_slice(&fetch_metadata(manifest_url).await?)
        .map_err(|error| {
            LauncherError::InvalidArgument(format!("Invalid Minecraft version catalog: {error}"))
        })?;
    let record = manifest["versions"]
        .as_array()
        .and_then(|versions| {
            versions
                .iter()
                .find(|record| record["id"].as_str() == Some(version_id))
        })
        .ok_or_else(|| LauncherError::VersionNotFound(version_id.to_owned()))?;
    let source = record["url"]
        .as_str()
        .ok_or_else(|| LauncherError::VersionNotFound(version_id.to_owned()))?;
    let expected = record["sha1"].as_str().unwrap_or_default();
    let download_url = if mirror != Mirror::Mojang {
        source.replace(
            "https://piston-meta.mojang.com/",
            "https://bmclapi2.bangbang93.com/",
        )
    } else {
        source.to_owned()
    };
    let bytes = fetch_metadata(&download_url).await?;
    verify_sha1_bytes(&bytes, expected, "Minecraft version profile")?;
    let version: VersionJson = serde_json::from_slice(&bytes).map_err(|error| {
        LauncherError::InvalidArgument(format!("Invalid Minecraft version profile: {error}"))
    })?;
    if version.id.as_deref() != Some(version_id) {
        return Err(LauncherError::InvalidArgument(
            "Minecraft version profile does not match the requested version".into(),
        ));
    }
    Ok(version)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn automatic_metadata_waits_for_a_valid_profile() {
        for failing in [Mirror::Bmclapi, Mirror::Mojang] {
            let winner = select_version_source(Mirror::Auto, |source| async move {
                if source == failing {
                    return Err(LauncherError::InvalidArgument("bad profile".into()));
                }
                tokio::task::yield_now().await;
                Ok(source)
            })
            .await
            .unwrap();
            assert_ne!(winner, failing);
            assert_ne!(winner, Mirror::Auto);
            let error = select_version_source(failing, |source| async move {
                assert_eq!(source, failing);
                Err::<(), _>(LauncherError::VersionNotFound("missing".into()))
            })
            .await;
            assert!(error.is_err());
        }
        assert!(select_version_source(Mirror::Auto, |_| async {
            Err::<(), _>(LauncherError::VersionNotFound("missing".into()))
        })
        .await
        .is_err());
    }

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
        let path = crate::test_temp_dir("instance-layout").expect("create launcher test directory");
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
