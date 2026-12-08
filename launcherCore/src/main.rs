mod ai_debug;

use clap::Parser;
use mpack_launcher::auth::{save_account, OfflineAccount, StoredAccount};
use mpack_launcher::cli::{Cli, Command};
use mpack_launcher::download::Mirror;
use mpack_launcher::error::LauncherError;
use mpack_launcher::java::{download_java, JavaRegistry};
use mpack_launcher::launch::JvmTuning;
use mpack_launcher::protocol::Protocol;
use serde_json::json;

#[tokio::main]
async fn main() -> Result<(), LauncherError> {
    let cli = Cli::parse();

    // 初始化日志（stderr，与 stdout 协议分离）
    tracing_subscriber::fmt()
        .with_writer(std::io::stderr)
        .with_env_filter(format!("mpack_launcher={}", cli.log_level.to_lowercase()))
        .init();

    let result: Result<(), LauncherError> = match cli.command {
        Command::Version => {
            Protocol::success(json!({
                "name": "mpack-launcher",
                "version": env!("CARGO_PKG_VERSION"),
            }));
            Ok(())
        }
        Command::Install(args) => {
            match run_install(&args).await {
                Ok(payload) => {
                    // 载荷里必有 version_id；mrpack 路径额外带包名/模组数/overrides 数
                    Protocol::success(payload);
                    Ok(())
                }
                Err(e) => Err(e),
            }
        }
        Command::Launch(args) => {
            // The workbench launch and installer must not mutate the same instance
            // concurrently. The guard lives through bridge cleanup and game exit.
            let _instance_lock = match mpack_launcher::lock::DirectoryLock::acquire(&args.dir) {
                Ok(lock) => lock,
                Err(error) => {
                    Protocol::failure(&error);
                    std::process::exit(error.exit_code());
                }
            };
            let username = args.username.unwrap_or_else(|| "Player".to_string());
            let detach = !args.wait;
            let identity = std::env::var_os("MPACK_LAUNCH_IDENTITY").map(std::path::PathBuf::from);
            // `--xms` / `--jvm-args` 在 cli.rs 里一直声明着，但这里此前只读了 `--xmx`，
            // 另两个被 clap 解析后静默丢弃 —— 于是「固定堆」和「GC 调优」在内核侧根本
            // 无法生效（见记录文档 G-014）。现在三个都消费掉。
            let mut tuning = JvmTuning {
                max_memory_mb: args.xmx.as_deref().and_then(parse_memory_mb),
                min_memory_mb: args.xms.as_deref().and_then(parse_memory_mb),
                extra_jvm_args: args.jvm_args.clone(),
            };

            if args.account_type != "offline" {
                Err(LauncherError::InvalidArgument(format!(
                    "当前启动路径只支持 offline 账号，不支持 {}",
                    args.account_type
                )))
            } else {
                let debug_session = if args.ai_debug {
                    match ai_debug::DebugSession::prepare(&args.dir, &args.version) {
                        Ok(session) => {
                            tuning.extra_jvm_args.push(session.jvm_option());
                            Some(session)
                        }
                        Err(error) => {
                            Protocol::failure(&error);
                            std::process::exit(error.exit_code());
                        }
                    }
                } else {
                    None
                };
                match mpack_launcher::install::launch_game(
                    &args.dir,
                    &args.version,
                    &username,
                    args.java,
                    tuning,
                    detach,
                    args.log_file,
                ) {
                    Ok(mpack_launcher::install::LaunchOutcome::Detached(pid)) => {
                        Protocol::success(json!({ "pid": pid }));
                        Ok(())
                    }
                    Ok(mpack_launcher::install::LaunchOutcome::Attached(mut game)) => {
                        // 托管模式（--wait）：先报 pid，再流式转发游戏输出（B2）。
                        // 顺序很关键 —— pid 必须在读流之前发出，后端任务才能在几百毫秒内
                        // 结束，而不是被一场几十分钟的游戏拖住（G-013）。
                        #[cfg(windows)]
                        if let Some(path) = &identity {
                            if let Err(error) = game.record_identity(path) {
                                drop(debug_session);
                                Protocol::failure(&error);
                                std::process::exit(error.exit_code());
                            }
                        }
                        let pid = game.id();
                        let mut result = json!({ "pid": pid, "managed": true });
                        if let Some(session) = &debug_session {
                            session.started(pid);
                            result["debugSessionId"] = json!(session.id.to_string());
                        }
                        Protocol::success(result);

                        stream_game_output(&mut game);
                        // 管道 EOF 之后 wait 立刻返回：拿到真实退出码，崩溃不再报成功。
                        let status = game.wait();
                        drop(debug_session);
                        drop(_instance_lock);
                        let code = match status {
                            Ok(status) => status.code().unwrap_or(-1),
                            Err(error) => {
                                tracing::warn!(%error, "Could not observe the managed game exit");
                                return Err(error);
                            }
                        };
                        if let Some(path) = &identity {
                            if let Err(error) = mpack_launcher::launch::process::write_session_proof(
                                &path.with_extension("exit"),
                                code.to_string().as_bytes(),
                            ) {
                                tracing::warn!(%error, "Could not persist managed game exit");
                            }
                        }
                        Protocol::exit(code);
                        Ok(())
                    }
                    Err(e) => Err(e),
                }
            }
        }
        Command::List { dir } => match mpack_launcher::install::list_installed_versions(&dir) {
            Ok(versions) => {
                Protocol::success(json!({ "versions": versions }));
                Ok(())
            }
            Err(e) => Err(e),
        },
        Command::Java { action } => match action {
            mpack_launcher::cli::JavaCommand::List { deep } => {
                let registry = if deep {
                    JavaRegistry::detect_deep()
                } else {
                    JavaRegistry::detect()
                };
                let runtimes: Vec<_> = registry
                    .list()
                    .iter()
                    .map(|rt| {
                        json!({
                            "executable": rt.executable,
                            "major_version": rt.major_version,
                            "version": rt.version_string,
                            "vendor": rt.vendor,
                        })
                    })
                    .collect();
                Protocol::success(json!({ "runtimes": runtimes }));
                Ok(())
            }
            mpack_launcher::cli::JavaCommand::Install { version, mirror } => {
                let mirror = Mirror::from_str(&mirror);
                Protocol::phase("downloading", &format!("正在下载 Java {}", version));
                let runtime_dir = std::env::current_exe()
                    .ok()
                    .and_then(|p| p.parent().map(|p| p.join("runtime")))
                    .unwrap_or_else(|| std::path::PathBuf::from("runtime"));
                let java_path = download_java(version, mirror, &runtime_dir).await?;
                Protocol::success(json!({
                    "version": version,
                    "path": java_path,
                    "runtime_dir": runtime_dir,
                }));
                Ok(())
            }
        },
        Command::Auth { action } => match action {
            mpack_launcher::cli::AuthCommand::Login { provider, username } => {
                match provider.as_str() {
                    "offline" => {
                        let username = username.ok_or_else(|| {
                            LauncherError::InvalidArgument(
                                "offline 登录需要 --username 参数".into(),
                            )
                        })?;
                        let account = OfflineAccount::new(&username);
                        let stored = StoredAccount::offline(&account.username, &account.uuid);
                        save_account(&stored)?;
                        Protocol::success(json!({
                            "provider": "offline",
                            "username": account.username,
                            "uuid": account.uuid,
                        }));
                        Ok(())
                    }
                    "microsoft" => {
                        // 1. 请求 device code
                        Protocol::phase("authenticating", "正在获取设备登录码...");
                        let device_code = mpack_launcher::auth::request_device_code().await?;
                        Protocol::phase(
                            "await_user",
                            &format!(
                                "请打开 {} 并输入代码: {}",
                                device_code.verification_uri, device_code.user_code
                            ),
                        );
                        // 输出 device code 信息供调用方读取
                        Protocol::action_required(json!({
                            "action": "microsoft_device_code",
                            "user_code": device_code.user_code,
                            "verification_uri": device_code.verification_uri,
                            "message": format!("请打开 {} 输入代码 {}", device_code.verification_uri, device_code.user_code),
                        }));
                        // 2. 轮询 token（阻塞等待用户登录）
                        let ms_account = mpack_launcher::auth::poll_token(&device_code).await?;
                        let stored = StoredAccount::microsoft(
                            &ms_account.username,
                            &ms_account.uuid,
                            &ms_account.minecraft_access_token,
                            &ms_account.microsoft_refresh_token,
                        );
                        save_account(&stored)?;
                        Protocol::phase(
                            "authenticated",
                            &format!("登录成功: {}", ms_account.username),
                        );
                        Protocol::success(json!({
                            "provider": "microsoft",
                            "username": ms_account.username,
                            "uuid": ms_account.uuid,
                        }));
                        Ok(())
                    }
                    other => Err(LauncherError::InvalidArgument(format!(
                        "不支持的登录方式: {}（支持 offline/microsoft）",
                        other
                    ))),
                }
            }
            mpack_launcher::cli::AuthCommand::Status => {
                // keyring 不支持枚举，返回提示
                Protocol::success(json!({
                    "message": "使用 auth login 登录，auth logout --username <name> 登出",
                    "note": "keyring 不支持枚举所有账号，请指定用户名查询",
                }));
                Ok(())
            }
            mpack_launcher::cli::AuthCommand::Logout => {
                // 简化：不指定用户名时无法删除（keyring 不支持枚举）
                Protocol::success(json!({
                    "message": "请使用 keyring 管理器手动删除，或指定用户名调用 auth logout --username",
                }));
                Ok(())
            }
        },
    };

    if let Err(e) = result {
        let exit_code = e.exit_code();
        Protocol::failure(&e);
        tracing::error!("{}", e);
        std::process::exit(exit_code);
    }
    Ok(())
}

/// 执行安装（Vanilla 或加载器）
async fn run_install(
    args: &mpack_launcher::cli::InstallArgs,
) -> Result<serde_json::Value, LauncherError> {
    use mpack_launcher::loader::{LoaderInstaller, LoaderType};
    let mirror = Mirror::from_str(&args.mirror);
    // .mrpack 导入：mc/loader 版本由包内 manifest 决定，--mc 此时必须省略或一致
    if let Some(zip_path) = &args.mrpack {
        let java_registry = JavaRegistry::detect();
        let report = mpack_launcher::mrpack::install_from_mrpack(
            &args.dir,
            zip_path,
            mirror,
            &java_registry,
        )
        .await?;
        return Ok(json!({
            "version_id": report.version_id,
            "pack_name": report.pack_name,
            "pack_version": report.pack_version,
            "mods": report.mods,
            "overrides": report.overrides,
        }));
    }
    let mc = args.mc.as_deref().ok_or_else(|| {
        LauncherError::InvalidArgument(
            "缺 --mc（或改用 --mrpack 从包内 manifest 取版本）".to_string(),
        )
    })?;
    if args.loader == "vanilla" {
        let version_id = mpack_launcher::install::install_vanilla(&args.dir, mc, mirror).await?;
        return Ok(json!({ "version_id": version_id }));
    }
    let loader_type = match args.loader.as_str() {
        "fabric" => LoaderType::Fabric,
        "quilt" => LoaderType::Quilt,
        "forge" => LoaderType::Forge,
        "neoforge" => LoaderType::NeoForge,
        other => {
            return Err(LauncherError::Internal(format!(
                "不支持的加载器: {}",
                other
            )))
        }
    };
    let java_registry = JavaRegistry::detect();
    let installer = LoaderInstaller::new(&args.dir, mirror);
    let loader_ver = if args.loader_version == "latest" {
        None
    } else {
        Some(args.loader_version.as_str())
    };
    let version_id = installer
        .install(mc, loader_type, loader_ver, &java_registry)
        .await?;
    Ok(json!({ "version_id": version_id }))
}

/// 解析内存字符串为 MB（如 "2G" → 2048, "512M" → 512）
fn parse_memory_mb(s: &str) -> Option<u32> {
    let s = s.trim().to_uppercase();
    if let Some(gb) = s.strip_suffix('G') {
        gb.parse::<u32>().ok().map(|v| v * 1024)
    } else if let Some(mb) = s.strip_suffix('M') {
        mb.parse().ok()
    } else {
        s.parse::<u32>().ok()
    }
}

/// 把游戏进程的 stdout/stderr 逐行转成 log 事件（B2 实时输出）
///
/// 两条管道都要读：Minecraft 的主日志走 stdout，很多模组的异常栈走 stderr，
/// 只读一条会漏掉一半现场。两条流汇到同一个 channel，由专门的打印线程串行输出，
/// 避免两个线程同时写 stdout 协议通道把 JSON 行撕开。
fn stream_game_output(game: &mut mpack_launcher::launch::StreamedGame) {
    use std::io::{BufRead, BufReader};
    use std::sync::mpsc;

    let (tx, rx) = mpsc::channel::<(String, String)>();

    let printer = std::thread::spawn(move || {
        for (stream, line) in rx {
            Protocol::log(&stream, &line);
        }
    });

    if let Some(stderr) = game.take_stderr() {
        let tx_err = tx.clone();
        std::thread::spawn(move || {
            for line in BufReader::new(stderr).lines() {
                match line {
                    Ok(l) => {
                        if tx_err.send(("stderr".to_string(), l)).is_err() {
                            break;
                        }
                    }
                    Err(_) => break,
                }
            }
        });
    }

    if let Some(stdout) = game.take_stdout() {
        for line in BufReader::new(stdout).lines() {
            match line {
                Ok(l) => {
                    if tx.send(("stdout".to_string(), l)).is_err() {
                        break;
                    }
                }
                Err(_) => break,
            }
        }
    }

    // 主线程持有的 sender 必须显式释放，否则 rx 不会关闭、打印线程永远不退出。
    drop(tx);
    let _ = printer.join();
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_parse_memory_gb() {
        assert_eq!(parse_memory_mb("2G"), Some(2048));
        assert_eq!(parse_memory_mb("4g"), Some(4096));
    }

    #[test]
    fn test_parse_memory_mb() {
        assert_eq!(parse_memory_mb("512M"), Some(512));
        assert_eq!(parse_memory_mb("4096m"), Some(4096));
    }

    #[test]
    fn test_parse_memory_plain() {
        assert_eq!(parse_memory_mb("2048"), Some(2048));
    }

    #[test]
    fn test_parse_memory_invalid() {
        assert_eq!(parse_memory_mb("abc"), None);
    }
}
