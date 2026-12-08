//! Forge 加载器安装
//!
//! 下载 installer.jar 并用 Java 执行，生成版本 JSON 后用自研下载层补全

use crate::lock::InstallContext;
use std::path::Path;

use mc_launcher_core::install::loader::InstallerInvocation;
use mc_launcher_core::loader::forge;
use mc_launcher_core::loader::LoaderKind;

use crate::download::{cache, item::DownloadItem, Mirror};
use crate::error::{LauncherError, Result};
use crate::java::JavaRegistry;

/// 安装 Forge，返回版本 ID
pub async fn install_forge(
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

    let forge_ver = match loader_version {
        Some(version) => version.to_owned(),
        None => {
            let source = super::metadata_text(
                "https://maven.minecraftforge.net/net/minecraftforge/forge/maven-metadata.xml",
            )
            .await?;
            let versions = forge::parse_maven_metadata(&source)
                .map_err(|error| {
                    LauncherError::LoaderInstallFailed(format!("Invalid loader metadata: {error}"))
                })?
                .versions;
            let mc = mc_version.to_string();
            let latest = forge::latest_for_minecraft(&versions, &mc).map_err(|e| {
                LauncherError::LoaderInstallFailed(format!("forge: 获取最新版失败: {e}"))
            })?;
            latest.to_string()
        }
    };

    let forge_ver = if forge_ver.starts_with(&format!("{mc_version}-")) {
        forge_ver
    } else {
        format!("{mc_version}-{forge_ver}")
    };
    super::validate_version_component(&forge_ver)?;
    // 2. 下载 installer.jar
    let installer_url = forge::installer_url(&forge_ver);
    let checksum = super::installer_digest(&installer_url).await?;
    let installer_path = super::checked_target(
        minecraft_dir,
        &Path::new("cache").join(format!("forge-{forge_ver}-installer.jar")),
        false,
    )?;
    if let Some(parent) = installer_path.parent() {
        std::fs::create_dir_all(parent)?;
    }

    let item = DownloadItem::new(
        installer_url,
        installer_path.clone(),
        format!("forge-{forge_ver}-installer.jar"),
    )
    .with_sha1(checksum);
    let owner: std::sync::Arc<dyn Send + Sync> = context.owner();
    cache::download_file_with_owner(&item, mirror, Some(owner))
        .await
        .map_err(|e| {
            LauncherError::LoaderInstallFailed(format!("forge: 下载 installer 失败: {e}"))
        })?;

    // 5. 获取安装后的版本 ID
    let version_id = forge::forge_installed_version_id(&forge_ver)
        .map_err(|e| LauncherError::LoaderInstallFailed(format!("forge: 解析版本 ID 失败: {e}")))?;

    super::validate_profile_target(minecraft_dir, &version_id)?;

    // 4. 执行 installer（同步阻塞，需spawn_blocking）。
    //    run_installer 会先补 launcher_profiles.json —— Forge 与 NeoForge 的
    //    installer 同源，缺了官方启动器档案同样只回一个退出码 1。
    let invocation = InstallerInvocation {
        loader: LoaderKind::Forge,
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
    .map_err(|e| LauncherError::LoaderInstallFailed(format!("forge: installer join失败: {e}")))?
    .map_err(|e| LauncherError::LoaderInstallFailed(format!("forge: 执行 installer 失败: {e}")))?;

    // 6. 用自研下载层补全文件
    super::download_version_files(minecraft_dir, &version_id, mirror, context).await?;

    Ok(version_id)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_forge_installer_url() {
        let url = forge::installer_url("1.20.1-47.2.0");
        assert!(url.contains("maven.minecraftforge.net"));
        assert!(url.contains("forge-1.20.1-47.2.0-installer.jar"));
    }

    #[test]
    fn test_forge_version_id() {
        let id = forge::forge_installed_version_id("1.20.1-47.2.0").unwrap();
        assert_eq!(id, "1.20.1-forge-47.2.0");
    }
}
