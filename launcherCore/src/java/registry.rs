//! Java 运行时注册表：管理已检测到的 Java 版本，按版本查询

use std::collections::HashMap;
use std::path::Path;

use mc_launcher_core::core::version::VersionJson;

use super::detect::{scan_candidates, JavaRuntime};
use crate::error::LauncherError;
use crate::Result;

pub struct JavaRequirement {
    pub major: u32,
    pub component: Option<String>,
}

impl JavaRequirement {
    pub fn from_version(version: &VersionJson, version_id: &str) -> Result<Self> {
        if let Some(java) = &version.java_version {
            if java.major_version <= 0 || java.component.trim().is_empty() {
                return Err(LauncherError::InvalidArgument(
                    "Invalid javaVersion metadata".into(),
                ));
            }
            return Ok(Self {
                major: java.major_version as u32,
                component: Some(java.component.clone()),
            });
        }
        let base = version.inherits_from.as_deref().unwrap_or(version_id);
        Ok(Self {
            major: mc_version_to_java(base)?,
            component: None,
        })
    }
}

/// Java 运行时管理器
pub struct JavaRegistry {
    /// 已检测到的 Java 运行时列表
    runtimes: Vec<JavaRuntime>,
    probes_failed: bool,
}

impl JavaRegistry {
    /// 创建空的注册表
    pub fn new() -> Self {
        Self {
            runtimes: Vec::new(),
            probes_failed: false,
        }
    }

    /// 扫描系统并创建注册表
    pub fn detect() -> Self {
        let (runtimes, probes_failed) = scan_candidates(false);
        Self {
            runtimes,
            probes_failed,
        }
    }

    pub fn for_path(explicit: Option<&Path>) -> Result<Self> {
        let Some(path) = explicit else {
            return Ok(Self::detect());
        };
        let executable = path
            .canonicalize()
            .map_err(|_| LauncherError::InvalidArgument("指定的 Java 可执行文件不存在".into()))?;
        let runtime =
            JavaRuntime::detect_from(&executable).ok_or(LauncherError::JavaProbeFailed)?;
        Ok(Self {
            runtimes: vec![runtime],
            probes_failed: false,
        })
    }

    pub fn select(&self, requirement: &JavaRequirement) -> Result<&JavaRuntime> {
        if let Some(runtime) = self.find(requirement.major) {
            tracing::debug!(java_major = runtime.major_version, component = ?requirement.component, "Java runtime verified");
            return Ok(runtime);
        }
        if let Some(runtime) = self
            .runtimes
            .iter()
            .max_by_key(|runtime| runtime.major_version)
        {
            return Err(LauncherError::JavaVersionIncompatible {
                found: runtime.version_string.clone(),
                required: requirement.major,
            });
        }
        if self.probes_failed {
            return Err(LauncherError::JavaProbeFailed);
        }
        Err(LauncherError::JavaNotFound {
            required: requirement.major,
        })
    }

    /// 深度扫描系统并创建注册表（全盘3层目录扫描，较慢但更全面）
    pub fn detect_deep() -> Self {
        let (runtimes, probes_failed) = scan_candidates(true);
        Self {
            runtimes,
            probes_failed,
        }
    }

    /// 获取所有已检测到的 Java 运行时
    pub fn list(&self) -> &[JavaRuntime] {
        &self.runtimes
    }

    /// 查找满足最低主版本要求的 Java
    ///
    /// 选择满足最低主版本要求的最小版本。
    pub fn find(&self, required_major: u32) -> Option<&JavaRuntime> {
        self.runtimes
            .iter()
            .filter(|runtime| runtime.major_version >= required_major)
            .min_by_key(|runtime| runtime.major_version)
    }

    /// 查找精确主版本的 Java
    pub fn find_exact(&self, major: u32) -> Option<&JavaRuntime> {
        self.runtimes.iter().find(|rt| rt.major_version == major)
    }

    /// 按主版本分组
    pub fn by_major_version(&self) -> HashMap<u32, Vec<&JavaRuntime>> {
        let mut map: HashMap<u32, Vec<&JavaRuntime>> = HashMap::new();
        for rt in &self.runtimes {
            map.entry(rt.major_version).or_default().push(rt);
        }
        map
    }
}

impl Default for JavaRegistry {
    fn default() -> Self {
        Self::new()
    }
}

/// 根据 Minecraft 版本确定所需的 Java 主版本
///
/// 映射规则：
/// - 1.16.5 及更早 → Java 8
/// - 1.17 → Java 16
/// - 1.18 ~ 1.20.4 → Java 17
/// - 1.20.5 到已知 1.21 系列 → Java 21
pub fn mc_version_to_java(mc_version: &str) -> Result<u32> {
    let invalid = || {
        LauncherError::InvalidArgument(format!(
            "Minecraft {mc_version} requires javaVersion metadata"
        ))
    };
    let mut parts = mc_version.split('.');
    let major = parts.next().ok_or_else(invalid)?;
    let minor: u32 = parts
        .next()
        .ok_or_else(invalid)?
        .parse()
        .map_err(|_| invalid())?;
    let patch: u32 = parts
        .next()
        .map(str::parse)
        .transpose()
        .map_err(|_| invalid())?
        .unwrap_or(0);
    if major != "1" || parts.next().is_some() {
        return Err(invalid());
    }
    match (minor, patch) {
        (0..=16, _) => Ok(8),
        (17, _) => Ok(16),
        (18..=19, _) | (20, 0..=4) => Ok(17),
        (20, 5..=6) | (21, 0..=11) => Ok(21),
        _ => Err(invalid()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_mc_version_to_java_1_16_5() {
        assert_eq!(mc_version_to_java("1.16.5").unwrap(), 8);
    }

    #[test]
    fn test_mc_version_to_java_1_12_2() {
        assert_eq!(mc_version_to_java("1.12.2").unwrap(), 8);
    }

    #[test]
    fn test_mc_version_to_java_1_17() {
        assert_eq!(mc_version_to_java("1.17").unwrap(), 16);
    }

    #[test]
    fn test_mc_version_to_java_1_18_2() {
        assert_eq!(mc_version_to_java("1.18.2").unwrap(), 17);
    }

    #[test]
    fn test_mc_version_to_java_1_20_1() {
        assert_eq!(mc_version_to_java("1.20.1").unwrap(), 17);
    }

    #[test]
    fn test_mc_version_to_java_1_20_4() {
        assert_eq!(mc_version_to_java("1.20.4").unwrap(), 17);
    }

    #[test]
    fn test_mc_version_to_java_1_20_5() {
        assert_eq!(mc_version_to_java("1.20.5").unwrap(), 21);
    }

    #[test]
    fn test_mc_version_to_java_1_21() {
        assert_eq!(mc_version_to_java("1.21").unwrap(), 21);
    }

    #[test]
    fn test_mc_version_to_java_1_21_1() {
        assert_eq!(mc_version_to_java("1.21.1").unwrap(), 21);
    }

    #[test]
    fn snapshots_use_declared_compatible_runtime_instead_of_a_guess() {
        let version: VersionJson = serde_json::from_str(
            r#"{"javaVersion":{"majorVersion":25,"component":"java-runtime-test"}}"#,
        )
        .unwrap();
        let requirement = JavaRequirement::from_version(&version, "26w01a").unwrap();
        assert_eq!(requirement.major, 25);
        let unknown: VersionJson = serde_json::from_str("{}").unwrap();
        for id in ["1.20.5-pre1", "1.20.5.2", "26w01a", "26.1"] {
            assert!(JavaRequirement::from_version(&unknown, id).is_err(), "{id}");
        }
    }

    #[test]
    fn unavailable_runtime_is_distinct_from_failed_verification() {
        let mut registry = JavaRegistry::new();
        let requirement = JavaRequirement {
            major: 21,
            component: None,
        };
        assert!(matches!(
            registry.select(&requirement),
            Err(LauncherError::JavaNotFound { required: 21 })
        ));
        registry.probes_failed = true;
        assert!(matches!(
            registry.select(&requirement),
            Err(LauncherError::JavaProbeFailed)
        ));
    }

    #[test]
    fn test_registry_find() {
        let mut registry = JavaRegistry::new();
        // 手动添加测试数据
        registry.runtimes = vec![
            JavaRuntime {
                executable: "/usr/lib/jvm/java-8/bin/java".into(),
                major_version: 8,
                version_string: "1.8.0_381".into(),
                vendor: None,
            },
            JavaRuntime {
                executable: "/usr/lib/jvm/java-17/bin/java".into(),
                major_version: 17,
                version_string: "17.0.8".into(),
                vendor: None,
            },
            JavaRuntime {
                executable: "/usr/lib/jvm/java-21/bin/java".into(),
                major_version: 21,
                version_string: "21.0.1".into(),
                vendor: None,
            },
        ];

        // 找 Java 17：应该返回 17（满足要求的最低版本）
        let rt = registry.find(17).unwrap();
        assert_eq!(rt.major_version, 17);

        // 找 Java 16：应该返回 17（>=16 的最低版本）
        let rt = registry.find(16).unwrap();
        assert_eq!(rt.major_version, 17);

        assert!(registry.find(25).is_none());
        let required = JavaRequirement {
            major: 25,
            component: None,
        };
        assert!(matches!(
            registry.select(&required),
            Err(LauncherError::JavaVersionIncompatible { required: 25, .. })
        ));
    }
}
