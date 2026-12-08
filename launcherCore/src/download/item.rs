//! 下载项 + 文件预校验

use std::path::{Path, PathBuf};

/// 单个文件下载项
#[derive(Debug, Clone)]
pub struct DownloadItem {
    /// 原始下载 URL
    pub url: String,
    pub alternate_urls: Vec<String>,
    /// 目标文件路径
    pub destination: PathBuf,
    /// 期望的 SHA1 校验值（无则不校验）
    pub sha1: Option<String>,
    pub sha512: Option<String>,
    /// 文件大小（字节，用于预估和日志）
    pub size: Option<u64>,
    pub max_bytes: Option<u64>,
    /// 人类可读标签
    pub label: String,
}

impl DownloadItem {
    /// 创建新的下载项
    pub fn new(
        url: impl Into<String>,
        destination: impl Into<PathBuf>,
        label: impl Into<String>,
    ) -> Self {
        Self {
            url: url.into(),
            alternate_urls: Vec::new(),
            destination: destination.into(),
            sha1: None,
            sha512: None,
            size: None,
            max_bytes: None,
            label: label.into(),
        }
    }

    /// 设置 SHA1 校验值
    pub fn with_sha1(mut self, sha1: impl Into<String>) -> Self {
        self.sha1 = Some(sha1.into());
        self
    }

    pub fn with_sha512(mut self, digest: impl Into<String>) -> Self {
        self.sha512 = Some(digest.into());
        self
    }

    pub(crate) fn has_digest(&self) -> bool {
        self.sha1.is_some() || self.sha512.is_some()
    }

    /// 设置文件大小
    pub fn with_size(mut self, size: u64) -> Self {
        self.size = Some(size);
        self
    }
}

/// 文件预校验器：检查目标文件是否已存在且校验通过
pub struct FileChecker;

impl FileChecker {
    /// 检查文件是否已存在且 SHA1 匹配
    ///
    /// 返回 true 表示文件已存在且校验通过，可以跳过下载。
    /// 无摘要时，只有与已知大小匹配的文件可以跳过。
    pub fn should_skip(item: &DownloadItem) -> bool {
        let Ok(info) = std::fs::symlink_metadata(&item.destination) else {
            return false;
        };
        if !info.is_file()
            || item.size.is_some_and(|expected| info.len() != expected)
            || item.max_bytes.is_some_and(|limit| info.len() > limit)
        {
            return false;
        }

        if !item.has_digest() {
            return item.size.is_some();
        }
        verify_digests(
            &item.destination,
            item.sha1.as_deref(),
            item.sha512.as_deref(),
        )
        .is_ok()
    }
}

pub(crate) fn verify_digests(
    path: &Path,
    sha1: Option<&str>,
    sha512: Option<&str>,
) -> crate::Result<()> {
    use crate::error::LauncherError;
    use sha2::{Digest, Sha512};
    use std::fmt::Write;
    use std::io::Read;

    if sha1.is_none() && sha512.is_none() {
        return Ok(());
    }
    let mut file = std::fs::File::open(path)?;
    let mut first = sha1.map(|_| Sha1Hasher::new());
    let mut second = sha512.map(|_| Sha512::new());
    let mut buffer = [0u8; 8192];
    loop {
        let count = file.read(&mut buffer)?;
        if count == 0 {
            break;
        }
        if let Some(hasher) = &mut first {
            hasher.update(&buffer[..count]);
        }
        if let Some(hasher) = &mut second {
            hasher.update(&buffer[..count]);
        }
    }
    for (expected, actual) in [
        (sha1, first.map(Sha1Hasher::finalize)),
        (
            sha512,
            second.map(|hasher| {
                let mut digest = String::with_capacity(128);
                for byte in hasher.finalize() {
                    write!(digest, "{byte:02x}").expect("write to string");
                }
                digest
            }),
        ),
    ] {
        if let (Some(expected), Some(actual)) = (expected, actual) {
            if !actual.eq_ignore_ascii_case(expected) {
                return Err(LauncherError::ChecksumMismatch {
                    file: path.display().to_string(),
                    expected: expected.to_owned(),
                    actual,
                });
            }
        }
    }
    Ok(())
}

pub(crate) fn verify_sha1_bytes(content: &[u8], expected: &str, label: &str) -> crate::Result<()> {
    if expected.len() != 40 || !expected.bytes().all(|byte| byte.is_ascii_hexdigit()) {
        return Err(crate::error::LauncherError::InvalidArgument(format!(
            "Missing SHA-1 for {label}"
        )));
    }
    let mut sha1 = Sha1Hasher::new();
    for block in content.chunks(8192) {
        sha1.update(block);
    }
    let actual = sha1.finalize();
    if !actual.eq_ignore_ascii_case(expected) {
        return Err(crate::error::LauncherError::ChecksumMismatch {
            file: label.into(),
            expected: expected.into(),
            actual,
        });
    }
    Ok(())
}

/// 计算文件的 SHA1 哈希（十六进制字符串）
pub fn sha1_file(path: &Path) -> std::io::Result<String> {
    use std::fs::File;
    use std::io::Read;

    let mut file = File::open(path)?;
    let mut hasher = Sha1Hasher::new();
    let mut buffer = [0u8; 8192];
    loop {
        let n = file.read(&mut buffer)?;
        if n == 0 {
            break;
        }
        hasher.update(&buffer[..n]);
    }
    Ok(hasher.finalize())
}

/// 简单的 SHA1 实现（避免额外依赖，mc-launcher-core 已带 sha1）
struct Sha1Hasher {
    state: [u32; 5],
    buffer: Vec<u8>,
    length: u64,
}

impl Sha1Hasher {
    fn new() -> Self {
        Self {
            state: [0x67452301, 0xEFCDAB89, 0x98BADCFE, 0x10325476, 0xC3D2E1F0],
            buffer: Vec::new(),
            length: 0,
        }
    }

    fn update(&mut self, data: &[u8]) {
        self.buffer.extend_from_slice(data);
        self.length += data.len() as u64;
        while self.buffer.len() >= 64 {
            let block: [u8; 64] = self.buffer[..64].try_into().unwrap();
            self.process_block(&block);
            self.buffer.drain(..64);
        }
    }

    fn finalize(mut self) -> String {
        // 填充
        let bit_len = self.length * 8;
        self.buffer.push(0x80);
        while self.buffer.len() % 64 != 56 {
            self.buffer.push(0);
        }
        self.buffer.extend_from_slice(&bit_len.to_be_bytes());

        // 处理剩余块（先复制数据，避免借用冲突）
        let buffer = std::mem::take(&mut self.buffer);
        for chunk in buffer.chunks(64) {
            let mut block = [0u8; 64];
            block[..chunk.len()].copy_from_slice(chunk);
            self.process_block(&block);
        }

        // 输出十六进制
        self.state.iter().map(|w| format!("{:08x}", w)).collect()
    }

    fn process_block(&mut self, block: &[u8; 64]) {
        let mut w = [0u32; 80];
        for i in 0..16 {
            w[i] = u32::from_be_bytes(block[i * 4..(i + 1) * 4].try_into().unwrap());
        }
        for i in 16..80 {
            w[i] = (w[i - 3] ^ w[i - 8] ^ w[i - 14] ^ w[i - 16]).rotate_left(1);
        }

        let [mut a, mut b, mut c, mut d, mut e] = self.state;

        for i in 0..80 {
            let (f, k) = match i {
                0..=19 => ((b & c) | ((!b) & d), 0x5A827999),
                20..=39 => (b ^ c ^ d, 0x6ED9EBA1),
                40..=59 => ((b & c) | (b & d) | (c & d), 0x8F1BBCDC),
                _ => (b ^ c ^ d, 0xCA62C1D6),
            };

            let temp = a
                .rotate_left(5)
                .wrapping_add(f)
                .wrapping_add(e)
                .wrapping_add(k)
                .wrapping_add(w[i]);
            e = d;
            d = c;
            c = b.rotate_left(30);
            b = a;
            a = temp;
        }

        self.state[0] = self.state[0].wrapping_add(a);
        self.state[1] = self.state[1].wrapping_add(b);
        self.state[2] = self.state[2].wrapping_add(c);
        self.state[3] = self.state[3].wrapping_add(d);
        self.state[4] = self.state[4].wrapping_add(e);
    }
}

#[cfg(test)]
mod tests {
    #[test]
    fn metadata_digest_rejects_source_changes_and_missing_proof() {
        let expected = "a9993e364706816aba3e25717850c26c9cd0d89d";
        assert!(verify_sha1_bytes(b"abc", expected, "test").is_ok());
        assert!(verify_sha1_bytes(b"bad", expected, "test").is_err());
        assert!(verify_sha1_bytes(b"abc", "", "test").is_err());
    }

    use super::*;

    #[test]
    fn test_sha1_empty() {
        let hasher = Sha1Hasher::new();
        assert_eq!(
            hasher.finalize(),
            "da39a3ee5e6b4b0d3255bfef95601890afd80709"
        );
    }

    #[test]
    fn test_sha1_abc() {
        let mut hasher = Sha1Hasher::new();
        hasher.update(b"abc");
        assert_eq!(
            hasher.finalize(),
            "a9993e364706816aba3e25717850c26c9cd0d89d"
        );
    }

    #[test]
    fn test_file_checker_skip_nonexistent() {
        let item = DownloadItem::new("http://x", "/nonexistent/path/file.jar", "test");
        assert!(!FileChecker::should_skip(&item));
    }
}
