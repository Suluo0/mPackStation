//! NeoForge 加载器安装
//!
//! 下载 installer.jar 并用 Java 执行，生成版本 JSON 后用自研下载层补全

use crate::lock::InstallContext;
use std::path::Path;

use mc_launcher_core::install::loader::InstallerInvocation;
use mc_launcher_core::loader::neoforge;
use mc_launcher_core::loader::LoaderKind;

use crate::download::{cache, item::DownloadItem, Mirror};
use crate::error::{LauncherError, Result};
use crate::java::JavaRegistry;

/// 安装 NeoForge，返回版本 ID
pub async fn install_neoforge(
    minecraft_dir: &Path,
    mc_version: &str,
    loader_version: Option<&str>,
    mirror: Mirror,
    java_registry: &JavaRegistry,
    context: &InstallContext,
) -> Result<String> {
    // 0. 原版版本 JSON 必须先在位，否则加载器 profile 的 inheritsFrom
    //    指向不存在的文件，后面的 load_version/下载层直接崩。
    super::ensure_vanilla_installed(minecraft_dir, mc_version, mirror, context).await?;

    let required = crate::install::installed_java_requirement(minecraft_dir, mc_version)?;
    let java_path = java_registry.select(&required)?.executable.clone();

    let neoforge_ver = match loader_version {
        Some(version) => version.to_owned(),
        None => {
            let source = super::metadata_text(
                "https://maven.neoforged.net/releases/net/neoforged/neoforge/maven-metadata.xml",
            )
            .await?;
            let versions = neoforge::parse_maven_metadata(&source)
                .map_err(|error| {
                    LauncherError::LoaderInstallFailed(format!("Invalid loader metadata: {error}"))
                })?
                .versions;
            let mc = mc_version.to_string();
            let latest = neoforge::latest_for_minecraft(&versions, &mc).map_err(|e| {
                LauncherError::LoaderInstallFailed(format!("neoforge: 获取最新版失败: {e}"))
            })?;
            latest.to_string()
        }
    };

    super::validate_version_component(&neoforge_ver)?;
    // 2. 下载 installer.jar
    let installer_url = neoforge::installer_url(&neoforge_ver);
    let checksum = super::installer_digest(&installer_url).await?;
    let installer_path = super::checked_target(
        minecraft_dir,
        &Path::new("cache").join(format!("neoforge-{neoforge_ver}-installer.jar")),
        false,
    )?;
    if let Some(parent) = installer_path.parent() {
        std::fs::create_dir_all(parent)?;
    }

    let item = DownloadItem::new(
        installer_url,
        installer_path.clone(),
        format!("neoforge-{neoforge_ver}-installer.jar"),
    )
    .with_sha1(checksum);
    let owner: std::sync::Arc<dyn Send + Sync> = context.owner();
    cache::download_file_with_owner(&item, mirror, Some(owner))
        .await
        .map_err(|e| {
            LauncherError::LoaderInstallFailed(format!("neoforge: 下载 installer 失败: {e}"))
        })?;

    // 5. 获取安装后的版本 ID
    let version_id = neoforge::neoforge_installed_version_id(mc_version, &neoforge_ver);

    super::validate_profile_target(minecraft_dir, &version_id)?;

    // 4. 执行 installer（同步阻塞，需spawn_blocking）。
    //    run_installer 会先补 launcher_profiles.json —— NeoForge installer 不认
    //    「没有官方启动器档案」的实例目录，缺了它就只回一个退出码 1。
    let invocation = InstallerInvocation {
        loader: LoaderKind::NeoForge,
        java_executable: java_path,
        installer_path: installer_path.clone(),
        minecraft_dir: minecraft_dir.to_path_buf(),
    };
    let _instance_owner = context.owner();
    tokio::task::spawn_blocking(move || {
        let _owner = _instance_owner;
        super::run_installer(&invocation)
    })
    .await
    .map_err(|e| LauncherError::LoaderInstallFailed(format!("neoforge: installer join失败: {e}")))?
    .map_err(|e| {
        LauncherError::LoaderInstallFailed(format!("neoforge: 执行 installer 失败: {e}"))
    })?;

    // 6. 用自研下载层补全文件
    super::download_version_files(minecraft_dir, &version_id, mirror, context).await?;

    Ok(version_id)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_neoforge_installer_url() {
        let url = neoforge::installer_url("20.4.80-beta");
        assert!(url.contains("maven.neoforged.net"));
        assert!(url.contains("neoforge-20.4.80-beta-installer.jar"));
    }

    #[test]
    fn test_neoforge_version_id() {
        let id = neoforge::neoforge_installed_version_id("1.20.4", "20.4.80-beta");
        assert_eq!(id, "neoforge-20.4.80-beta");
    }
}
