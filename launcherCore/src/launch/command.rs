//! 启动命令构建：封装 mc-launcher-core 的命令构建

use std::path::{Path, PathBuf};

use mc_launcher_core::account::Account;
use mc_launcher_core::command::builder::{LaunchCommand, LaunchOptions};
use mc_launcher_core::compatibility::CompatibilityPolicy;
use mc_launcher_core::core::version::VersionJson;
use mc_launcher_core::launcher::Launcher;

use crate::error::LauncherError;
use crate::Result;

/// JVM 调参：堆上下限 + 额外参数。
///
/// 三项打包在一起，是因为它们同源（都由宿主的推荐算法产出），且都必须在
/// main class 之前注入（见 `build_command`）。
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct JvmTuning {
    /// 最大堆 `-Xmx`，MB
    pub max_memory_mb: Option<u32>,
    /// 初始堆 `-Xms`，MB
    pub min_memory_mb: Option<u32>,
    /// 额外 JVM 参数（GC 调优等），按原样注入
    pub extra_jvm_args: Vec<String>,
}

impl JvmTuning {
    /// 求实际生效的 `(xms, xmx)`。
    ///
    /// JVM 拒绝 `-Xms` 大于 `-Xmx`（"Initial heap size set to a larger value
    /// than the maximum heap size"）并直接退出，所以注入前把下限压到上限。
    /// 调用方给了一对矛盾的值时，以内核能启动为准，而不是让整次启动失败。
    fn effective_heap(&self) -> (Option<u32>, Option<u32>) {
        let xmx = self.max_memory_mb;
        let xms = match (self.min_memory_mb, xmx) {
            (Some(lo), Some(hi)) => Some(lo.min(hi)),
            (lo, _) => lo,
        };
        (xms, xmx)
    }

    /// 展开成注入序：`-Xms` → `-Xmx` → 额外参数。
    fn to_jvm_args(&self) -> Vec<String> {
        let (xms, xmx) = self.effective_heap();
        let mut out: Vec<String> = Vec::with_capacity(2 + self.extra_jvm_args.len());
        if let Some(lo) = xms {
            out.push(format!("-Xms{}m", lo));
        }
        if let Some(hi) = xmx {
            out.push(format!("-Xmx{}m", hi));
        }
        out.extend(self.extra_jvm_args.iter().cloned());
        out
    }
}

/// 启动参数
#[derive(Debug, Clone)]
pub struct LaunchParams {
    /// 玩家用户名（离线模式）
    pub username: String,
    /// Java 可执行文件路径
    pub java_executable: PathBuf,
    /// 游戏目录；`None` 时取实例根目录（**不是** `versions/<id>`）。
    /// 整合包的 mods/config 都铺在根目录，隔离启动会一个模组都扫不到。
    pub game_directory: Option<PathBuf>,
    /// JVM 调参（堆上下限 + 额外参数）
    pub tuning: JvmTuning,
    /// 自定义窗口大小 (width, height)
    pub resolution: Option<(u32, u32)>,
}

impl LaunchParams {
    /// 创建离线模式启动参数
    pub fn offline(username: impl Into<String>, java_executable: impl Into<PathBuf>) -> Self {
        Self {
            username: username.into(),
            java_executable: java_executable.into(),
            game_directory: None,
            tuning: JvmTuning::default(),
            resolution: None,
        }
    }
}

/// 组装上游的启动选项。
///
/// 【gameDir 必须是实例根目录】这里踩过一个很隐蔽的坑：`LaunchParams::offline()`
/// 把 `game_directory` 留成 `None`，而上游把 `None` 解释成「版本隔离」——
/// 也就是把 gameDir 落到 `<实例>/versions/<版本 id>/`。结果启动命令里是
/// `--gameDir ...\versions\neoforge-21.1.247`，游戏老老实实去那个目录找 `mods/`，
/// 自然是空的：日志里 Mod List 只剩 Minecraft + NeoForge 两条，
/// 187 个模组一个都没加载，而**日志里没有任何报错**。
///
/// 整合包的模组、config、defaultconfigs、options.txt 全都铺在实例根目录
/// （见 import 的落盘布局），所以这里显式钉死成根目录，不再依赖上游的默认值。
fn launch_options(params: &LaunchParams, minecraft_dir: &Path) -> LaunchOptions {
    LaunchOptions {
        account: Account::offline(&params.username),
        java_executable: Some(params.java_executable.clone()),
        game_directory: Some(
            params
                .game_directory
                .clone()
                .unwrap_or_else(|| minecraft_dir.to_path_buf()),
        ),
        launcher_name: "mPackLauncher".to_string(),
        launcher_version: env!("CARGO_PKG_VERSION").to_string(),
        custom_resolution: params.resolution,
        compatibility: CompatibilityPolicy::Auto,
        ..Default::default()
    }
}

/// 构建 Minecraft 启动命令
///
/// 使用 mc-launcher-core 构建命令，然后注入自定义 JVM 参数（如 -Xmx）。
pub fn build_command(
    version: &VersionJson,
    minecraft_dir: &Path,
    params: &LaunchParams,
) -> Result<LaunchCommand> {
    let launcher = Launcher::new(minecraft_dir);

    let options = launch_options(params, minecraft_dir);

    let mut command = launcher
        .build_launch_command_from_version(version, options)
        .map_err(|e| LauncherError::Internal(format!("构建启动命令失败: {}", e)))?;

    // 注入内存与额外 JVM 参数。
    //
    // 上游的 `LaunchOptions` 没有内存字段（mc-launcher-core 0.1.2 全仓 0 处），
    // 所以只能用注入的方式补上，位置由 insert_jvm_args 保证。
    let main_class = version
        .main_class
        .clone()
        .unwrap_or_else(|| "net.minecraft.client.main.Main".to_string());
    // A merged NeoForge profile can repeat a library coordinate.
    // BootstrapLauncher cannot mount a JAR twice in the same module.
    if let Some(classpath) = command.args.iter().position(|arg| arg == "-cp" || arg == "-classpath") {
        if let Some(value) = command.args.get_mut(classpath + 1) {
            let mut seen = std::collections::HashSet::new();
            let paths = std::env::split_paths(value).filter(|path| seen.insert(path.clone()));
            *value = std::env::join_paths(paths)
                .map_err(|error| LauncherError::Internal(format!("Invalid classpath: {error}")))?
                .to_string_lossy().into_owned();
        }
    }
    insert_jvm_args(&mut command.args, params.tuning.to_jvm_args(), &main_class);

    Ok(command)
}

/// 把 JVM 参数插到 main class **之前**。
///
/// 上游 `build_launch_command` 产出的布局固定是 `[JVM 参数…, main class, 游戏参数…]`，
/// 插到 main class 之后会被当成游戏参数直接丢掉（游戏会忽略未知的 `-Xmx`）。
/// 找不到 main class 时插到最前：最坏也只是 JVM 参数顺序变了，仍然生效。
fn insert_jvm_args(args: &mut Vec<String>, jvm_args: Vec<String>, main_class: &str) {
    if jvm_args.is_empty() {
        return;
    }
    let pos = args.iter().position(|a| a == main_class).unwrap_or(0);
    for (i, arg) in jvm_args.into_iter().enumerate() {
        args.insert(pos + i, arg);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_launch_params_offline() {
        let params = LaunchParams::offline("Steve", "/usr/bin/java");
        assert_eq!(params.username, "Steve");
        assert_eq!(params.java_executable, PathBuf::from("/usr/bin/java"));
        // offline() 本身不设 game_directory —— 谁用谁负责钉死，见下一条用例。
        assert!(params.game_directory.is_none());
    }

    /// 回归：gameDir 必须是实例根目录，不能是 `versions/<id>`。
    /// 否则模组目录扫不到，游戏能起来但一个模组都不加载，且日志无报错。
    #[test]
    fn test_game_dir_is_instance_root_not_version_dir() {
        let params = LaunchParams::offline("Steve", "/usr/bin/java");
        let instance = Path::new("/instances/MyPack");
        let options = launch_options(&params, instance);
        assert_eq!(options.game_directory.as_deref(), Some(instance));
    }

    /// 显式指定 game_directory 时以它为准（版本隔离仍可选用，只是不再是默认）。
    #[test]
    fn test_explicit_game_dir_wins() {
        let mut params = LaunchParams::offline("Steve", "/usr/bin/java");
        params.game_directory = Some(PathBuf::from("/isolated/v1"));
        let options = launch_options(&params, Path::new("/instances/MyPack"));
        assert_eq!(
            options.game_directory.as_deref(),
            Some(Path::new("/isolated/v1"))
        );
    }

    #[test]
    fn test_default_tuning_injects_nothing() {
        assert!(JvmTuning::default().to_jvm_args().is_empty());
    }

    #[test]
    fn test_jvm_args_order_is_xms_then_xmx_then_extras() {
        let tuning = JvmTuning {
            max_memory_mb: Some(10240),
            min_memory_mb: Some(1024),
            extra_jvm_args: vec![
                "-XX:+UseG1GC".to_string(),
                "-XX:MaxGCPauseMillis=200".to_string(),
            ],
        };
        assert_eq!(
            tuning.to_jvm_args(),
            vec![
                "-Xms1024m",
                "-Xmx10240m",
                "-XX:+UseG1GC",
                "-XX:MaxGCPauseMillis=200",
            ]
        );
    }

    /// JVM 会因为 `-Xms > -Xmx` 直接拒绝启动，所以下限必须被压到上限。
    #[test]
    fn test_xms_clamped_to_xmx() {
        let tuning = JvmTuning {
            max_memory_mb: Some(4096),
            min_memory_mb: Some(8192),
            extra_jvm_args: Vec::new(),
        };
        assert_eq!(tuning.effective_heap(), (Some(4096), Some(4096)));
        assert_eq!(tuning.to_jvm_args(), vec!["-Xms4096m", "-Xmx4096m"]);
    }

    #[test]
    fn test_xms_only_is_allowed() {
        let tuning = JvmTuning {
            max_memory_mb: None,
            min_memory_mb: Some(1024),
            extra_jvm_args: Vec::new(),
        };
        assert_eq!(tuning.to_jvm_args(), vec!["-Xms1024m"]);
    }

    /// 回归：JVM 参数必须落在 main class 之前，否则会被当成游戏参数丢掉。
    #[test]
    fn test_jvm_args_go_before_main_class() {
        let mut args = vec![
            "-Djava.library.path=/natives".to_string(),
            "net.minecraft.client.main.Main".to_string(),
            "--version".to_string(),
            "1.21.1".to_string(),
        ];
        insert_jvm_args(
            &mut args,
            vec!["-Xms1024m".to_string(), "-Xmx8192m".to_string()],
            "net.minecraft.client.main.Main",
        );
        assert_eq!(
            args,
            vec![
                "-Djava.library.path=/natives",
                "-Xms1024m",
                "-Xmx8192m",
                "net.minecraft.client.main.Main",
                "--version",
                "1.21.1",
            ]
        );
    }

    /// main class 缺失（版本 JSON 没写）时插到最前，而不是被静默丢弃。
    #[test]
    fn test_jvm_args_fall_back_to_front() {
        let mut args = vec!["-cp".to_string(), "a.jar".to_string()];
        insert_jvm_args(&mut args, vec!["-Xmx4096m".to_string()], "Other.Main");
        assert_eq!(args, vec!["-Xmx4096m", "-cp", "a.jar"]);
    }
}
