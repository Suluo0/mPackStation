use crate::error::LauncherError;
use crate::lock::{DirectoryLock, InstallContext};
use crate::mrpack::{archive::checked_target, safe_join_relative};
use crate::Result;
use serde::{de::DeserializeOwned, Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::fs::{self, File, OpenOptions};
use std::io::{self, Read, Write};
use std::path::{Path, PathBuf};
use uuid::Uuid;

const WORK: &str = ".mpack-install";
const STAGE: &str = "stage";
const BACKUP: &str = "backup";
const INPUT: &str = "source";
const LOADER_SELECTION: &str = "loader-version.json";
const PENDING: &str = "pending.json";
const COMPLETE: &str = "complete.json";
const MAX_JOURNAL: u64 = 64 << 20;
const MAX_FILES: usize = 200_000;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
struct Fingerprint {
    size: u64,
    sha256: [u8; 32],
}

#[derive(Serialize, Deserialize)]
struct FileChange {
    path: String,
    before: Option<Fingerprint>,
    after: Fingerprint,
}

#[derive(Serialize, Deserialize)]
struct Journal {
    id: String,
    input: String,
    receipt: serde_json::Value,
    files: Vec<FileChange>,
}

pub(crate) struct InstallTransaction {
    root: PathBuf,
    work: PathBuf,
    input: String,
    pub(crate) context: InstallContext,
    source_snapshot: Option<PathBuf>,
}

impl InstallTransaction {
    pub(crate) fn begin(root: &Path, input: String) -> Result<Self> {
        let (context, root, work) = prepare(root)?;
        Self::initialize(context, root, work, input, None)
    }

    pub(crate) fn begin_file(root: &Path, source: &Path, settings: &[&str]) -> Result<Self> {
        let (context, root, work) = prepare(root)?;
        let snapshot = work.join(format!("source-{}.mrpack", Uuid::new_v4()));
        let mut output = OpenOptions::new()
            .create_new(true)
            .write(true)
            .open(&snapshot)?;
        let result = (|| -> Result<String> {
            let file = open_regular(source)?;
            let size = file.metadata()?.len();
            if size == 0 || size > 8 << 30 {
                return Err(LauncherError::InvalidArgument(
                    "Invalid mrpack file size".into(),
                ));
            }
            let mut hasher = Sha256::new();
            let actual = copy_and_hash(&mut file.take(size + 1), &mut output, &mut hasher)?;
            if actual != size {
                return Err(LauncherError::InvalidArgument(
                    "mrpack changed during staging".into(),
                ));
            }
            output.sync_all()?;
            let digest = hex_digest(hasher);
            let mut parts = settings.to_vec();
            parts.push(&digest);
            Ok(source_identity(&parts))
        })();
        drop(output);
        match result {
            Ok(input) => match Self::initialize(context, root, work, input, Some(snapshot.clone()))
            {
                Ok(transaction) => Ok(transaction),
                Err(error) => {
                    let _ = remove_file(&snapshot);
                    Err(error)
                }
            },
            Err(error) => {
                let _ = remove_file(&snapshot);
                Err(error)
            }
        }
    }

    fn initialize(
        context: InstallContext,
        root: PathBuf,
        work: PathBuf,
        input: String,
        source_snapshot: Option<PathBuf>,
    ) -> Result<Self> {
        let old_input = read_marker::<String>(&work.join(INPUT))?;
        if old_input.as_ref() != Some(&input) {
            clear_stage(&work)?;
            write_marker(&work, INPUT, &input)?;
        }
        let stage = checked_target(&work, Path::new(STAGE), true)?;
        fs::create_dir_all(stage)?;

        Ok(Self {
            root,
            work,
            input,
            context,
            source_snapshot,
        })
    }

    pub(crate) fn source(&self) -> Option<&Path> {
        self.source_snapshot.as_deref()
    }

    pub(crate) fn stage(&self) -> PathBuf {
        // Java installers receive an ordinary Windows path. The journal's
        // own file operations retain the extended canonical paths.
        crate::platform::strip_verbatim_prefix(&self.work.join(STAGE))
    }

    pub(crate) fn loader_version(&self) -> Result<Option<String>> {
        read_marker(&self.work.join(LOADER_SELECTION))
    }

    pub(crate) fn pin_loader_version(&self, value: &str) -> Result<()> {
        write_marker(&self.work, LOADER_SELECTION, &value)
    }

    pub(crate) fn completed<T: DeserializeOwned>(&self) -> Result<Option<T>> {
        let Some(journal) = read_marker::<Journal>(&self.work.join(COMPLETE))? else {
            return Ok(None);
        };
        if journal.input != self.input {
            return Ok(None);
        }
        for file in &journal.files {
            let path = target(&self.root, &file.path)?;
            if fingerprint(&path)?.as_ref() != Some(&file.after) {
                return Ok(None);
            }
        }
        serde_json::from_value(journal.receipt)
            .map(Some)
            .map_err(journal_error)
    }

    pub(crate) fn commit<T: Serialize>(&self, receipt: &T) -> Result<()> {
        self.commit_with(receipt, |_| Ok(()))
    }

    fn commit_with<T: Serialize>(
        &self,
        receipt: &T,
        mut checkpoint: impl FnMut(&str) -> io::Result<()>,
    ) -> Result<()> {
        let mut files = Vec::new();
        let staged = self.work.join(STAGE);
        collect_files(&staged, &staged, &self.root, &mut files)?;
        let mut unique = std::collections::HashSet::new();
        if files
            .iter()
            .any(|file| !unique.insert(crate::mrpack::archive::target_key(Path::new(&file.path))))
        {
            return Err(LauncherError::UnsafePath(
                "duplicate install journal target".into(),
            ));
        }
        if files.is_empty() {
            return Err(LauncherError::Internal(
                "install produced no verified files".into(),
            ));
        }
        // Publish the recognizable version profile after all content it depends on.
        files.sort_by(|a, b| {
            profile_path(&a.path)
                .cmp(&profile_path(&b.path))
                .then(a.path.cmp(&b.path))
        });
        let journal = Journal {
            id: Uuid::new_v4().to_string(),
            input: self.input.clone(),
            receipt: serde_json::to_value(receipt).map_err(journal_error)?,
            files,
        };
        fs::create_dir_all(checked_target(&self.work, Path::new(BACKUP), true)?)?;
        write_marker(&self.work, PENDING, &journal)?;
        checkpoint("pending")?;
        apply(&self.root, &self.work, &journal, &mut checkpoint)?;
        checkpoint("before-completion")?;
        finish(&self.work, &journal)
    }
}

impl Drop for InstallTransaction {
    fn drop(&mut self) {
        if let Some(snapshot) = &self.source_snapshot {
            if let Err(error) = remove_file(snapshot) {
                tracing::warn!(%error, "Could not clean up staged mrpack source");
            }
        }
    }
}

fn prepare(root: &Path) -> Result<(InstallContext, PathBuf, PathBuf)> {
    let context = InstallContext::acquire(root)?;
    let root = root.canonicalize()?;
    let work = checked_target(&root, Path::new(WORK), true)?;
    fs::create_dir_all(&work)?;
    recover(&root, &work)?;
    for item in fs::read_dir(&work)? {
        let item = item?;
        let name = item.file_name();
        if name
            .to_str()
            .and_then(|name| name.strip_prefix("source-"))
            .and_then(|name| name.strip_suffix(".mrpack"))
            .is_some_and(|value| Uuid::parse_str(value).is_ok())
        {
            remove_file(&item.path())?;
        }
    }
    Ok((context, root, work))
}

/// Recover any interrupted publication while holding the same instance lock.
pub fn lock_ready_instance(root: &Path) -> Result<DirectoryLock> {
    let lock = DirectoryLock::acquire(root)?;
    let root = root.canonicalize()?;
    let work = checked_target(&root, Path::new(WORK), true)?;
    recover(&root, &work)?;
    Ok(lock)
}

pub(crate) fn source_identity(parts: &[&str]) -> String {
    let mut digest = Sha256::new();
    for part in parts {
        digest.update((part.len() as u64).to_le_bytes());
        digest.update(part.as_bytes());
    }
    hex_digest(digest)
}

fn hex_digest(digest: Sha256) -> String {
    use std::fmt::Write;
    let mut output = String::with_capacity(64);
    for byte in digest.finalize() {
        write!(output, "{byte:02x}").expect("write digest into string");
    }
    output
}

/// The private installation stage can reuse each planned and verified file
/// from a previously published instance without copying unrelated directories.
pub(crate) fn seed_cached_download(item: &crate::download::item::DownloadItem) -> Result<bool> {
    use crate::download::item::FileChecker;
    if !item.has_digest() {
        return Ok(false);
    }
    let Some(stage) = item.destination.ancestors().find(|path| {
        path.file_name().and_then(|name| name.to_str()) == Some(STAGE)
            && path
                .parent()
                .and_then(Path::file_name)
                .and_then(|name| name.to_str())
                == Some(WORK)
    }) else {
        return Ok(false);
    };
    let work = stage.parent().expect("install staging parent");
    let root = work
        .parent()
        .ok_or_else(|| LauncherError::UnsafePath("install stage has no instance root".into()))?;
    if read_marker::<String>(&work.join(INPUT))?.is_none() {
        return Ok(false);
    }
    let relative = item
        .destination
        .strip_prefix(stage)
        .expect("stage download target");
    let relative = relative
        .to_str()
        .ok_or_else(|| LauncherError::UnsafePath("invalid cached target name".into()))?;
    let relative = relative.replace(char::from(92), "/");
    let source = target(root, &relative)?;
    let mut candidate = item.clone();
    candidate.destination = source.clone();
    if !FileChecker::should_skip(&candidate) {
        return Ok(false);
    }
    let path = item
        .destination
        .with_file_name(format!(".mpack-download-stage-{}", Uuid::new_v4()));
    let mut output = OpenOptions::new()
        .write(true)
        .create_new(true)
        .open(&path)?;
    let copied = (|| -> Result<()> {
        let mut file = open_regular(&source)?;
        io::copy(&mut file, &mut output)?;
        output.sync_all()?;
        drop(output);
        candidate.destination = path.clone();
        if !FileChecker::should_skip(&candidate) {
            return Err(conflict(&relative));
        }
        rename_durable(&path, &item.destination)?;
        Ok(())
    })();
    if copied.is_err() {
        let _ = remove_file(&path);
    }
    copied.map(|_| true)
}

fn recover(root: &Path, work: &Path) -> Result<()> {
    checked_target(work, Path::new(STAGE), true)?;
    checked_target(work, Path::new(BACKUP), true)?;
    let Some(journal) = read_marker::<Journal>(&work.join(PENDING))? else {
        return Ok(());
    };
    let complete = read_marker::<Journal>(&work.join(COMPLETE))?;
    if complete
        .as_ref()
        .is_some_and(|complete| complete.id == journal.id)
    {
        return clear_stage(work);
    }
    // Roll an unacknowledged publication back to its exact prior state. The
    // same install input can then restart from the already verified stage.
    restore(root, work, &journal)
}

fn finish(work: &Path, journal: &Journal) -> Result<()> {
    write_marker(work, COMPLETE, journal)?;
    clear_stage(work)
}

fn apply(
    root: &Path,
    work: &Path,
    journal: &Journal,
    checkpoint: &mut impl FnMut(&str) -> io::Result<()>,
) -> Result<()> {
    for (index, change) in journal.files.iter().enumerate() {
        let destination = target(root, &change.path)?;
        if fingerprint(&destination)? != change.before {
            return Err(conflict(&change.path));
        }
        let staged = target(&work.join(STAGE), &change.path)?;
        if fingerprint(&staged)?.as_ref() != Some(&change.after) {
            return Err(conflict(&change.path));
        }
        if change.before.as_ref() == Some(&change.after) {
            continue;
        }
        let backup = checked_target(&work.join(BACKUP), &PathBuf::from(index.to_string()), false)?;
        if let Some(parent) = destination.parent() {
            fs::create_dir_all(parent)?;
        }
        if change.before.is_some() {
            rename_durable(&destination, &backup)?;
            checkpoint("backup")?;
        }
        rename_durable(&staged, &destination)?;
        checkpoint("publish")?;
    }
    Ok(())
}

fn restore(root: &Path, work: &Path, journal: &Journal) -> Result<()> {
    for (index, change) in journal.files.iter().enumerate().rev() {
        let destination = target(root, &change.path)?;
        let staged = target(&work.join(STAGE), &change.path)?;
        let backup = checked_target(&work.join(BACKUP), &PathBuf::from(index.to_string()), false)?;
        let current = fingerprint(&destination)?;
        let backup_id = fingerprint(&backup)?;
        if backup_id.is_none() && current == change.before {
            continue;
        }
        if backup_id != change.before {
            return Err(conflict(&change.path));
        }
        if let Some(identity) = current {
            if identity != change.after || fingerprint(&staged)?.is_some() {
                return Err(conflict(&change.path));
            }
            if let Some(parent) = staged.parent() {
                fs::create_dir_all(parent)?;
            }
            rename_durable(&destination, &staged)?;
        }
        if backup_id.is_some() {
            rename_durable(&backup, &destination)?;
        }
    }
    remove_file(&work.join(PENDING))?;
    sync_directory(work)?;
    clear_tree(&work.join(BACKUP))?;
    Ok(())
}

fn target(root: &Path, relative: &str) -> Result<PathBuf> {
    if let Some(parent) = relative.strip_suffix("/.mpack-isolated-profile") {
        if normalized_profile_marker(parent) {
            return checked_target(root, Path::new(relative), false);
        }
    }
    let normalized = safe_join_relative(Path::new(""), relative)?;
    if normalized.to_string_lossy().replace(char::from(92), "/") != relative {
        return Err(conflict(relative));
    }
    checked_target(root, &normalized, false)
}

fn collect_files(
    stage: &Path,
    current: &Path,
    root: &Path,
    files: &mut Vec<FileChange>,
) -> Result<()> {
    for entry in fs::read_dir(current)? {
        let entry = entry?;
        let path = entry.path();
        let metadata = fs::symlink_metadata(&path)?;
        if has_link(&metadata) {
            return Err(conflict(&entry.file_name().to_string_lossy()));
        }
        if metadata.is_dir() {
            if entry
                .file_name()
                .to_string_lossy()
                .starts_with(".mpack-overrides-")
            {
                continue;
            }
            collect_files(stage, &path, root, files)?;
        } else if metadata.is_file() {
            let filename = entry.file_name();
            let name = filename.to_string_lossy();
            // Download stages are never installed content.
            if name.starts_with(".mpack-partial-")
                || name.starts_with(".mpack-download-stage-")
                || (current == stage && name == "launcher_profiles.json")
            {
                continue;
            }
            let key = path
                .strip_prefix(stage)
                .expect("staged output")
                .to_str()
                .ok_or_else(|| LauncherError::UnsafePath("non-Unicode install target".into()))?
                .replace(char::from(92), "/");
            let destination = target(root, &key)?;
            if files.len() == MAX_FILES {
                return Err(LauncherError::Internal(
                    "install plan has too many files".into(),
                ));
            }
            // Fsync file data before listing it as part of a durable plan.
            OpenOptions::new().write(true).open(&path)?.sync_all()?;
            let before = fingerprint(&destination)?;
            let after = fingerprint(&path)?.ok_or_else(|| conflict(&key))?;
            files.push(FileChange {
                path: key,
                before,
                after,
            });
        } else {
            return Err(conflict(&entry.file_name().to_string_lossy()));
        }
    }
    Ok(())
}

fn normalized_profile_marker(path: &str) -> bool {
    let Some(version) = path.strip_prefix("versions/") else {
        return false;
    };
    crate::mrpack::validate_version_component(version).is_ok()
}

fn profile_path(path: &str) -> bool {
    let mut parts = path.split('/');
    match (parts.next(), parts.next(), parts.next(), parts.next()) {
        (Some("versions"), Some(id), Some(name), None) => name.strip_suffix(".json") == Some(id),
        _ => false,
    }
}

fn fingerprint(path: &Path) -> Result<Option<Fingerprint>> {
    let metadata = match fs::symlink_metadata(path) {
        Ok(metadata) => metadata,
        Err(error) if error.kind() == io::ErrorKind::NotFound => return Ok(None),
        Err(error) => return Err(error.into()),
    };
    if !metadata.is_file() || has_link(&metadata) {
        return Err(conflict(&path.to_string_lossy()));
    }
    let mut file = open_regular(path)?;
    let mut hasher = Sha256::new();
    let size = copy_and_hash(&mut file, &mut io::sink(), &mut hasher)?;
    Ok(Some(Fingerprint {
        size,
        sha256: hasher.finalize().into(),
    }))
}

fn copy_and_hash(
    source: &mut impl Read,
    target: &mut impl Write,
    hasher: &mut Sha256,
) -> io::Result<u64> {
    let mut size = 0;
    let mut buffer = [0u8; 64 * 1024];
    loop {
        let count = source.read(&mut buffer)?;
        if count == 0 {
            return Ok(size);
        }
        target.write_all(&buffer[..count])?;
        hasher.update(&buffer[..count]);
        size += count as u64;
    }
}

fn read_marker<T: DeserializeOwned>(path: &Path) -> Result<Option<T>> {
    let file = match open_regular(path) {
        Ok(file) => file,
        Err(error) if error.kind() == io::ErrorKind::NotFound => return Ok(None),
        Err(error) => return Err(error.into()),
    };
    let mut bytes = Vec::new();
    file.take(MAX_JOURNAL + 1).read_to_end(&mut bytes)?;
    if bytes.len() as u64 > MAX_JOURNAL {
        return Err(LauncherError::Internal(
            "install journal exceeds its budget".into(),
        ));
    }
    serde_json::from_slice(&bytes)
        .map(Some)
        .map_err(journal_error)
}

fn open_regular(path: &Path) -> io::Result<File> {
    let mut options = OpenOptions::new();
    options.read(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        options.custom_flags(libc::O_NOFOLLOW);
    }
    #[cfg(windows)]
    {
        use std::os::windows::fs::OpenOptionsExt;
        use windows_sys::Win32::Storage::FileSystem::FILE_FLAG_OPEN_REPARSE_POINT;
        options.custom_flags(FILE_FLAG_OPEN_REPARSE_POINT);
    }
    let file = options.open(path)?;
    let metadata = file.metadata()?;
    if !metadata.is_file() || has_link(&metadata) {
        return Err(io::Error::other("install journal requires a regular file"));
    }
    Ok(file)
}

fn write_marker<T: Serialize>(work: &Path, name: &str, value: &T) -> Result<()> {
    let bytes = serde_json::to_vec(value).map_err(journal_error)?;
    if bytes.len() as u64 > MAX_JOURNAL {
        return Err(LauncherError::Internal(
            "install journal exceeds its budget".into(),
        ));
    }
    let stage = work.join(format!("journal-{}.stage", Uuid::new_v4()));
    let result = (|| -> io::Result<()> {
        let mut file = OpenOptions::new()
            .write(true)
            .create_new(true)
            .open(&stage)?;
        file.write_all(&bytes)?;
        file.sync_all()?;
        drop(file);
        rename_durable(&stage, &work.join(name))
    })();
    if result.is_err() {
        let _ = remove_file(&stage);
    }
    result.map_err(Into::into)
}

fn has_link(metadata: &fs::Metadata) -> bool {
    #[cfg(windows)]
    {
        use std::os::windows::fs::MetadataExt;
        if metadata.file_attributes() & 0x400 != 0 {
            return true;
        }
    }
    metadata.file_type().is_symlink()
}

fn clear_stage(work: &Path) -> Result<()> {
    clear_tree(&work.join(STAGE))?;
    clear_tree(&work.join(BACKUP))?;
    remove_file(&work.join(PENDING))?;
    remove_file(&work.join(LOADER_SELECTION))?;
    sync_directory(work)?;
    Ok(())
}

fn clear_tree(path: &Path) -> io::Result<()> {
    match fs::symlink_metadata(path) {
        Ok(metadata) if !has_link(&metadata) && metadata.is_dir() => fs::remove_dir_all(path),
        Ok(_) => Err(io::Error::other("invalid install work directory")),
        Err(error) if error.kind() == io::ErrorKind::NotFound => Ok(()),
        Err(error) => Err(error),
    }
}

fn remove_file(path: &Path) -> io::Result<()> {
    match fs::remove_file(path) {
        Err(error) if error.kind() == io::ErrorKind::NotFound => Ok(()),
        result => result,
    }
}

fn sync_directory(path: &Path) -> io::Result<()> {
    #[cfg(unix)]
    File::open(path)?.sync_all()?;
    let _ = path;
    Ok(())
}

fn rename_durable(from: &Path, to: &Path) -> io::Result<()> {
    #[cfg(windows)]
    {
        use std::os::windows::ffi::OsStrExt;
        use windows_sys::Win32::Storage::FileSystem::{
            MoveFileExW, MOVEFILE_REPLACE_EXISTING, MOVEFILE_WRITE_THROUGH,
        };
        let _from_anchors = windows_parent_anchors(from)?;
        let _to_anchors = windows_parent_anchors(to)?;
        let from: Vec<_> = from.as_os_str().encode_wide().chain([0]).collect();
        let to: Vec<_> = to.as_os_str().encode_wide().chain([0]).collect();
        if unsafe {
            MoveFileExW(
                from.as_ptr(),
                to.as_ptr(),
                MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH,
            )
        } == 0
        {
            return Err(io::Error::last_os_error());
        }
    }
    #[cfg(unix)]
    {
        fs::rename(from, to)?;
        if let Some(parent) = from.parent() {
            sync_directory(parent)?;
        }
        if let Some(parent) = to.parent() {
            sync_directory(parent)?;
        }
    }
    Ok(())
}

#[cfg(windows)]
fn windows_parent_anchors(path: &Path) -> io::Result<Vec<File>> {
    use std::os::windows::fs::OpenOptionsExt;
    use windows_sys::Win32::Storage::FileSystem::{
        FILE_FLAG_BACKUP_SEMANTICS, FILE_FLAG_OPEN_REPARSE_POINT, FILE_READ_ATTRIBUTES,
        FILE_SHARE_READ, FILE_SHARE_WRITE,
    };
    let dirs: Vec<_> = path
        .ancestors()
        .skip(1)
        .filter(|path| path.has_root())
        .collect();
    let mut handles = Vec::with_capacity(dirs.len());
    for dir in dirs.into_iter().rev() {
        let handle = OpenOptions::new()
            .access_mode(FILE_READ_ATTRIBUTES)
            .share_mode(FILE_SHARE_READ | FILE_SHARE_WRITE)
            .custom_flags(FILE_FLAG_BACKUP_SEMANTICS | FILE_FLAG_OPEN_REPARSE_POINT)
            .open(dir)?;
        let metadata = handle.metadata()?;
        if !metadata.is_dir() || has_link(&metadata) {
            return Err(io::Error::other(
                "unexpected link in install journal parent",
            ));
        }
        handles.push(handle);
    }
    Ok(handles)
}

fn conflict(path: &str) -> LauncherError {
    LauncherError::Internal(format!("Install journal target needs verification: {path}"))
}

fn journal_error(error: serde_json::Error) -> LauncherError {
    LauncherError::Internal(format!("Invalid install journal: {error}"))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn write(root: &Path, relative: &str, value: &[u8]) {
        let path = root.join(relative);
        fs::create_dir_all(path.parent().unwrap()).unwrap();
        fs::write(path, value).unwrap();
    }

    const CRASH_FIXTURE: &str = "MPACK_JOURNAL_CRASH_FIXTURE";

    #[test]
    fn crash_fixture_child() {
        let Some(root) = std::env::var_os(CRASH_FIXTURE).map(PathBuf::from) else {
            return;
        };
        assert!(root.join("fixture-authorized").is_file());
        let txn = InstallTransaction::begin(&root, source_identity(&["child-crash"])).unwrap();
        write(&txn.stage(), "libraries/existing.jar", b"incoming");
        write(&txn.stage(), "versions/fixture/fixture.json", b"{}");
        let _ = txn.commit_with(&"fixture", |phase| {
            if phase == "before-completion" {
                std::process::exit(91);
            }
            Ok(())
        });
        panic!("child did not reach the simulated crash point");
    }

    #[test]
    fn a_subprocess_exit_mid_publish_is_recovered_on_reopen() {
        let root = crate::test_temp_dir("install-subprocess-exit").unwrap();
        let path = root.as_path();
        write(path, "fixture-authorized", b"1");
        write(path, "libraries/existing.jar", b"original");
        let status = std::process::Command::new(std::env::current_exe().unwrap())
            .args(["--exact", "install::journal::tests::crash_fixture_child"])
            .env(CRASH_FIXTURE, path)
            .status()
            .unwrap();
        assert_eq!(status.code(), Some(91));
        assert_eq!(
            fs::read(path.join("libraries/existing.jar")).unwrap(),
            b"incoming"
        );
        let versions = crate::install::list_installed_versions(path).unwrap();
        assert!(versions.is_empty());
        assert_eq!(
            fs::read(path.join("libraries/existing.jar")).unwrap(),
            b"original"
        );
    }

    fn abandon_at(root: &Path, checkpoint: &str) {
        let txn = InstallTransaction::begin(root, source_identity(&["fixture"])).unwrap();
        let stage = txn.stage();
        write(&stage, "libraries/b-existing.jar", b"verified replacement");
        write(
            &stage,
            "launcher_profiles.json",
            b"installer scratch metadata",
        );
        write(&stage, "libraries/a-new.jar", b"new library");
        write(&stage, "versions/fixture/fixture.json", b"verified profile");
        write(&stage, "versions/fixture/.mpack-isolated-profile", b"1");
        let result = txn.commit_with(&"fixture", |phase| {
            if phase == checkpoint {
                Err(io::Error::other("injected interruption"))
            } else {
                Ok(())
            }
        });
        assert!(
            result.is_err(),
            "failed to inject interruption at {checkpoint}"
        );
        assert!(root.join(WORK).join(PENDING).is_file());
    }

    #[test]
    fn install_recovery_restores_the_exact_previous_files_at_each_publish_stage() {
        for stop in ["pending", "backup", "publish", "before-completion"] {
            let root = crate::test_temp_dir("install-journal").unwrap();
            write(&root, "libraries/b-existing.jar", b"previous library");
            write(&root, "launcher_profiles.json", b"user settings");
            write(&root, "versions/fixture/saves/world.dat", b"player save");
            abandon_at(&root, stop);

            let txn = InstallTransaction::begin(&root, source_identity(&["fixture"])).unwrap();
            assert_eq!(
                fs::read(root.join("libraries/b-existing.jar")).unwrap(),
                b"previous library",
                "{stop}"
            );
            assert_eq!(
                fs::read(root.join("versions/fixture/saves/world.dat")).unwrap(),
                b"player save",
                "{stop}"
            );
            assert!(!root.join("libraries/a-new.jar").exists(), "{stop}");
            assert!(
                !root.join("versions/fixture/fixture.json").exists(),
                "{stop}"
            );
            assert!(txn.completed::<String>().unwrap().is_none(), "{stop}");
            txn.commit(&"fixture").unwrap();
            assert_eq!(
                fs::read(root.join("libraries/b-existing.jar")).unwrap(),
                b"verified replacement",
                "{stop}"
            );
            assert_eq!(
                fs::read(root.join("versions/fixture/fixture.json")).unwrap(),
                b"verified profile",
                "{stop}"
            );
            assert_eq!(
                fs::read(root.join("versions/fixture/saves/world.dat")).unwrap(),
                b"player save",
                "{stop}"
            );
            assert_eq!(
                fs::read(root.join("launcher_profiles.json")).unwrap(),
                b"user settings"
            );
            assert!(!root.join(WORK).join(PENDING).exists(), "{stop}");
            assert_eq!(
                txn.completed::<String>().unwrap().as_deref(),
                Some("fixture")
            );
            drop(txn);
            fs::remove_dir_all(root).unwrap();
        }
    }

    #[test]
    fn interrupted_transactions_for_two_instances_recover_separately() {
        let first = crate::test_temp_dir("install-journal-first").unwrap();
        let second = crate::test_temp_dir("install-journal-second").unwrap();
        write(&first, "libraries/b-existing.jar", b"first original");
        write(&second, "libraries/b-existing.jar", b"second original");
        abandon_at(&first, "backup");
        abandon_at(&second, "backup");
        let guard = lock_ready_instance(&first).unwrap();
        assert!(second.join(WORK).join(PENDING).exists());
        assert_eq!(
            fs::read(first.join("libraries/b-existing.jar")).unwrap(),
            b"first original"
        );
        assert!(!second.join("libraries/b-existing.jar").exists());
        drop(guard);
        let guard = lock_ready_instance(&second).unwrap();
        assert_eq!(
            fs::read(second.join("libraries/b-existing.jar")).unwrap(),
            b"second original"
        );
        drop(guard);
        fs::remove_dir_all(first).unwrap();
        fs::remove_dir_all(second).unwrap();
    }

    #[test]
    fn install_recovery_refuses_to_replace_changes_it_did_not_publish() {
        let root = crate::test_temp_dir("install-journal-conflict").unwrap();
        write(&root, "libraries/b-existing.jar", b"original");
        abandon_at(&root, "before-completion");
        write(&root, "libraries/b-existing.jar", b"external user change");
        assert!(lock_ready_instance(&root).is_err());
        assert!(root.join(WORK).join(PENDING).exists());
        assert_eq!(
            fs::read(root.join("libraries/b-existing.jar")).unwrap(),
            b"external user change"
        );
        fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn verified_published_cache_is_available_to_a_new_stage() {
        use crate::download::item::DownloadItem;
        let root = crate::test_temp_dir("install-old-cache").unwrap();
        let relative = "libraries/example.jar";
        write(&root, relative, b"abc");
        let txn = InstallTransaction::begin(&root, source_identity(&["cache"])).unwrap();
        let staged = txn.stage().join(relative);
        fs::create_dir_all(staged.parent().unwrap()).unwrap();
        let item = DownloadItem::new(
            "https://fixture.invalid/example.jar",
            &staged,
            "cached fixture",
        )
        .with_sha1("a9993e364706816aba3e25717850c26c9cd0d89d")
        .with_size(3);
        assert!(seed_cached_download(&item).unwrap());
        assert_eq!(fs::read(&staged).unwrap(), b"abc");
        fs::remove_file(&staged).unwrap();
        write(&root, relative, b"bad");
        assert!(!seed_cached_download(&item).unwrap());
        assert!(!staged.exists());
        drop(txn);
        fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn source_snapshot_stays_fixed_when_the_original_name_changes() {
        let root = crate::test_temp_dir("install-copy-source").unwrap();
        let input = root.join("source.mrpack");
        fs::write(&input, b"original artifact").unwrap();
        let txn = InstallTransaction::begin_file(&root, &input, &["fixture"]).unwrap();
        fs::write(&input, b"changed artifact").unwrap();
        assert_eq!(
            fs::read(txn.source().unwrap()).unwrap(),
            b"original artifact"
        );
        drop(txn);
        assert!(!fs::read_dir(root.join(WORK)).unwrap().any(|entry| entry
            .unwrap()
            .file_name()
            .to_string_lossy()
            .ends_with(".mrpack")));
        fs::remove_dir_all(root).unwrap();
    }
}
