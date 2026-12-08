mod ai_debug;

use clap::Parser;
use mpack_launcher::auth::{
    delete_account, load_account, save_account, OfflineAccount, StoredAccount,
};
use mpack_launcher::cli::{Cli, Command};
use mpack_launcher::download::Mirror;
use mpack_launcher::error::LauncherError;
use mpack_launcher::java::{download_java, JavaRegistry};
use mpack_launcher::launch::JvmTuning;
use mpack_launcher::protocol::Protocol;
use serde_json::json;

#[tokio::main]
async fn main() -> Result<(), LauncherError> {
    let cli = match Cli::try_parse() {
        Ok(cli) => cli,
        Err(error)
            if matches!(
                error.kind(),
                clap::error::ErrorKind::DisplayHelp | clap::error::ErrorKind::DisplayVersion
            ) =>
        {
            let _ = error.print();
            return Ok(());
        }
        Err(error) => fail(LauncherError::InvalidArgument(error.to_string())),
    };

    // 初始化日志（stderr，与 stdout 协议分离）
    tracing_subscriber::fmt()
        .with_writer(std::io::stderr)
        .with_env_filter(format!("mpack_launcher={}", cli.log_level.to_lowercase()))
        .init();

    if let Err(error) = execute(cli.command).await {
        fail(error);
    }
    Ok(())
}

async fn execute(command: Command) -> Result<(), LauncherError> {
    match command {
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
            let instance_lock = mpack_launcher::install::lock_ready_instance(&args.dir)?;
            let username = args.username.unwrap_or_else(|| "Player".to_string());
            let detach = !args.wait;
            let identity = std::env::var_os("MPACK_LAUNCH_IDENTITY").map(std::path::PathBuf::from);
            // `--xms` / `--jvm-args` 在 cli.rs 里一直声明着，但这里此前只读了 `--xmx`，
            // 另两个被 clap 解析后静默丢弃 —— 于是「固定堆」和「GC 调优」在内核侧根本
            // 无法生效（见记录文档 G-014）。现在三个都消费掉。
            let mut tuning = JvmTuning {
                max_memory_mb: memory_arg("--xmx", args.xmx.as_deref())?,
                min_memory_mb: memory_arg("--xms", args.xms.as_deref())?,
                extra_jvm_args: args.jvm_args.clone(),
            };

            if args.account_type != "offline" {
                Err(LauncherError::InvalidArgument(format!(
                    "当前启动路径只支持 offline 账号，不支持 {}",
                    args.account_type
                )))
            } else {
                let debug_session = if args.ai_debug {
                    let session = ai_debug::DebugSession::prepare(&args.dir, &args.version)?;
                    tuning.extra_jvm_args.push(session.jvm_option());
                    Some(session)
                } else {
                    None
                };
                match mpack_launcher::install::launch_game_with_args(
                    &args.dir,
                    &args.version,
                    &username,
                    args.java,
                    tuning,
                    detach,
                    args.log_file,
                    &args.game_args,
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
                            game.record_identity(path)?;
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
                        drop(instance_lock);
                        let code = match status {
                            Ok(status) => status.code().unwrap_or(-1),
                            Err(error) => {
                                tracing::warn!(%error, "Could not observe the managed game exit");
                                // A started event has already been delivered.
                                // EOF without exit lets the observer mark it as lost.
                                return Ok(());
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
                        let account = OfflineAccount::new(checked_username(&username)?);
                        Protocol::success(json!({
                            "provider": "offline",
                            "username": account.username,
                            "uuid": account.uuid,
                            "stored": false,
                        }));
                        Ok(())
                    }
                    "microsoft" => {
                        mpack_launcher::auth::store::ensure_credential_store_supported()?;
                        mpack_launcher::auth::microsoft::ensure_device_auth_configured()?;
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
            mpack_launcher::cli::AuthCommand::Status { username, provider } => {
                let username = checked_username(&username)?;
                let stored = match provider.as_str() {
                    "offline" => false,
                    "microsoft" => load_account(username)?.is_some(),
                    _ => {
                        return Err(LauncherError::InvalidArgument(
                            "Unsupported account type".into(),
                        ))
                    }
                };
                Protocol::success(
                    json!({ "provider": provider, "username": username, "stored": stored }),
                );
                Ok(())
            }
            mpack_launcher::cli::AuthCommand::Logout { username, provider } => {
                let username = checked_username(&username)?;
                let removed = match provider.as_str() {
                    "offline" => false,
                    "microsoft" => delete_account(username)?,
                    _ => {
                        return Err(LauncherError::InvalidArgument(
                            "Unsupported account type".into(),
                        ))
                    }
                };
                Protocol::success(
                    json!({ "provider": provider, "username": username, "removed": removed }),
                );
                Ok(())
            }
        },
    }
}

fn checked_username(value: &str) -> Result<&str, LauncherError> {
    let username = value.trim();
    if username.is_empty() || username.chars().any(char::is_control) {
        return Err(LauncherError::InvalidArgument("请输入有效的玩家名".into()));
    }
    Ok(username)
}

fn fail(error: LauncherError) -> ! {
    Protocol::failure(&error);
    tracing::error!("{error}");
    std::process::exit(error.exit_code());
}

/// 执行安装（Vanilla 或加载器）
async fn run_install(
    args: &mpack_launcher::cli::InstallArgs,
) -> Result<serde_json::Value, LauncherError> {
    use mpack_launcher::loader::{LoaderInstaller, LoaderType};
    let mirror = Mirror::from_str(&args.mirror);
    // .mrpack 导入：mc/loader 版本由包内 manifest 决定，--mc 此时必须省略或一致
    if let Some(zip_path) = &args.mrpack {
        let java_registry = JavaRegistry::for_path(args.java.as_deref())?;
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
        if args.java.is_some() {
            let java = JavaRegistry::for_path(args.java.as_deref())?;
            java.select(&mpack_launcher::install::installed_java_requirement(
                &args.dir,
                &version_id,
            )?)?;
        }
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
    let java_registry = JavaRegistry::for_path(args.java.as_deref())?;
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

fn memory_arg(flag: &str, value: Option<&str>) -> Result<Option<u32>, LauncherError> {
    value
        .map(|value| {
            parse_memory_mb(value)
                .filter(|size| *size > 0)
                .ok_or_else(|| {
                    LauncherError::InvalidArgument(format!("Invalid {flag} memory size"))
                })
        })
        .transpose()
}

/// 解析内存字符串为 MB（如 "2G" → 2048, "512M" → 512）
fn parse_memory_mb(s: &str) -> Option<u32> {
    let s = s.trim().to_uppercase();
    if let Some(gb) = s.strip_suffix('G') {
        gb.parse::<u32>().ok().and_then(|v| v.checked_mul(1024))
    } else if let Some(mb) = s.strip_suffix('M') {
        mb.parse().ok()
    } else {
        s.parse::<u32>().ok()
    }
}

/// 把游戏进程的 stdout/stderr 逐行转成 log 事件（B2 实时输出）
///
/// 分别读取 stdout 与 stderr，限制每行内存。Protocol 自身串行写出完整 JSON 行。
fn stream_game_output(game: &mut mpack_launcher::launch::StreamedGame) {
    use mpack_launcher::process_output::bounded_lines;

    let stderr = game.take_stderr().map(|stderr| {
        std::thread::spawn(move || {
            let _ = bounded_lines(stderr, |line| Protocol::log("stderr", &line));
        })
    });
    if let Some(stdout) = game.take_stdout() {
        let _ = bounded_lines(stdout, |line| Protocol::log("stdout", &line));
    }
    if let Some(stderr) = stderr {
        let _ = stderr.join();
    }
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
