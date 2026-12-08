//! Owned disk operations for downloads. Network producers stay asynchronous;
//! this module owns every blocking file write and its cancellation/reaping.

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU8, Ordering};
use std::sync::mpsc::SyncSender;
use std::sync::{Arc, Mutex, OnceLock, Weak};
use std::thread::JoinHandle;

use tokio::sync::{mpsc, OwnedSemaphorePermit, Semaphore};

use crate::error::LauncherError;
use crate::Result;

const ACTIVE: u8 = 0;
const CANCELLED: u8 = 1;
const COMMITTING: u8 = 2;
const DISK_WORKER_LIMIT: usize = 4;
const CHUNK_QUEUE: usize = 8;

static DISK_SEMAPHORE: OnceLock<Arc<Semaphore>> = OnceLock::new();
static REAPER_TX: OnceLock<SyncSender<ReapJob>> = OnceLock::new();
static REAPER_COUNT: std::sync::atomic::AtomicUsize = std::sync::atomic::AtomicUsize::new(0);
static TARGET_LOCKS: OnceLock<Mutex<std::collections::HashMap<PathBuf, Weak<Semaphore>>>> =
    OnceLock::new();

pub(crate) fn disk_permits() -> Arc<Semaphore> {
    DISK_SEMAPHORE
        .get_or_init(|| Arc::new(Semaphore::new(DISK_WORKER_LIMIT)))
        .clone()
}

#[cfg(test)]
pub(crate) fn active_reapers() -> usize {
    REAPER_COUNT.load(Ordering::SeqCst)
}

fn remove_scratch(path: &Path, purpose: &str) {
    match std::fs::remove_file(path) {
        Ok(()) => {}
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => {}
        Err(error) => tracing::error!(path = %path.display(), %error, purpose, "launcher download scratch cleanup failed; recovery may be required"),
    }
}

pub(crate) async fn target_permit(path: &Path) -> Result<Arc<OwnedSemaphorePermit>> {
    let parent = path.parent().unwrap_or_else(|| Path::new("."));
    tokio::fs::create_dir_all(parent)
        .await
        .map_err(|e| LauncherError::Internal(format!("创建下载目录失败: {e}")))?;
    // Canonicalize the existing parent to merge `.`/`..` and directory-link
    // aliases where the platform resolves them. Reparse/network/case-sensitive
    // Windows aliases remain outside this in-process lock's guarantee.
    let parent = std::fs::canonicalize(parent)
        .map_err(|e| LauncherError::Internal(format!("解析下载目录失败: {e}")))?;
    let name = path
        .file_name()
        .ok_or_else(|| LauncherError::Internal("下载目标没有文件名".into()))?;
    let mut key = parent.join(name);
    #[cfg(windows)]
    {
        key = PathBuf::from(key.to_string_lossy().to_lowercase());
    }
    let table = TARGET_LOCKS.get_or_init(|| Mutex::new(Default::default()));
    let sem = {
        let mut table = table.lock().unwrap_or_else(|e| e.into_inner());
        table.retain(|_, weak| weak.strong_count() > 0);
        if let Some(existing) = table.get(&key).and_then(Weak::upgrade) {
            existing
        } else {
            let created = Arc::new(Semaphore::new(1));
            table.insert(key, Arc::downgrade(&created));
            created
        }
    };
    let permit = sem
        .acquire_owned()
        .await
        .map_err(|_| LauncherError::Internal("target lock closed".into()))?;
    Ok(Arc::new(permit))
}

struct ReapJob {
    join: JoinHandle<Result<()>>,
    partial: PathBuf,
    stage: PathBuf,
    target_permit: Arc<OwnedSemaphorePermit>,
    disk_permit: OwnedSemaphorePermit,
    instance_owner: Option<Arc<dyn Send + Sync>>,
}

fn supervisor() -> &'static SyncSender<ReapJob> {
    REAPER_TX.get_or_init(|| {
        let (tx, rx) = std::sync::mpsc::sync_channel::<ReapJob>(DISK_WORKER_LIMIT);
        std::thread::Builder::new()
            .name("launcher-download-supervisor".into())
            .spawn(move || {
                while let Ok(job) = rx.recv() {
                    if job.join.join().is_err() {
                        tracing::error!(partial = %job.partial.display(), "download writer panicked; supervisor still draining owned paths");
                    }
                    remove_scratch(&job.partial, "reaper partial");
                    remove_scratch(&job.stage, "reaper stage");
                    drop((job.target_permit, job.disk_permit, job.instance_owner));
                    REAPER_COUNT.fetch_sub(1, Ordering::SeqCst);
                }
            })
            .expect("start download operation supervisor");
        tx
    })
}

enum WriteCommand {
    Bytes(Vec<u8>),
    Complete,
    Preserve(PathBuf),
}
enum FinishMode {
    Complete,
    Preserve(PathBuf),
}

/// A verified, unique staging file. Dropping it removes it unless it is
/// synchronously published through `DownloadCommit`.
pub(crate) struct StagedFile {
    pub(crate) path: PathBuf,
    resume_path: PathBuf,
    armed: bool,
}

impl Drop for StagedFile {
    fn drop(&mut self) {
        if self.armed {
            remove_scratch(&self.path, "verified stage drop");
        }
    }
}

pub(crate) struct DownloadCommit {
    state: Arc<AtomicU8>,
    _target: Arc<OwnedSemaphorePermit>,
    _instance_owner: Option<Arc<dyn Send + Sync>>,
}

impl DownloadCommit {
    pub(crate) fn new(
        target: Arc<OwnedSemaphorePermit>,
        instance_owner: Option<Arc<dyn Send + Sync>>,
    ) -> Self {
        Self {
            state: Arc::new(AtomicU8::new(ACTIVE)),
            _target: target,
            _instance_owner: instance_owner,
        }
    }

    /// The compare_exchange is the cancel/commit linearization point. If cancel
    /// wins, no authoritative rename occurs. If this CAS wins, the verified
    /// cache file may be retained even if the caller is dropped immediately.
    pub(crate) fn publish(&self, mut staged: StagedFile, destination: &Path) -> Result<()> {
        self.state
            .compare_exchange(ACTIVE, COMMITTING, Ordering::AcqRel, Ordering::Acquire)
            .map_err(|_| LauncherError::Internal("下载在提交前已取消".into()))?;
        std::fs::rename(&staged.path, destination)
            .map_err(|e| LauncherError::Internal(format!("校验后发布下载文件失败: {e}")))?;
        staged.armed = false;
        remove_scratch(&staged.resume_path, "published resume partial");
        Ok(())
    }
}

impl Drop for DownloadCommit {
    fn drop(&mut self) {
        let _ = self
            .state
            .compare_exchange(ACTIVE, CANCELLED, Ordering::AcqRel, Ordering::Acquire);
    }
}

pub(crate) struct DiskWriter {
    tx: Option<mpsc::Sender<WriteCommand>>,
    join: Option<JoinHandle<Result<()>>>,
    partial: PathBuf,
    stage: PathBuf,
    resume_path: PathBuf,
    target_permit: Option<Arc<OwnedSemaphorePermit>>,
    disk_permit: Option<OwnedSemaphorePermit>,
    instance_owner: Option<Arc<dyn Send + Sync>>,
    cancel: Arc<AtomicU8>,
}

impl DiskWriter {
    pub(crate) fn start(
        stage: PathBuf,
        resume_path: PathBuf,
        append: bool,
        size: Option<u64>,
        sha1: Option<String>,
        target_permit: Arc<OwnedSemaphorePermit>,
        disk_permit: OwnedSemaphorePermit,
        instance_owner: Option<Arc<dyn Send + Sync>>,
        #[cfg(test)] hook: Option<Arc<dyn Fn() + Send + Sync>>,
    ) -> Self {
        let token = uuid::Uuid::new_v4().simple().to_string();
        let partial = stage.with_extension(format!("partial.{token}"));
        let job_partial = partial.clone();
        let job_stage = stage.clone();
        let resume_for_worker = resume_path.clone();
        let cancel = Arc::new(AtomicU8::new(ACTIVE));
        let worker_cancel = cancel.clone();
        let (tx, mut rx) = mpsc::channel::<WriteCommand>(CHUNK_QUEUE);
        let join = std::thread::Builder::new()
            .name(format!("launcher-download-{token}"))
            .spawn(move || {
                use std::io::Write;
                let mut cleanup = StageCleanup {
                    partial: job_partial.clone(),
                    stage: job_stage.clone(),
                    armed: true,
                };
                if append && resume_for_worker.is_file() {
                    std::fs::copy(&resume_for_worker, &job_partial)
                        .map_err(|e| LauncherError::Internal(format!("复制断点分片失败: {e}")))?;
                }
                let mut file = if append && job_partial.is_file() {
                    std::fs::OpenOptions::new().append(true).open(&job_partial)
                } else {
                    std::fs::File::create(&job_partial)
                }
                .map_err(|e| LauncherError::Internal(format!("open download partial: {e}")))?;
                let mode = loop {
                    match rx.blocking_recv() {
                        Some(WriteCommand::Bytes(bytes)) => {
                            if worker_cancel.load(Ordering::Acquire) == CANCELLED {
                                return Err(LauncherError::Internal("download cancelled".into()));
                            }
                            #[cfg(test)]
                            if let Some(hook) = &hook {
                                hook();
                            }
                            file.write_all(&bytes).map_err(|e| {
                                LauncherError::Internal(format!("write download partial: {e}"))
                            })?;
                        }
                        Some(WriteCommand::Complete) => break FinishMode::Complete,
                        Some(WriteCommand::Preserve(path)) => break FinishMode::Preserve(path),
                        None => return Err(LauncherError::Internal("download cancelled".into())),
                    }
                };
                file.flush()
                    .map_err(|e| LauncherError::Internal(format!("flush download partial: {e}")))?;
                file.sync_all()
                    .map_err(|e| LauncherError::Internal(format!("sync download partial: {e}")))?;
                drop(file);
                match mode {
                    FinishMode::Complete => {
                        let actual_size = std::fs::metadata(&job_partial)
                            .map_err(|e| {
                                LauncherError::Internal(format!("stat download partial: {e}"))
                            })?
                            .len();
                        if let Some(expected) = size {
                            if actual_size != expected {
                                return Err(LauncherError::DownloadFailed {
                                    url: resume_for_worker.display().to_string(),
                                    message: format!(
                                        "文件长度不匹配: expected={expected}, actual={actual_size}"
                                    ),
                                });
                            }
                        }
                        if let Some(expected) = sha1 {
                            let actual =
                                crate::download::item::sha1_file(&job_partial).map_err(|e| {
                                    LauncherError::Internal(format!("SHA1 计算失败: {e}"))
                                })?;
                            if actual != expected {
                                return Err(LauncherError::ChecksumMismatch {
                                    file: job_partial.to_string_lossy().to_string(),
                                    expected,
                                    actual,
                                });
                            }
                        }
                        std::fs::rename(&job_partial, &job_stage).map_err(|e| {
                            LauncherError::Internal(format!("发布verified stage失败: {e}"))
                        })?;
                        cleanup.armed = false;
                        Ok(())
                    }
                    FinishMode::Preserve(path) => {
                        std::fs::rename(&job_partial, &path).map_err(|e| {
                            LauncherError::Internal(format!("保存断点分片失败: {e}"))
                        })?;
                        cleanup.armed = false;
                        Ok(())
                    }
                }
            })
            .expect("spawn owned download writer");
        Self {
            tx: Some(tx),
            join: Some(join),
            partial,
            stage,
            resume_path,
            target_permit: Some(target_permit),
            disk_permit: Some(disk_permit),
            instance_owner,
            cancel,
        }
    }

    pub(crate) async fn write(&self, bytes: Vec<u8>) -> Result<()> {
        self.tx
            .as_ref()
            .expect("writer active")
            .send(WriteCommand::Bytes(bytes))
            .await
            .map_err(|_| LauncherError::Internal("download writer stopped".into()))
    }

    pub(crate) async fn complete(self) -> Result<StagedFile> {
        let mut this = self;
        let path = this.stage.clone();
        let resume_path = this.resume_path.clone();
        this.tx
            .as_ref()
            .expect("writer active")
            .send(WriteCommand::Complete)
            .await
            .map_err(|_| LauncherError::Internal("download writer stopped before finish".into()))?;
        this.tx.take();
        tokio::task::spawn_blocking(move || {
            let join = this.join.take().expect("writer join exists");
            let result = join
                .join()
                .map_err(|_| LauncherError::Internal("download writer panicked".into()))?;
            result?;
            let staged = StagedFile {
                path,
                resume_path,
                armed: true,
            };
            drop(this);
            Ok(staged)
        })
        .await
        .map_err(|e| LauncherError::Internal(format!("download writer join task failed: {e}")))?
    }

    pub(crate) async fn preserve(self) -> Result<()> {
        self.tx
            .as_ref()
            .expect("writer active")
            .send(WriteCommand::Preserve(self.resume_path.clone()))
            .await
            .map_err(|_| {
                LauncherError::Internal("download writer stopped before preserve".into())
            })?;
        self.wait().await
    }

    async fn wait(mut self) -> Result<()> {
        self.tx.take();
        // Move the entire lease into the blocking join task. If this future is
        // cancelled, the blocking task still owns every guard until join.
        tokio::task::spawn_blocking(move || {
            let join = self.join.take().expect("writer join exists");
            let result = join
                .join()
                .map_err(|_| LauncherError::Internal("download writer panicked".into()))?;
            drop(self);
            result
        })
        .await
        .map_err(|e| LauncherError::Internal(format!("download writer join task failed: {e}")))?
    }
}

struct StageCleanup {
    partial: PathBuf,
    stage: PathBuf,
    armed: bool,
}
impl Drop for StageCleanup {
    fn drop(&mut self) {
        if self.armed {
            remove_scratch(&self.partial, "writer partial");
            remove_scratch(&self.stage, "writer stage");
        }
    }
}

impl Drop for DiskWriter {
    fn drop(&mut self) {
        self.cancel.store(CANCELLED, Ordering::Release);
        self.tx.take();
        if let Some(join) = self.join.take() {
            REAPER_COUNT.fetch_add(1, Ordering::SeqCst);
            let job = ReapJob {
                join,
                partial: self.partial.clone(),
                stage: self.stage.clone(),
                target_permit: self.target_permit.take().expect("target permit"),
                disk_permit: self.disk_permit.take().expect("disk permit"),
                instance_owner: self.instance_owner.take(),
            };
            supervisor().send(job).expect("download supervisor stopped");
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::mpsc as std_mpsc;
    use std::time::Duration;

    #[tokio::test]
    async fn cancel_blocked_write_keeps_target_lock_until_drain_and_removes_unique_stage() {
        let dir = crate::test_temp_dir("owned-disk-cancel").expect("temp directory");
        let target = dir.join("target.bin");
        let stage = dir.join("verified.op-1");
        let resume = dir.join("target.partial.test");
        let target_lock = target_permit(&target).await.unwrap();
        let disk_permit = disk_permits().acquire_owned().await.unwrap();
        let (entered_tx, entered_rx) = std_mpsc::channel();
        let (release_tx, release_rx) = std_mpsc::channel();
        let release_rx = Mutex::new(release_rx);
        let hook = Arc::new(move || {
            let _ = entered_tx.send(());
            let _ = release_rx.lock().unwrap().recv();
        });
        let writer = DiskWriter::start(
            stage.clone(),
            resume,
            false,
            Some(4),
            None,
            target_lock,
            disk_permit,
            None,
            Some(hook),
        );
        writer.write(b"data".to_vec()).await.unwrap();
        entered_rx
            .recv_timeout(Duration::from_secs(2))
            .expect("blocked write entered");
        drop(writer);
        assert!(active_reapers() > 0);
        assert!(
            tokio::time::timeout(Duration::from_millis(40), target_permit(&target))
                .await
                .is_err(),
            "new target operation entered before old writer drain"
        );
        release_tx.send(()).unwrap();
        tokio::time::timeout(Duration::from_secs(2), async {
            while active_reapers() != 0 {
                tokio::time::sleep(Duration::from_millis(5)).await;
            }
        })
        .await
        .expect("reaper completed");
        assert!(!target.exists());
        assert!(!stage.exists());
        let next_target_permit = target_permit(&target).await.unwrap();
        let next_disk_permit = disk_permits().acquire_owned().await.unwrap();
        let next = DiskWriter::start(
            stage.clone(),
            dir.join("target.partial.test"),
            false,
            Some(3),
            None,
            next_target_permit.clone(),
            next_disk_permit,
            None,
            Some(Arc::new(|| {})),
        );
        next.write(b"new".to_vec()).await.unwrap();
        let staged = next.complete().await.unwrap();
        let commit = DownloadCommit::new(next_target_permit, None);
        commit.publish(staged, &target).unwrap();
        assert_eq!(
            std::fs::read(&target).unwrap(),
            b"new",
            "old writer must not alter a newer operation's target"
        );
        let _ = std::fs::remove_dir_all(dir);
    }
}
