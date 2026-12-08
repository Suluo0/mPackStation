use clap::{Parser, Subcommand};
use std::path::PathBuf;

/// mPackLauncher - Minecraft 启动器内核
#[derive(Parser, Debug)]
#[command(name = "mpack-launcher", version, about, long_about = None)]
pub struct Cli {
    /// 日志级别（error/warn/info/debug/trace）
    #[arg(long, env = "MPACK_LOG", default_value = "info")]
    pub log_level: String,

    #[command(subcommand)]
    pub command: Command,
}

#[derive(Subcommand, Debug)]
pub enum Command {
    /// 安装 Minecraft 版本
    Install(InstallArgs),

    /// 启动 Minecraft
    Launch(LaunchArgs),

    /// 认证管理
    Auth {
        #[command(subcommand)]
        action: AuthCommand,
    },

    /// Java 运行时管理
    Java {
        #[command(subcommand)]
        action: JavaCommand,
    },

    /// 列出已安装版本
    List {
        /// Minecraft 实例目录
        #[arg(long, short = 'd')]
        dir: PathBuf,
    },

    /// 查看内核版本
    Version,
}

#[derive(Parser, Debug)]
pub struct InstallArgs {
    /// Minecraft 版本（如 1.20.1）；用 --mrpack 时可省略，版本由 manifest 决定
    #[arg(long)]
    pub mc: Option<String>,

    /// 从 .mrpack 导入整合包（mc/loader 版本与模组清单都取自包内 manifest）
    #[arg(long)]
    pub mrpack: Option<PathBuf>,

    /// 加载器类型（vanilla/fabric/forge/neoforge/quilt）
    #[arg(long, default_value = "vanilla")]
    pub loader: String,

    /// 加载器版本（如 0.16.5，latest 表示最新）
    #[arg(long, default_value = "latest")]
    pub loader_version: String,

    /// Minecraft 实例目录
    #[arg(long, short = 'd')]
    pub dir: PathBuf,

    /// 镜像源（auto/mojang/bmclapi）
    #[arg(long, default_value = "auto")]
    pub mirror: String,

    /// Java 可执行文件路径（留空自动检测/下载）
    #[arg(long)]
    pub java: Option<PathBuf>,
}

#[derive(Parser, Debug)]
pub struct LaunchArgs {
    /// 版本 ID（如 1.20.1 或 1.20.1-fabric-0.16.5）
    #[arg(long)]
    pub version: String,

    /// Minecraft 实例目录
    #[arg(long, short = 'd')]
    pub dir: PathBuf,

    /// 用户名（离线模式）
    #[arg(long)]
    pub username: Option<String>,

    /// 账号类型（offline/microsoft）
    #[arg(long, default_value = "offline")]
    pub account_type: String,

    /// 最大内存（如 2G、4G）
    #[arg(long)]
    pub xmx: Option<String>,

    /// 最小内存（如 512M）
    #[arg(long)]
    pub xms: Option<String>,

    /// 额外 JVM 参数（如 -XX:+UseG1GC）
    ///
    /// `allow_hyphen_values` 是必须的：JVM 参数全部以 `-` 开头，clap 默认把这种值
    /// 当成新的选项，于是 `--jvm-args "-XX:+UseG1GC"` 会报 "unexpected argument '-X' found"，
    /// GC 调优永远送不进来（2026-10-06 用真实二进制实跑发现）。
    /// 代价是分离形式下紧跟在后面的选项也会被吃掉，所以调用方应当用 `--jvm-args=<值>`。
    #[arg(long, value_delimiter = ' ', allow_hyphen_values = true)]
    pub jvm_args: Vec<String>,

    /// 额外游戏参数
    #[arg(long, value_delimiter = ' ', allow_hyphen_values = true)]
    pub game_args: Vec<String>,

    /// 等待游戏退出（默认 detach 模式）
    #[arg(long)]
    pub wait: bool,

    /// 仅本次实例启用 AI 调试桥，必须配合 --wait
    #[arg(long, requires = "wait")]
    pub ai_debug: bool,

    /// 游戏日志输出文件
    #[arg(long)]
    pub log_file: Option<PathBuf>,

    /// Java 可执行文件路径（留空自动检测）
    #[arg(long)]
    pub java: Option<PathBuf>,
}

#[derive(Subcommand, Debug)]
pub enum AuthCommand {
    /// 登录
    Login {
        /// 登录方式（offline/microsoft）
        #[arg(long, default_value = "offline")]
        provider: String,

        /// 用户名（offline 模式必填）
        #[arg(long)]
        username: Option<String>,
    },

    /// 查询指定玩家名的凭据状态
    Status {
        #[arg(long)]
        username: String,
        #[arg(long, default_value = "microsoft")]
        provider: String,
    },

    /// 移除指定玩家名的凭据
    Logout {
        #[arg(long)]
        username: String,
        #[arg(long, default_value = "microsoft")]
        provider: String,
    },
}

#[derive(Subcommand, Debug)]
pub enum JavaCommand {
    /// 列出检测到的 Java 运行时
    List {
        /// 深度扫描（全盘3层目录，较慢但更全面）
        #[arg(long)]
        deep: bool,
    },

    /// 下载指定版本的 Java
    Install {
        /// Java 大版本（8/17/21）
        #[arg(long)]
        version: u32,
        /// 镜像源（auto/mojang/bmclapi）
        #[arg(long, default_value = "auto")]
        mirror: String,
    },
}

#[cfg(test)]
mod tests {
    use super::*;
    use clap::Parser;

    fn launch_args(extra: &[&str]) -> LaunchArgs {
        let mut argv = vec![
            "mpack-launcher",
            "launch",
            "--version",
            "1.21.1",
            "--dir",
            "/mc",
        ];
        argv.extend_from_slice(extra);
        match Cli::try_parse_from(argv).expect("argv 应当能解析").command {
            Command::Launch(a) => a,
            _ => panic!("expected launch subcommand"),
        }
    }

    /// 回归：JVM 参数全部以 `-` 开头，而 clap 默认把 hyphen 开头的值当成新选项。
    /// 缺了 `allow_hyphen_values` 时这里会报 "unexpected argument '-X' found" ——
    /// 也就是说 GC 调优参数会「传了但送不到」，而且看起来像参数写错了。
    #[test]
    fn test_jvm_args_accept_hyphen_values_with_equals() {
        let a = launch_args(&["--jvm-args=-XX:+UseG1GC -XX:MaxGCPauseMillis=200"]);
        assert_eq!(a.jvm_args, vec!["-XX:+UseG1GC", "-XX:MaxGCPauseMillis=200"]);
    }

    /// 分离形式也应当可用（调用方改回一个个跟参数时不会静默失败）。
    #[test]
    fn test_jvm_args_accept_hyphen_values_separated() {
        let a = launch_args(&["--jvm-args", "-XX:+UseG1GC"]);
        assert_eq!(a.jvm_args, vec!["-XX:+UseG1GC"]);
    }

    #[test]
    fn test_jvm_args_default_is_empty() {
        assert!(launch_args(&[]).jvm_args.is_empty());
    }

    #[test]
    fn test_memory_flags_parse_in_both_forms() {
        let a = launch_args(&["--xmx", "8192", "--xms", "1024"]);
        assert_eq!(a.xmx.as_deref(), Some("8192"));
        assert_eq!(a.xms.as_deref(), Some("1024"));

        let a = launch_args(&["--xmx=8G", "--xms=1G"]);
        assert_eq!(a.xmx.as_deref(), Some("8G"));
        assert_eq!(a.xms.as_deref(), Some("1G"));
    }
}
