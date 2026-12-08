//! 加载器安装模块
//!
//! 支持 Fabric / Quilt / Forge / NeoForge 四种加载器
//! Fabric/Quilt: 从 meta API 获取 profile JSON，写入后用自研下载层下载
//! Forge/NeoForge: 下载 installer.jar 并执行，生成版本 JSON 后补全下载

use std::path::{Path, PathBuf};
use std::sync::Arc;

use mc_launcher_core::install::loader::{installer_command_args, InstallerInvocation};
use mc_launcher_core::launcher::Launcher;
use mc_launcher_core::loader::LoaderKind;

use crate::download::Downloader;
use crate::error::{LauncherError, Result};
use crate::java::JavaRegistry;
use crate::lock::InstallContext;
use crate::process_output::{bounded_lines, OwnedChild};

pub mod fabric;
pub mod forge;
pub mod neoforge;
pub mod quilt;

use crate::download::cache::fetch_metadata;
use crate::mrpack::{archive::checked_target, valid_digest, validate_version_component};

async fn metadata_json<T: serde::de::DeserializeOwned>(url: &str) -> Result<T> {
    serde_json::from_slice(&fetch_metadata(url).await?).map_err(|error| {
        LauncherError::LoaderInstallFailed(format!("Invalid loader metadata: {error}"))
    })
}

async fn metadata_text(url: &str) -> Result<String> {
    String::from_utf8(fetch_metadata(url).await?)
        .map_err(|_| LauncherError::LoaderInstallFailed("Invalid loader metadata encoding".into()))
}

async fn installer_digest(url: &str) -> Result<String> {
    let checksum = metadata_text(&format!("{url}.sha1")).await?;
    let digest = checksum.split_whitespace().next().unwrap_or_default();
    if !valid_digest(digest, 40) {
        return Err(LauncherError::LoaderInstallFailed(
            "Installer checksum is unavailable".into(),
        ));
    }
    Ok(digest.to_owned())
}

fn validate_profile_target(minecraft_dir: &Path, version: &str) -> Result<()> {
    validate_version_component(version)?;
    checked_target(minecraft_dir, &Path::new("versions").join(version), true)?;
    checked_target(
        minecraft_dir,
        &Path::new("versions")
            .join(version)
            .join(format!("{version}.json")),
        false,
    )?;
    Ok(())
}

/// 加载器类型
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum LoaderType {
    Fabric,
    Quilt,
    Forge,
    NeoForge,
}

impl LoaderType {
    pub fn as_str(&self) -> &'static str {
        match self {
            LoaderType::Fabric => "fabric",
            LoaderType::Quilt => "quilt",
            LoaderType::Forge => "forge",
            LoaderType::NeoForge => "neoforge",
        }
    }

    pub fn to_mc_kind(&self) -> LoaderKind {
        match self {
            LoaderType::Fabric => LoaderKind::Fabric,
            LoaderType::Quilt => LoaderKind::Quilt,
            LoaderType::Forge => LoaderKind::Forge,
            LoaderType::NeoForge => LoaderKind::NeoForge,
        }
    }
}

/// 加载器安装器
pub struct LoaderInstaller {
    minecraft_dir: PathBuf,
    mirror: crate::download::Mirror,
}

impl LoaderInstaller {
    pub fn new(minecraft_dir: impl Into<PathBuf>, mirror: crate::download::Mirror) -> Self {
        Self {
            minecraft_dir: minecraft_dir.into(),
            mirror,
        }
    }

    /// 安装加载器，返回安装后的版本 ID
    pub async fn install(
        &self,
        mc_version: &str,
        loader: LoaderType,
        loader_version: Option<&str>,
        java_registry: &JavaRegistry,
    ) -> Result<String> {
        use crate::install::journal::{source_identity, InstallTransaction};
        let identity = source_identity(&[
            "loader",
            loader.as_str(),
            mc_version,
            loader_version.unwrap_or("latest"),
            &format!("{:?}", self.mirror),
        ]);
        let transaction = InstallTransaction::begin(&self.minecraft_dir, identity)?;
        if let Some(receipt) = transaction.completed()? {
            return Ok(receipt);
        }
        let pinned;
        let loader_version = match loader_version {
            Some(version) => version,
            None => {
                pinned = match transaction.loader_version()? {
                    Some(version) => version,
                    None => {
                        let version = match loader {
                            LoaderType::Fabric => fabric::resolve_latest().await?,
                            LoaderType::Quilt => quilt::resolve_latest().await?,
                            LoaderType::Forge => forge::resolve_latest(mc_version).await?,
                            LoaderType::NeoForge => neoforge::resolve_latest(mc_version).await?,
                        };
                        transaction.pin_loader_version(&version)?;
                        version
                    }
                };
                &pinned
            }
        };
        let version = LoaderInstaller::new(transaction.stage(), self.mirror)
            .install_unlocked(
                mc_version,
                loader,
                Some(loader_version),
                java_registry,
                &transaction.context,
            )
            .await?;
        transaction.commit(&version)?;
        Ok(version)
    }

    /// Loader plan implementation for the coordinator or mrpack transaction
    /// that already owns this instance's OS lock.
    pub(crate) async fn install_unlocked(
        &self,
        mc_version: &str,
        loader: LoaderType,
        loader_version: Option<&str>,
        java_registry: &JavaRegistry,
        context: &InstallContext,
    ) -> Result<String> {
        let version_id = match loader {
            LoaderType::Fabric => {
                fabric::install_fabric(
                    &self.minecraft_dir,
                    mc_version,
                    loader_version,
                    self.mirror,
                    context,
                )
                .await?
            }
            LoaderType::Quilt => {
                quilt::install_quilt(
                    &self.minecraft_dir,
                    mc_version,
                    loader_version,
                    self.mirror,
                    context,
                )
                .await?
            }
            LoaderType::Forge => {
                forge::install_forge(
                    &self.minecraft_dir,
                    mc_version,
                    loader_version,
                    self.mirror,
                    java_registry,
                    context,
                )
                .await?
            }
            LoaderType::NeoForge => {
                neoforge::install_neoforge(
                    &self.minecraft_dir,
                    mc_version,
                    loader_version,
                    self.mirror,
                    java_registry,
                    context,
                )
                .await?
            }
        };
        Ok(version_id)
    }
}

/// 加载器 profile 只写"增量"，靠 `inheritsFrom` 指向原版版本 JSON；
/// 原版不在位时 `load_version` 直接 io error（No such file or directory）。
/// 上游 mc-launcher-core 0.1.2 `launcher.rs:85-130` 四种加载器都是
/// 先 `install_vanilla_version` 再写 profile 再按合并结果下载，这里对齐。
///
/// 原版已装过时不再重跑整条安装，但**必须走补全校验**：
/// `install_vanilla` 是先写版本 JSON 再下载文件，中途被打断（取消任务、断网、
/// 关窗口）就会留下「JSON 在位、assets/libraries 只下一小半」的残缺实例。
/// 早先这里看到 JSON 就整体 return，残缺实例会被永久当成装好了 ——
/// 游戏起来缺贴图缺音效，而日志里一句错都没有。
/// `repair_installed_version` 按 sha1 逐个校验，已完整的文件直接跳过，
/// 代价只有一次哈希遍历（几秒），换来的是「不管上次怎么中断都能自愈」。
pub(crate) async fn ensure_vanilla_installed(
    minecraft_dir: &Path,
    mc_version: &str,
    mirror: crate::download::Mirror,
    context: &InstallContext,
) -> Result<()> {
    validate_profile_target(minecraft_dir, mc_version)?;
    let json = minecraft_dir
        .join("versions")
        .join(mc_version)
        .join(format!("{mc_version}.json"));
    if json.is_file() {
        crate::install::repair_installed_version(minecraft_dir, mc_version, mirror, context)
            .await?;
        return Ok(());
    }
    crate::install::install_vanilla_unlocked(minecraft_dir, mc_version, mirror, context).await?;
    Ok(())
}

/// installer 失败时，错误信息里带回的输出行数。
const INSTALLER_OUTPUT_TAIL_LINES: usize = 25;

/// 补齐 Minecraft 官方启动器才会写的 `launcher_profiles.json`。
///
/// Forge / NeoForge 的 installer 在执行 `--installClient` 之前会检查这个文件是否存在，
/// 不存在就直接打印
/// `There is no minecraft launcher profile in "<dir>", you need to run the launcher first!`
/// 然后以退出码 1 结束。对后台调用方来说，这条真正的原因会被压缩成一个光秃秃的
/// `NeoForge installer failed with status Some(1)`（实测踩过，见
/// `docs/active/` 的启动器踩坑记录）。
///
/// mPackStation 自己就是启动器，不该依赖官方启动器留下的文件：
/// 缺失时补一份最小可用骨架；**已存在则原样不动**，绝不覆盖用户已有的档案。
pub(crate) fn ensure_launcher_profiles(minecraft_dir: &Path) -> Result<()> {
    let path = checked_target(minecraft_dir, Path::new("launcher_profiles.json"), false)?;
    if path.is_file() {
        return Ok(());
    }
    std::fs::create_dir_all(minecraft_dir)?;
    std::fs::write(&path, LAUNCHER_PROFILES_SKELETON)?;
    Ok(())
}

/// 最小可用的官方启动器档案骨架。
const LAUNCHER_PROFILES_SKELETON: &str = r#"{
  "profiles": {},
  "selectedProfile": "",
  "clientToken": "",
  "authenticationDatabase": {},
  "launcherVersion": { "name": "mpack-launcher", "format": 21 }
}
"#;

/// 把一行 installer 输出压进定长环缓冲，只保留最后 [`INSTALLER_OUTPUT_TAIL_LINES`] 行。
fn push_tail_line(tail: &mut std::collections::VecDeque<String>, line: String) {
    if tail.len() == INSTALLER_OUTPUT_TAIL_LINES {
        tail.pop_front();
    }
    tail.push_back(line);
}

/// installer 非零退出时的错误文案（抽出成纯函数以便单测）。
fn format_installer_failure(
    loader: LoaderKind,
    code: Option<i32>,
    tail: &std::collections::VecDeque<String>,
) -> String {
    let joined = tail.iter().cloned().collect::<Vec<_>>().join("\n");
    format!(
        "{loader:?} installer 退出码 {code:?}，输出末尾：\n{}",
        if joined.is_empty() {
            "<installer 无输出>".to_string()
        } else {
            joined
        }
    )
}

/// 执行 Forge / NeoForge 的 installer jar。
///
/// 这里刻意不用上游 `mc_launcher_core::install::loader::run_loader_installer`：
/// 那个实现是 `Command::status()`，installer 的 stdout/stderr 被直接继承给本进程，
/// 失败时只回一个 `InstallerFailed { status: Some(1) }`。而 installer 真正的原因
/// （缺 launcher_profiles.json、Maven 连不上、Java 版本不符……）全在它自己的输出里，
/// 对一个后台进程来说，继承出去就等于丢进黑洞 —— 查一个退出码 1 毫无线索。
/// 这里改成捕获输出，失败时把尾部若干行拼进错误信息；同时逐行转发到 stderr，
/// 因为 installer 要跑几十秒，全憋到最后才吐等于过程全黑。
pub(crate) fn run_installer(invocation: &InstallerInvocation) -> Result<()> {
    ensure_launcher_profiles(&invocation.minecraft_dir)?;

    let mut command = std::process::Command::new(&invocation.java_executable);
    command
        .args(installer_command_args(invocation))
        .current_dir(&invocation.minecraft_dir)
        .stdin(std::process::Stdio::null())
        .stdout(std::process::Stdio::piped())
        .stderr(std::process::Stdio::piped());
    let mut child = OwnedChild::spawn(&mut command).map_err(|e| {
        LauncherError::LoaderInstallFailed(format!(
            "{:?}: 启动 installer 失败: {e}",
            invocation.loader
        ))
    })?;

    let tail: std::sync::Arc<std::sync::Mutex<std::collections::VecDeque<String>>> =
        Default::default();
    let pumps: Vec<std::thread::JoinHandle<()>> = [
        child
            .child
            .stdout
            .take()
            .map(|s| Box::new(s) as Box<dyn std::io::Read + Send>),
        child
            .child
            .stderr
            .take()
            .map(|s| Box::new(s) as Box<dyn std::io::Read + Send>),
    ]
    .into_iter()
    .flatten()
    .map(|stream| {
        let tail = std::sync::Arc::clone(&tail);
        std::thread::spawn(move || {
            let _ = bounded_lines(stream, |line| {
                eprintln!("[installer] {line}");
                let mut tail = tail.lock().unwrap_or_else(|e| e.into_inner());
                push_tail_line(&mut tail, line);
            });
        })
    })
    .collect();

    let status = child.wait(std::time::Duration::from_secs(600));
    for pump in pumps {
        let _ = pump.join();
    }
    let status = status.map_err(|error| {
        LauncherError::LoaderInstallFailed(format!("{:?}: installer: {error}", invocation.loader))
    })?;
    if status.success() {
        return Ok(());
    }

    let tail = tail.lock().unwrap_or_else(|e| e.into_inner());
    Err(LauncherError::LoaderInstallFailed(
        format_installer_failure(invocation.loader, status.code(), &tail),
    ))
}

/// 用自研下载层下载指定版本的所有文件（加载器安装后调用）
async fn download_version_files(
    minecraft_dir: &Path,
    version_id: &str,
    mirror: crate::download::Mirror,
    context: &InstallContext,
) -> Result<()> {
    let launcher = Launcher::new(minecraft_dir);
    let version = launcher
        .load_version(version_id)
        .map_err(|e| LauncherError::LoaderInstallFailed(format!("加载版本 JSON 失败: {e}")))?;

    let owner: Arc<dyn Send + Sync> = context.owner();
    let downloader = Downloader::new(mirror).with_instance_owner(owner);
    downloader.download_version(&version, minecraft_dir).await?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::collections::VecDeque;

    #[test]
    fn test_ensure_launcher_profiles_creates_skeleton() {
        let dir = crate::test_temp_dir("profiles-missing").expect("create launcher test directory");
        let path = dir.join("launcher_profiles.json");
        assert!(!path.exists());

        ensure_launcher_profiles(&dir).unwrap();

        let raw = std::fs::read_to_string(&path).unwrap();
        let parsed: serde_json::Value = serde_json::from_str(&raw).unwrap();
        // installer 只检查文件存在，但骨架本身要是合法 profile 文档，
        // 免得将来被真正的启动器读到一半崩掉。
        assert!(parsed["profiles"].is_object());
        assert!(parsed["authenticationDatabase"].is_object());
        assert!(parsed["launcherVersion"].is_object());

        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn test_ensure_launcher_profiles_never_overwrites_existing() {
        let dir =
            crate::test_temp_dir("profiles-existing").expect("create launcher test directory");
        let path = dir.join("launcher_profiles.json");
        let mine = r#"{"profiles":{"keep":{"name":"keep"}}}"#;
        std::fs::write(&path, mine).unwrap();

        ensure_launcher_profiles(&dir).unwrap();

        // 用户已有的启动器档案绝不能被我们踩掉。
        assert_eq!(std::fs::read_to_string(&path).unwrap(), mine);

        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn test_push_tail_line_keeps_only_last_n() {
        let mut tail = VecDeque::new();
        for i in 0..(INSTALLER_OUTPUT_TAIL_LINES + 10) {
            push_tail_line(&mut tail, format!("line-{i}"));
        }
        assert_eq!(tail.len(), INSTALLER_OUTPUT_TAIL_LINES);
        assert_eq!(tail.front().unwrap(), "line-10");
        assert_eq!(
            tail.back().unwrap(),
            &format!("line-{}", INSTALLER_OUTPUT_TAIL_LINES + 9)
        );
    }

    #[test]
    fn test_format_installer_failure_includes_tail() {
        let mut tail = VecDeque::new();
        tail.push_back("There is no minecraft launcher profile in \"X\"".to_string());
        tail.push_back("There was an error during installation".to_string());

        let msg = format_installer_failure(LoaderKind::NeoForge, Some(1), &tail);
        // 这条正是根因：错误信息必须带上 installer 自己的话，
        // 否则调用方只能看到一个退出码 1。
        assert!(msg.contains("NeoForge"), "{msg}");
        assert!(msg.contains("no minecraft launcher profile"), "{msg}");
        assert!(
            msg.contains("There was an error during installation"),
            "{msg}"
        );
    }

    #[test]
    fn test_format_installer_failure_handles_empty_output() {
        let msg = format_installer_failure(LoaderKind::Forge, None, &VecDeque::new());
        assert!(msg.contains("Forge"), "{msg}");
        assert!(msg.contains("<installer 无输出>"), "{msg}");
    }
}
