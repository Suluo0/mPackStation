use std::io::{self, BufRead, BufReader, Read};
use std::process::{Child, Command, ExitStatus};
use std::time::{Duration, Instant};

const MAX_OUTPUT_LINE_BYTES: usize = 32 * 1024;

/// Drain a child's output without allocating based on the length of its lines.
pub fn bounded_lines(reader: impl Read, mut consume: impl FnMut(String)) -> io::Result<()> {
    let mut reader = BufReader::new(reader);
    let mut line = Vec::new();
    let mut truncated = false;
    loop {
        let buffer = reader.fill_buf()?;
        if buffer.is_empty() {
            if !line.is_empty() {
                emit_line(&line, truncated, &mut consume);
            }
            return Ok(());
        }
        let newline = buffer.iter().position(|byte| *byte == b'\n');
        let end = newline.unwrap_or(buffer.len());
        let keep = end.min(MAX_OUTPUT_LINE_BYTES - line.len());
        line.extend_from_slice(&buffer[..keep]);
        truncated |= keep < end;
        let consumed = end + usize::from(newline.is_some());
        reader.consume(consumed);
        if newline.is_some() {
            emit_line(&line, truncated, &mut consume);
            line.clear();
            truncated = false;
        }
    }
}

fn emit_line(bytes: &[u8], truncated: bool, consume: &mut impl FnMut(String)) {
    let bytes = bytes.strip_suffix(b"\r").unwrap_or(bytes);
    let mut line = String::from_utf8_lossy(bytes).into_owned();
    if truncated {
        line.push_str(" [output line truncated]");
    }
    consume(line);
}

pub(crate) struct OwnedChild {
    pub child: Child,
    reaped: bool,
    #[cfg(windows)]
    _job: win::Job,
}

impl OwnedChild {
    pub(crate) fn spawn(command: &mut Command) -> io::Result<Self> {
        #[cfg(windows)]
        {
            let (child, job) = win::Job::spawn(command)?;
            Ok(Self {
                child,
                reaped: false,
                _job: job,
            })
        }
        #[cfg(unix)]
        {
            use std::os::unix::process::CommandExt;
            let child = command.process_group(0).spawn()?;
            Ok(Self {
                child,
                reaped: false,
            })
        }
    }

    /// Close all owned descendant outputs before returning. Only use for
    /// process trees whose entire lifetime belongs to the current operation.
    pub(crate) fn wait(mut self, timeout: Duration) -> io::Result<ExitStatus> {
        let deadline = Instant::now() + timeout;
        loop {
            if self.exited()? {
                self.terminate_tree()?;
                return self.reap();
            }
            if Instant::now() >= deadline {
                self.terminate_tree()?;
                self.reap()?;
                return Err(io::Error::new(
                    io::ErrorKind::TimedOut,
                    "child process deadline exceeded",
                ));
            }
            std::thread::sleep(Duration::from_millis(25));
        }
    }

    fn reap(&mut self) -> io::Result<ExitStatus> {
        let status = self.child.wait()?;
        self.reaped = true;
        Ok(status)
    }

    fn exited(&mut self) -> io::Result<bool> {
        #[cfg(windows)]
        {
            Ok(self.child.try_wait()?.is_some())
        }
        #[cfg(unix)]
        {
            // Observe exit without releasing the PID/PGID. Terminating the
            // group after reaping could signal a reused group ID.
            let mut evidence = unsafe { std::mem::zeroed::<libc::siginfo_t>() };
            let result = unsafe {
                libc::waitid(
                    libc::P_PID,
                    self.child.id() as libc::id_t,
                    &mut evidence,
                    libc::WEXITED | libc::WNOHANG | libc::WNOWAIT,
                )
            };
            if result == -1 {
                let error = io::Error::last_os_error();
                if error.kind() == io::ErrorKind::Interrupted {
                    return Ok(false);
                }
                return Err(error);
            }
            Ok(evidence.si_signo != 0)
        }
    }

    fn terminate_tree(&self) -> io::Result<()> {
        #[cfg(windows)]
        {
            self._job.terminate()
        }
        #[cfg(unix)]
        {
            let result = unsafe { libc::kill(-(self.child.id() as libc::pid_t), libc::SIGKILL) };
            if result == -1 {
                let error = io::Error::last_os_error();
                if error.raw_os_error() != Some(libc::ESRCH) {
                    return Err(error);
                }
            }
            Ok(())
        }
    }
}

impl Drop for OwnedChild {
    fn drop(&mut self) {
        if !self.reaped {
            let _ = self.terminate_tree();
            let _ = self.reap();
        }
    }
}

#[cfg(windows)]
mod win {
    use super::*;
    use std::os::windows::io::AsRawHandle;
    use std::os::windows::process::CommandExt;
    use std::ptr::null;
    use windows_sys::Win32::Foundation::{
        CloseHandle, ERROR_NO_MORE_FILES, HANDLE, INVALID_HANDLE_VALUE,
    };
    use windows_sys::Win32::System::Diagnostics::ToolHelp::{
        CreateToolhelp32Snapshot, Thread32First, Thread32Next, TH32CS_SNAPTHREAD, THREADENTRY32,
    };
    use windows_sys::Win32::System::JobObjects::{
        AssignProcessToJobObject, CreateJobObjectW, JobObjectExtendedLimitInformation,
        SetInformationJobObject, TerminateJobObject, JOBOBJECT_EXTENDED_LIMIT_INFORMATION,
        JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
    };
    use windows_sys::Win32::System::Threading::{
        OpenThread, ResumeThread, CREATE_NO_WINDOW, CREATE_SUSPENDED, THREAD_SUSPEND_RESUME,
    };

    struct Handle(HANDLE);
    impl Drop for Handle {
        fn drop(&mut self) {
            unsafe {
                CloseHandle(self.0);
            }
        }
    }

    pub(super) struct Job(Handle);

    impl Job {
        pub(super) fn spawn(command: &mut Command) -> io::Result<(Child, Self)> {
            let raw = unsafe { CreateJobObjectW(null(), null()) };
            if raw.is_null() {
                return Err(io::Error::last_os_error());
            }
            let job = Job(Handle(raw));
            let mut limits = JOBOBJECT_EXTENDED_LIMIT_INFORMATION::default();
            limits.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
            let assigned = unsafe {
                SetInformationJobObject(
                    job.0 .0,
                    JobObjectExtendedLimitInformation,
                    (&limits as *const JOBOBJECT_EXTENDED_LIMIT_INFORMATION).cast(),
                    std::mem::size_of_val(&limits) as u32,
                )
            };
            if assigned == 0 {
                return Err(io::Error::last_os_error());
            }
            let mut child = command
                .creation_flags(CREATE_SUSPENDED | CREATE_NO_WINDOW)
                .spawn()?;
            let safe_start = (|| {
                if unsafe { AssignProcessToJobObject(job.0 .0, child.as_raw_handle() as _) } == 0 {
                    return Err(io::Error::last_os_error());
                }
                let thread = initial_thread(child.id())?;
                if unsafe { ResumeThread(thread.0) } != 1 {
                    return Err(io::Error::other("could not resume the owned child"));
                }
                Ok(())
            })();
            if let Err(error) = safe_start {
                let _ = job.terminate();
                let _ = child.kill();
                let _ = child.wait();
                return Err(error);
            }
            Ok((child, job))
        }

        pub(super) fn terminate(&self) -> io::Result<()> {
            if unsafe { TerminateJobObject(self.0 .0, 1) } == 0 {
                return Err(io::Error::last_os_error());
            }
            Ok(())
        }
    }

    fn initial_thread(pid: u32) -> io::Result<Handle> {
        let raw = unsafe { CreateToolhelp32Snapshot(TH32CS_SNAPTHREAD, 0) };
        if raw == INVALID_HANDLE_VALUE {
            return Err(io::Error::last_os_error());
        }
        let snapshot = Handle(raw);
        let mut entry = THREADENTRY32 {
            dwSize: std::mem::size_of::<THREADENTRY32>() as u32,
            ..Default::default()
        };
        if unsafe { Thread32First(snapshot.0, &mut entry) } == 0 {
            return Err(io::Error::last_os_error());
        }
        let mut id = None;
        loop {
            if entry.th32OwnerProcessID == pid && id.replace(entry.th32ThreadID).is_some() {
                return Err(io::Error::other("owned child has multiple initial threads"));
            }
            if unsafe { Thread32Next(snapshot.0, &mut entry) } == 0 {
                let error = io::Error::last_os_error();
                if error.raw_os_error() != Some(ERROR_NO_MORE_FILES as i32) {
                    return Err(error);
                }
                break;
            }
        }
        let id = id.ok_or_else(|| io::Error::other("owned child has no initial thread"))?;
        let thread = unsafe { OpenThread(THREAD_SUSPEND_RESUME, 0, id) };
        if thread.is_null() {
            return Err(io::Error::last_os_error());
        }
        Ok(Handle(thread))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bounded_lines_drains_long_and_non_utf8_output() {
        let mut bytes = vec![b'x'; MAX_OUTPUT_LINE_BYTES * 3];
        bytes.extend_from_slice(b"\nnext\xff line\nend");
        let mut lines = Vec::new();
        bounded_lines(bytes.as_slice(), |line| lines.push(line)).unwrap();
        assert!(lines[0].ends_with("[output line truncated]"));
        assert!(lines[0].len() < MAX_OUTPUT_LINE_BYTES + 50);
        assert_eq!(lines[1], "next\u{fffd} line");
        assert_eq!(lines[2], "end");
    }

    #[test]
    fn owned_child_sleeps_for_test() {
        if std::env::var_os("MPACK_OWNED_CHILD_TEST").is_some() {
            std::thread::sleep(Duration::from_secs(5));
        }
    }

    #[test]
    fn owned_child_launches_descendant_fixture() {
        let Some(mode) = std::env::var_os("MPACK_OWNED_TREE_ROLE") else {
            return;
        };
        let root = std::path::PathBuf::from(std::env::var_os("MPACK_OWNED_TREE_FIXTURE").unwrap());
        if mode == "leaf" {
            std::fs::write(root.join("ready"), []).unwrap();
            std::thread::sleep(Duration::from_millis(600));
            std::fs::write(root.join("survived"), []).unwrap();
        } else {
            let _leaf = Command::new(std::env::current_exe().unwrap())
                .args([
                    "--exact",
                    "process_output::tests::owned_child_launches_descendant_fixture",
                ])
                .env("MPACK_OWNED_TREE_ROLE", "leaf")
                .spawn()
                .unwrap();
            std::thread::sleep(Duration::from_secs(3));
        }
    }

    #[test]
    fn child_deadline_ends_an_immediately_spawned_descendant() {
        let root = crate::test_temp_dir("owned-process-tree").unwrap();
        let mut command = Command::new(std::env::current_exe().unwrap());
        command
            .args([
                "--exact",
                "process_output::tests::owned_child_launches_descendant_fixture",
            ])
            .env("MPACK_OWNED_TREE_ROLE", "parent")
            .env("MPACK_OWNED_TREE_FIXTURE", &root)
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null());
        let child = OwnedChild::spawn(&mut command).unwrap();
        let started = Instant::now() + Duration::from_secs(2);
        while !root.join("ready").exists() && Instant::now() < started {
            std::thread::sleep(Duration::from_millis(10));
        }
        assert!(
            root.join("ready").is_file(),
            "owned child spawned its descendant"
        );
        assert_eq!(
            child.wait(Duration::from_millis(50)).unwrap_err().kind(),
            io::ErrorKind::TimedOut
        );
        std::thread::sleep(Duration::from_millis(650));
        assert!(!root.join("survived").exists());
        std::fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn owned_child_exit_preserves_the_actual_status() {
        let mut command = Command::new(std::env::current_exe().unwrap());
        command
            .args([
                "--exact",
                "process_output::tests::owned_child_sleeps_for_test",
            ])
            .env_remove("MPACK_OWNED_CHILD_TEST")
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null());
        let child = OwnedChild::spawn(&mut command).unwrap();
        assert!(child.wait(Duration::from_secs(3)).unwrap().success());
    }

    #[test]
    fn owned_child_deadline_kills_and_reaps_fixture() {
        let mut command = Command::new(std::env::current_exe().unwrap());
        command
            .args([
                "--exact",
                "process_output::tests::owned_child_sleeps_for_test",
            ])
            .env("MPACK_OWNED_CHILD_TEST", "1")
            .stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null());
        let child = OwnedChild::spawn(&mut command).unwrap();
        let error = child.wait(Duration::from_millis(100)).unwrap_err();
        assert_eq!(error.kind(), io::ErrorKind::TimedOut);
    }
}
