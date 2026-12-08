//! 游戏进程管理：spawn + detach + 等待 + 终止

use std::path::Path;
use std::process::{Child, Command, Stdio};

#[cfg(windows)]
use std::os::windows::process::CommandExt;

use mc_launcher_core::command::builder::LaunchCommand;

use crate::error::LauncherError;
use crate::Result;

/// 运行中的游戏进程
pub struct GameProcess {
    child: Child,
    version_id: String,
}

impl GameProcess {
    /// 启动游戏进程
    pub fn spawn(command: &LaunchCommand, version_id: impl Into<String>) -> Result<Self> {
        let mut cmd = Command::new(&command.executable);
        cmd.args(&command.args)
            .current_dir(&command.working_dir)
            .stdin(Stdio::null());

        // 设置环境变量
        for (key, value) in &command.env {
            cmd.env(key, value);
        }

        let child = cmd
            .spawn()
            .map_err(|e| LauncherError::Internal(format!("启动游戏进程失败: {}", e)))?;

        Ok(Self {
            child,
            version_id: version_id.into(),
        })
    }

    /// 获取进程 ID
    pub fn id(&self) -> u32 {
        self.child.id()
    }

    /// 获取版本 ID
    pub fn version_id(&self) -> &str {
        &self.version_id
    }

    /// 等待进程退出（阻塞）
    pub fn wait(mut self) -> Result<std::process::ExitStatus> {
        let status = self
            .child
            .wait()
            .map_err(|e| LauncherError::Internal(format!("等待进程失败: {}", e)))?;
        Ok(status)
    }

    /// 非阻塞检查进程是否仍在运行
    pub fn try_wait(&mut self) -> Result<Option<std::process::ExitStatus>> {
        let status = self
            .child
            .try_wait()
            .map_err(|e| LauncherError::Internal(format!("检查进程状态失败: {}", e)))?;
        Ok(status)
    }

    /// 终止进程
    pub fn kill(mut self) -> Result<()> {
        self.child
            .kill()
            .map_err(|e| LauncherError::Internal(format!("终止进程失败: {}", e)))?;
        Ok(())
    }
}

/// 以 detach 模式启动游戏（父进程退出后游戏继续运行）
///
/// Windows 上通过 CREATE_NEW_PROCESS_GROUP 实现；
/// Unix 上通过 setsid 实现（需要额外处理，当前使用 std::process 基本 detach）。
pub fn spawn_detached(
    command: &LaunchCommand,
    version_id: impl Into<String>,
    log_file: Option<&Path>,
) -> Result<u32> {
    let mut cmd = Command::new(&command.executable);
    cmd.args(&command.args)
        .current_dir(&command.working_dir)
        .stdin(Stdio::null());

    // detach 后没人接管 stdout/stderr，全丢 null 的话「秒退型失败」就查无实据：
    // 内核回 success+pid，界面上只有一句「启动成功」，日志里连
    // 「找不到主类」这种决定性证据都拿不到（O16 就是这么排掉的）。
    // 给了 --log-file 就把游戏输出追加进去；没给才丢弃。
    if let Some(path) = log_file {
        if let Some(parent) = path.parent() {
            std::fs::create_dir_all(parent)
                .map_err(|e| LauncherError::Internal(format!("创建日志目录失败: {e}")))?;
        }
        let file = std::fs::OpenOptions::new()
            .create(true)
            .append(true)
            .open(path)
            .map_err(|e| LauncherError::Internal(format!("打开游戏日志失败: {e}")))?;
        let err_clone = file
            .try_clone()
            .map_err(|e| LauncherError::Internal(format!("复制日志句柄失败: {e}")))?;
        cmd.stdout(Stdio::from(file)).stderr(Stdio::from(err_clone));
    } else {
        cmd.stdout(Stdio::null()).stderr(Stdio::null());
    }

    for (key, value) in &command.env {
        cmd.env(key, value);
    }

    // Windows: 创建新进程组，实现 detach
    #[cfg(windows)]
    {
        const CREATE_NEW_PROCESS_GROUP: u32 = 0x00000200;
        const DETACHED_PROCESS: u32 = 0x00000008;
        cmd.creation_flags(CREATE_NEW_PROCESS_GROUP | DETACHED_PROCESS);
    }

    let child = cmd
        .spawn()
        .map_err(|e| LauncherError::Internal(format!("启动游戏进程失败: {}", e)))?;

    let pid = child.id();
    // 不等待，直接返回 PID（detach 模式）
    std::mem::forget(child);

    tracing::info!(
        "游戏已 detach 启动，PID={}, version={}, log={:?}",
        pid,
        version_id.into(),
        log_file
    );
    Ok(pid)
}

/// 托管模式下的游戏进程（B2 实时输出）
///
/// 与 `GameProcess` 的区别：stdout/stderr 用管道接管，父进程（内核）逐行读出来
/// 转成 log 事件发走，而不是继承/丢弃。代价是内核必须活到游戏退出 ——
/// 这正是「托管」的语义，所以只在 `--wait` 下使用。
pub struct StreamedGame {
    child: Child,
    version_id: String,
}

impl StreamedGame {
    /// 以管道模式启动游戏进程
    pub fn spawn(command: &LaunchCommand, version_id: impl Into<String>) -> Result<Self> {
        let mut cmd = Command::new(&command.executable);
        cmd.args(&command.args)
            .current_dir(&command.working_dir)
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped());

        for (key, value) in &command.env {
            cmd.env(key, value);
        }

        let child = cmd
            .spawn()
            .map_err(|e| LauncherError::Internal(format!("启动游戏进程失败: {}", e)))?;
        Ok(Self {
            child,
            version_id: version_id.into(),
        })
    }

    /// 获取进程 ID
    pub fn id(&self) -> u32 {
        self.child.id()
    }

    /// Persist proof from the owned child handle before reporting a managed start.
    #[cfg(windows)]
    pub fn record_identity(&mut self, path: &Path) -> Result<()> {
        let result = self.write_identity(path);
        if result.is_err() {
            // A managed game must not be left running when its proof cannot be stored.
            self.child.kill()?;
            self.child.wait()?;
        }
        result.map_err(Into::into)
    }

    #[cfg(windows)]
    fn write_identity(&self, path: &Path) -> std::io::Result<()> {
        use std::os::windows::io::AsRawHandle;
        use windows_sys::Win32::Foundation::FILETIME;
        use windows_sys::Win32::System::Threading::GetProcessTimes;

        let mut started = FILETIME::default();
        let mut exited = FILETIME::default();
        let mut kernel = FILETIME::default();
        let mut user = FILETIME::default();
        let ok = unsafe {
            GetProcessTimes(
                self.child.as_raw_handle() as _,
                &mut started,
                &mut exited,
                &mut kernel,
                &mut user,
            )
        };
        if ok == 0 {
            return Err(std::io::Error::last_os_error());
        }
        let created = (u64::from(started.dwHighDateTime) << 32) | u64::from(started.dwLowDateTime);
        write_session_proof(
            path,
            serde_json::json!({"pid": self.id(), "created": created})
                .to_string()
                .as_bytes(),
        )
    }

    /// 取出 stdout 管道（只能取一次）
    pub fn take_stdout(&mut self) -> Option<std::process::ChildStdout> {
        self.child.stdout.take()
    }

    /// 取出 stderr 管道（只能取一次）
    pub fn take_stderr(&mut self) -> Option<std::process::ChildStderr> {
        self.child.stderr.take()
    }

    /// 等待进程退出（阻塞）
    pub fn wait(mut self) -> Result<std::process::ExitStatus> {
        self.child
            .wait()
            .map_err(|e| LauncherError::Internal(format!("等待进程失败: {}", e)))
    }

    /// 获取版本 ID
    pub fn version_id(&self) -> &str {
        &self.version_id
    }
}

/// Publish complete observer evidence atomically. The caller allocates a fresh
/// path for each session, so no other live writer can own this stage.
pub fn write_session_proof(path: &Path, bytes: &[u8]) -> std::io::Result<()> {
    use std::fs::{self, OpenOptions};
    use std::io::Write;

    let stage = path.with_file_name(format!(
        "{}.stage",
        path.file_name().unwrap_or_default().to_string_lossy()
    ));
    let mut output = OpenOptions::new()
        .write(true)
        .create_new(true)
        .open(&stage)?;
    let result = (|| {
        output.write_all(bytes)?;
        output.sync_all()?;
        drop(output);
        fs::rename(&stage, path)
    })();
    if result.is_err() {
        let _ = fs::remove_file(&stage);
    }
    result
}

/// 检查指定 PID 的进程是否仍在运行
pub fn is_process_running(pid: u32) -> bool {
    #[cfg(windows)]
    {
        let output = Command::new("tasklist")
            .args(["/FI", &format!("PID eq {}", pid), "/NH"])
            .output();
        match output {
            Ok(o) => String::from_utf8_lossy(&o.stdout).contains(&pid.to_string()),
            Err(_) => false,
        }
    }
    #[cfg(unix)]
    {
        // 发送信号 0 检查进程是否存在（不产生真信号）
        unsafe { libc::kill(pid as i32, 0) == 0 }
    }
    #[cfg(not(any(windows, unix)))]
    {
        false
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_is_process_running_invalid_pid() {
        // 一个不可能存在的 PID
        assert!(!is_process_running(99999));
    }
}
