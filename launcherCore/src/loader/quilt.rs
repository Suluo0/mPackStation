//! Quilt 加载器安装
//!
//! 从 Quilt Meta API 获取 profile JSON，写入版本目录后用自研下载层下载

use crate::lock::InstallContext;
use std::path::Path;

use mc_launcher_core::install::loader::write_loader_profile;
use mc_launcher_core::loader::quilt;

use crate::download::Mirror;
use crate::error::{LauncherError, Result};

/// 安装 Quilt，返回版本 ID
pub async fn install_quilt(
    minecraft_dir: &Path,
    mc_version: &str,
    loader_version: Option<&str>,
    mirror: Mirror,
    context: &InstallContext,
) -> Result<String> {
    // 0. 原版版本 JSON 必须先在位，否则加载器 profile 的 inheritsFrom
    //    指向不存在的文件，后面的 load_version/下载层直接崩。
    super::ensure_vanilla_installed(minecraft_dir, mc_version, mirror, context).await?;

    const META: &str = "https://meta.quiltmc.org/v3";
    let loader_ver = match loader_version {
        Some(version) => version.to_owned(),
        None => {
            let versions: Vec<quilt::QuiltLoaderVersion> =
                super::metadata_json(&format!("{META}/versions/loader")).await?;
            let latest = quilt::latest_loader(&versions).map_err(|e| {
                LauncherError::LoaderInstallFailed(format!("quilt: 获取最新版失败: {e}"))
            })?;
            latest.version.clone()
        }
    };

    super::validate_version_component(&loader_ver)?;
    let profile: mc_launcher_core::core::version::VersionJson = super::metadata_json(&format!(
        "{META}/versions/loader/{mc_version}/{loader_ver}/profile/json"
    ))
    .await?;
    let version_id = format!("quilt-loader-{loader_ver}-{mc_version}");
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
        LauncherError::LoaderInstallFailed(format!("quilt: 写入 profile 失败: {e}"))
    })?;

    // 4. 用自研下载层下载所有文件
    super::download_version_files(minecraft_dir, &version_id, mirror, context).await?;

    Ok(version_id)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_quilt_version_id_format() {
        let id = "quilt-loader-0.26.0-1.20.1";
        assert!(id.contains("quilt-loader"));
        assert!(id.contains("1.20.1"));
    }
}
