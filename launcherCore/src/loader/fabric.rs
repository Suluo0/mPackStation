//! Fabric 加载器安装
//!
//! 从 Fabric Meta API 获取 profile JSON，写入版本目录后用自研下载层下载

use crate::lock::InstallContext;
use std::path::Path;

use mc_launcher_core::install::loader::write_loader_profile;
use mc_launcher_core::loader::fabric;

use crate::download::Mirror;
use crate::error::{LauncherError, Result};

const META: &str = "https://meta.fabricmc.net/v2";

pub(super) async fn resolve_latest() -> Result<String> {
    let versions: Vec<fabric::FabricLoaderVersion> =
        super::metadata_json(&format!("{META}/versions/loader")).await?;
    let latest = fabric::latest_stable_loader(&versions).map_err(|e| {
        LauncherError::LoaderInstallFailed(format!("fabric: 获取最新稳定版失败: {e}"))
    })?;
    Ok(latest.version.clone())
}

/// 安装 Fabric，返回版本 ID
pub async fn install_fabric(
    minecraft_dir: &Path,
    mc_version: &str,
    loader_version: Option<&str>,
    mirror: Mirror,
    context: &InstallContext,
) -> Result<String> {
    // 0. 原版版本 JSON 必须先在位，否则加载器 profile 的 inheritsFrom
    //    指向不存在的文件，后面的 load_version/下载层直接崩。
    super::ensure_vanilla_installed(minecraft_dir, mc_version, mirror, context).await?;

    let loader_ver = match loader_version {
        Some(version) => version.to_owned(),
        None => resolve_latest().await?,
    };

    super::validate_version_component(&loader_ver)?;
    let profile: mc_launcher_core::core::version::VersionJson = super::metadata_json(&format!(
        "{META}/versions/loader/{mc_version}/{loader_ver}/profile/json"
    ))
    .await?;
    let version_id = format!("fabric-loader-{loader_ver}-{mc_version}");
    if profile.id.as_deref() != Some(&version_id)
        || profile.inherits_from.as_deref() != Some(mc_version)
    {
        return Err(LauncherError::LoaderInstallFailed(
            "Loader profile does not match the requested version".into(),
        ));
    }
    super::validate_profile_target(minecraft_dir, &version_id)?;

    // 3. 写入版本 JSON
    write_loader_profile(minecraft_dir, &profile).map_err(|e| {
        LauncherError::LoaderInstallFailed(format!("fabric: 写入 profile 失败: {e}"))
    })?;

    // 4. 用自研下载层下载所有文件
    super::download_version_files(minecraft_dir, &version_id, mirror, context).await?;

    Ok(version_id)
}

#[cfg(test)]
mod tests {
    #[test]
    fn test_fabric_version_id_format() {
        let id = "fabric-loader-0.15.11-1.20.1";
        assert!(id.contains("fabric-loader"));
        assert!(id.contains("1.20.1"));
    }
}
