use super::{
    safe_join_relative, ModDownload, MrpackManifest, CLIENT_OVERRIDES_DIR, MANIFEST_NAME,
    OVERRIDES_DIR,
};
use crate::{error::LauncherError, Result};
use std::collections::{BTreeMap, HashSet};
use std::fs::{self, File, OpenOptions};
use std::io::{Read, Seek, SeekFrom};
use std::path::{Path, PathBuf};
use zip::ZipArchive;

pub(super) const MAX_ENTRY_BYTES: u64 = 512 << 20;
pub(super) const MAX_EXPANDED_BYTES: u64 = 8 << 30;
pub(super) const MAX_ENTRIES: usize = 65_536;
const MAX_MANIFEST_BYTES: u64 = 16 << 20;

pub(super) struct Archive {
    zip: ZipArchive<File>,
    overrides: Vec<OverrideEntry>,
    directories: Vec<PathBuf>,
    override_count: usize,
}

struct OverrideEntry {
    index: usize,
    path: PathBuf,
    size: u64,
}

impl Archive {
    pub(super) fn open(path: &Path) -> Result<Self> {
        let mut file = File::open(path)?;
        let count = bounded_entry_count(&mut file)?;
        let mut zip = ZipArchive::new(file).map_err(zip_error)?;
        if count != zip.len() {
            return Err(LauncherError::InvalidArgument(
                "mrpack has duplicate archive names".into(),
            ));
        }
        let mut overrides = BTreeMap::new();
        let mut client = BTreeMap::new();
        let mut directories = BTreeMap::new();
        let mut distinct = HashSet::new();
        let mut bytes: u64 = 0;
        for index in 0..zip.len() {
            let entry = zip.by_index(index).map_err(zip_error)?;
            let Some((group, filename)) = entry.name().split_once('/') else {
                continue;
            };
            if (group != OVERRIDES_DIR && group != CLIENT_OVERRIDES_DIR) || filename.is_empty() {
                continue;
            }
            let path = safe_join_relative(Path::new(""), filename)?;
            let key = target_key(&path);
            if !distinct.insert((group.to_string(), key.clone())) {
                return Err(LauncherError::InvalidArgument(format!(
                    "Duplicate archive target: {filename}"
                )));
            }
            let kind = entry.unix_mode().unwrap_or(0) & 0o170000;
            if !matches!(kind, 0 | 0o100000 | 0o040000) || entry.is_symlink() {
                return Err(LauncherError::UnsafePath(entry.name().to_string()));
            }
            if entry.is_dir() {
                directories.insert(key, path);
                continue;
            }
            let size = entry.size();
            bytes = bytes.saturating_add(size);
            if size > MAX_ENTRY_BYTES || bytes > MAX_EXPANDED_BYTES {
                return Err(LauncherError::InvalidArgument(
                    "mrpack expanded size exceeds the install limit".into(),
                ));
            }
            let target = if group == OVERRIDES_DIR {
                &mut overrides
            } else {
                &mut client
            };
            target.insert(key, OverrideEntry { index, path, size });
        }
        // Explicit client overrides take precedence independent of ZIP order.
        let count = overrides.len() + client.len();
        overrides.extend(client);
        for (key, entry) in &overrides {
            if directories.contains_key(key)
                || entry
                    .path
                    .ancestors()
                    .skip(1)
                    .any(|path| overrides.contains_key(&target_key(path)))
            {
                return Err(LauncherError::InvalidArgument(
                    "mrpack contains conflicting override paths".into(),
                ));
            }
        }
        for dir in directories.values() {
            if dir
                .ancestors()
                .skip(1)
                .any(|path| overrides.contains_key(&target_key(path)))
            {
                return Err(LauncherError::InvalidArgument(
                    "mrpack contains conflicting override paths".into(),
                ));
            }
        }
        // Keep the effective file set. The manifest and all bytes come from
        // this same open file even if its source name is replaced afterwards.
        Ok(Self {
            zip,
            overrides: overrides.into_values().collect(),
            directories: directories.into_values().collect(),
            override_count: count,
        })
    }

    pub(super) fn manifest(&mut self) -> Result<MrpackManifest> {
        let entries = (0..self.zip.len())
            .filter(|index| self.zip.name_for_index(*index) == Some(MANIFEST_NAME))
            .count();
        if entries != 1 {
            return Err(LauncherError::InvalidArgument(format!(
                "mrpack must contain exactly one {MANIFEST_NAME}"
            )));
        }
        let reader = self.zip.by_name(MANIFEST_NAME).map_err(zip_error)?;
        if reader.size() > MAX_MANIFEST_BYTES || reader.is_dir() || reader.is_symlink() {
            return Err(LauncherError::InvalidArgument(
                "Invalid mrpack manifest entry".into(),
            ));
        }
        let mut data = Vec::new();
        reader.take(MAX_MANIFEST_BYTES + 1).read_to_end(&mut data)?;
        if data.len() as u64 > MAX_MANIFEST_BYTES {
            return Err(LauncherError::InvalidArgument(
                "mrpack manifest exceeds its size limit".into(),
            ));
        }
        serde_json::from_slice(&data).map_err(|error| {
            LauncherError::InvalidArgument(format!("Invalid mrpack manifest: {error}"))
        })
    }

    // Root overrides can replace a loader profile or jar. Such packs still
    // follow the normal installer path, but cannot create a reuse proof.
    pub(super) fn profile_content_only(&self, downloads: &[ModDownload]) -> bool {
        let content = |path: &Path| {
            [
                "mods",
                "kubejs",
                "config",
                "defaultconfigs",
                "resourcepacks",
                "shaderpacks",
            ]
            .iter()
            .any(|dir| path.starts_with(dir))
        };
        self.overrides.iter().all(|entry| content(&entry.path))
            && self.directories.iter().all(|path| content(path))
            && downloads
                .iter()
                .all(|item| content(Path::new(&item.relative_path)))
    }

    pub(super) fn validate_downloads(&self, downloads: &[ModDownload]) -> Result<()> {
        let overrides: HashSet<_> = self
            .overrides
            .iter()
            .map(|entry| target_key(&entry.path))
            .collect();
        let download_keys: HashSet<_> = downloads
            .iter()
            .map(|item| target_key(Path::new(&item.relative_path)))
            .collect();
        let conflicts = downloads.iter().any(|item| {
            let path = Path::new(&item.relative_path);
            path.ancestors()
                .any(|parent| overrides.contains(&target_key(parent)))
        }) || self.overrides.iter().any(|entry| {
            entry
                .path
                .ancestors()
                .skip(1)
                .any(|parent| download_keys.contains(&target_key(parent)))
        }) || self.directories.iter().any(|path| {
            path.ancestors()
                .any(|parent| download_keys.contains(&target_key(parent)))
        });
        if conflicts {
            return Err(LauncherError::InvalidArgument(
                "mrpack downloads conflict with override paths".into(),
            ));
        }
        Ok(())
    }

    pub(super) fn write_overrides(mut self, root: &Path) -> Result<usize> {
        for dir in &self.directories {
            checked_target(root, dir, true)?;
        }
        for entry in &self.overrides {
            checked_target(root, &entry.path, false)?;
        }
        if self.overrides.is_empty() && self.directories.is_empty() {
            return Ok(0);
        }
        let stage = root.join(format!(
            ".mpack-overrides-{}",
            uuid::Uuid::new_v4().simple()
        ));
        fs::create_dir(&stage)?;
        let stage = OverrideStage(stage);
        // No target changes until each effective file has been staged and its
        // ZIP stream read to completion (including CRC verification).
        for item in &self.overrides {
            let entry = self.zip.by_index(item.index).map_err(zip_error)?;
            let mut output = OpenOptions::new()
                .write(true)
                .create_new(true)
                .open(stage.0.join(item.index.to_string()))?;
            let actual = std::io::copy(&mut entry.take(item.size + 1), &mut output)?;
            if actual != item.size {
                return Err(LauncherError::InvalidArgument(
                    "mrpack entry size changed during extraction".into(),
                ));
            }
            output.sync_all()?;
        }
        for dir in &self.directories {
            fs::create_dir_all(checked_target(root, dir, true)?)?;
        }
        for item in &self.overrides {
            let dest = checked_target(root, &item.path, false)?;
            if let Some(parent) = dest.parent() {
                fs::create_dir_all(parent)?;
            }
            fs::rename(stage.0.join(item.index.to_string()), dest)?;
        }
        Ok(self.override_count)
    }
}

struct OverrideStage(PathBuf);
impl Drop for OverrideStage {
    fn drop(&mut self) {
        if let Err(error) = fs::remove_dir_all(&self.0) {
            if error.kind() != std::io::ErrorKind::NotFound {
                tracing::warn!(%error, "Could not clean up owned mrpack override stage");
            }
        }
    }
}

// Inspect only the ZIP footer before asking the ZIP library to allocate
// central-directory records. ZIP64 archives use a separate fixed-size footer.
fn bounded_entry_count(file: &mut File) -> Result<usize> {
    const MAX_INDEX_BYTES: u64 = 64 << 20;
    const EOCD_LEN: usize = 22;
    const MAX_COMMENT: u64 = 65_535;
    let invalid =
        || LauncherError::InvalidArgument("Invalid or oversized mrpack directory index".into());
    let length = file.metadata()?.len();
    let read_len = length.min(MAX_COMMENT + EOCD_LEN as u64);
    file.seek(SeekFrom::Start(length - read_len))?;
    let mut tail = vec![0; read_len as usize];
    file.read_exact(&mut tail)?;
    let footer_offset = tail
        .windows(EOCD_LEN)
        .enumerate()
        .rfind(|(start, bytes)| {
            bytes.starts_with(b"PK\x05\x06")
                && *start + EOCD_LEN + usize::from(u16::from_le_bytes([bytes[20], bytes[21]]))
                    == tail.len()
        })
        .map(|(offset, _)| offset)
        .ok_or_else(invalid)?;
    let footer = &tail[footer_offset..footer_offset + EOCD_LEN];
    if footer[4..8] != [0; 4] || footer[8..10] != footer[10..12] {
        return Err(invalid());
    }
    let count16 = u16::from_le_bytes([footer[10], footer[11]]);
    let size32 = u32::from_le_bytes(footer[12..16].try_into().unwrap());
    let offset32 = u32::from_le_bytes(footer[16..20].try_into().unwrap());
    let (count, size) = if count16 == u16::MAX || size32 == u32::MAX || offset32 == u32::MAX {
        let locator = (length - read_len + footer_offset as u64)
            .checked_sub(20)
            .ok_or_else(invalid)?;
        file.seek(SeekFrom::Start(locator))?;
        let mut link = [0; 20];
        file.read_exact(&mut link)?;
        if link[..8] != *b"PK\x06\x07\0\0\0\0" || link[16..] != [1, 0, 0, 0] {
            return Err(invalid());
        }
        let position = u64::from_le_bytes(link[8..16].try_into().unwrap());
        if position.checked_add(56).is_none_or(|end| end > locator) {
            return Err(invalid());
        }
        file.seek(SeekFrom::Start(position))?;
        let mut extended = [0; 56];
        file.read_exact(&mut extended)?;
        if !extended.starts_with(b"PK\x06\x06")
            || extended[16..24] != [0; 8]
            || extended[24..32] != extended[32..40]
        {
            return Err(invalid());
        }
        (
            u64::from_le_bytes(extended[32..40].try_into().unwrap()),
            u64::from_le_bytes(extended[40..48].try_into().unwrap()),
        )
    } else {
        (u64::from(count16), u64::from(size32))
    };
    if count > MAX_ENTRIES as u64
        || size > MAX_INDEX_BYTES
        || size > length
        || count.saturating_mul(46) > size
    {
        return Err(invalid());
    }
    file.seek(SeekFrom::Start(0))?;
    Ok(count as usize)
}

fn zip_error(error: zip::result::ZipError) -> LauncherError {
    LauncherError::InvalidArgument(format!("Invalid mrpack archive: {error}"))
}

pub(crate) fn target_key(path: &Path) -> String {
    let key = path.to_string_lossy().replace(char::from(92), "/");
    if cfg!(windows) {
        key.to_lowercase()
    } else {
        key
    }
}

pub(crate) fn checked_target(root: &Path, relative: &Path, directory: bool) -> Result<PathBuf> {
    let mut target = root.to_path_buf();
    let mut items = relative.components().peekable();
    while let Some(component) = items.next() {
        target.push(component);
        match fs::symlink_metadata(&target) {
            Ok(metadata) => {
                let want_dir = items.peek().is_some() || directory;
                if is_link(&metadata)
                    || (want_dir && !metadata.is_dir())
                    || (!want_dir && !metadata.is_file())
                {
                    return Err(LauncherError::UnsafePath(
                        relative.to_string_lossy().to_string(),
                    ));
                }
            }
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => {}
            Err(error) => return Err(error.into()),
        }
    }
    Ok(target)
}

fn is_link(metadata: &fs::Metadata) -> bool {
    #[cfg(windows)]
    {
        use std::os::windows::fs::MetadataExt;
        if metadata.file_attributes() & 0x400 != 0 {
            return true;
        }
    }
    metadata.file_type().is_symlink()
}
