//! 单文件下载：断点续传 + SHA1 校验 + 原子 rename + 多源竞速

use futures_util::stream::{FuturesUnordered, StreamExt};
use sha2::{Digest, Sha256};
use std::collections::HashSet;
use std::path::{Path, PathBuf};
use std::time::Duration;

#[cfg(test)]
use tokio::fs;

use super::owned_io::{self, DiskWriter, DownloadCommit, StagedFile};
use crate::error::LauncherError;
use crate::Result;

use super::item::{DownloadItem, FileChecker};
use super::mirror::{get_download_urls, Mirror};

/// 下载超时
const DOWNLOAD_TIMEOUT: Duration = Duration::from_secs(300);
/// 连接超时
const CONNECT_TIMEOUT: Duration = Duration::from_secs(30);
const MAX_DOWNLOAD_BYTES: u64 = 4 << 30;

/// 下载单个文件（带重试）
///
/// 流程：
/// 1. 预校验：文件已存在且 SHA1 匹配则跳过
/// 2. 多源竞速或依次尝试
/// 3. 失败时最多重试 3 次
pub async fn download_file(item: &DownloadItem, mirror: Mirror) -> Result<()> {
    download_file_with_owner(item, mirror, None).await
}

pub(crate) async fn download_file_with_owner(
    item: &DownloadItem,
    mirror: Mirror,
    instance_owner: Option<std::sync::Arc<dyn Send + Sync>>,
) -> Result<()> {
    let target_permit = owned_io::target_permit(&item.destination).await?;
    let commit = DownloadCommit::new(target_permit.clone(), instance_owner.clone());
    // 1. 预校验
    if FileChecker::should_skip(item) {
        tracing::debug!("文件已存在且校验通过，跳过: {}", item.label);
        return Ok(());
    }

    let cached = item.clone();
    let target_guard = target_permit.clone();
    let instance_guard = instance_owner.clone();
    let reused = tokio::task::spawn_blocking(move || {
        let (_target, _instance) = (target_guard, instance_guard);
        crate::install::journal::seed_cached_download(&cached)
    })
    .await
    .map_err(|error| LauncherError::Internal(format!("install cache worker: {error}")))??;
    if reused {
        return Ok(());
    }

    let mut sources = HashSet::new();
    let urls: Vec<_> = std::iter::once(&item.url)
        .chain(&item.alternate_urls)
        .flat_map(|url| get_download_urls(url, mirror))
        .filter(|url| sources.insert(url.clone()))
        .collect();
    if urls.is_empty() {
        return Err(LauncherError::DownloadFailed {
            url: item.url.clone(),
            message: "无可用下载源".into(),
        });
    }

    // 2. 重试下载
    let max_retries = 5;
    let mut last_error = None;

    for attempt in 0..max_retries {
        if attempt > 0 {
            let backoff = 2u64.pow(attempt as u32); // 1, 2, 4, 8, 16 秒
            tracing::debug!(
                "重试下载 ({}/{}，等待{}s): {}",
                attempt + 1,
                max_retries,
                backoff,
                item.label
            );
            tokio::time::sleep(Duration::from_secs(backoff)).await;
        }

        let result = if urls.len() == 1 {
            download_source_stage(
                &urls[0],
                item,
                target_permit.clone(),
                instance_owner.clone(),
            )
            .await
        } else {
            download_with_race_owned(&urls, item, target_permit.clone(), instance_owner.clone())
                .await
        };

        match result {
            Ok(stage) => return commit.publish(stage, &item.destination),
            Err(e) => {
                last_error = Some(e);
            }
        }
    }

    Err(last_error.unwrap_or(LauncherError::DownloadFailed {
        url: item.url.clone(),
        message: "下载失败".into(),
    }))
}

async fn download_with_race_owned(
    urls: &[String],
    item: &DownloadItem,
    target_permit: std::sync::Arc<tokio::sync::OwnedSemaphorePermit>,
    instance_owner: Option<std::sync::Arc<dyn Send + Sync>>,
) -> Result<StagedFile> {
    let client = shared_client()?;
    let mut downloads = FuturesUnordered::new();
    let mut used = HashSet::new();
    for url in urls.iter().filter(|url| used.insert(url.as_str())) {
        let client = client.clone();
        let url = url.clone();
        let item = item.clone();
        let target_permit = target_permit.clone();
        let instance_owner = instance_owner.clone();
        downloads.push(async move {
            download_source_stage_with_client(
                &url,
                &item,
                target_permit,
                instance_owner,
                &client,
                #[cfg(test)]
                None,
            )
            .await
        });
    }
    let mut last_error = None;
    while let Some(result) = downloads.next().await {
        match result {
            Ok(stage) => {
                // Other sources own unique partial/stage paths. Dropping their
                // futures cancels writers; the supervisor retains target,
                // instance and disk permits until each write thread drains.
                drop(downloads);
                return Ok(stage);
            }
            Err(err) => last_error = Some(err),
        }
    }
    Err(last_error.unwrap_or(LauncherError::DownloadFailed {
        url: item.url.clone(),
        message: "所有源均失败".into(),
    }))
}

/// Compatibility wrapper used by race contract tests. The product entry point
/// uses the same coordinator while holding its target/instance owner.
#[cfg(test)]
async fn download_with_race(urls: &[String], item: &DownloadItem) -> Result<()> {
    let target = owned_io::target_permit(&item.destination).await?;
    let commit = DownloadCommit::new(target.clone(), None);
    let stage = download_with_race_owned(urls, item, target, None).await?;
    commit.publish(stage, &item.destination)
}

async fn download_source_stage(
    url: &str,
    item: &DownloadItem,
    target_permit: std::sync::Arc<tokio::sync::OwnedSemaphorePermit>,
    instance_owner: Option<std::sync::Arc<dyn Send + Sync>>,
) -> Result<StagedFile> {
    let client = shared_client()?;
    download_source_stage_with_client(
        url,
        item,
        target_permit,
        instance_owner,
        &client,
        #[cfg(test)]
        None,
    )
    .await
}

async fn download_source_stage_with_client(
    url: &str,
    item: &DownloadItem,
    target_permit: std::sync::Arc<tokio::sync::OwnedSemaphorePermit>,
    instance_owner: Option<std::sync::Arc<dyn Send + Sync>>,
    client: &reqwest::Client,
    #[cfg(test)] hook: Option<std::sync::Arc<dyn Fn() + Send + Sync>>,
) -> Result<StagedFile> {
    let disk_permit = owned_io::disk_permits()
        .acquire_owned()
        .await
        .map_err(|_| LauncherError::Internal("download disk supervisor is closed".into()))?;
    let resume_path = resume_path_for(&item.destination, url);
    let byte_limit = item
        .size
        .unwrap_or(MAX_DOWNLOAD_BYTES)
        .min(item.max_bytes.unwrap_or(MAX_DOWNLOAD_BYTES))
        .min(MAX_DOWNLOAD_BYTES);
    let existing_bytes = match std::fs::symlink_metadata(&resume_path) {
        Ok(info) if info.is_file() => info.len(),
        Ok(_) => return Err(LauncherError::UnsafePath(resume_path.display().to_string())),
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => 0,
        Err(error) => return Err(error.into()),
    };
    let existing_bytes =
        if existing_bytes > 0 && (existing_bytes > byte_limit || !item.has_digest()) {
            std::fs::remove_file(&resume_path)?;
            0
        } else {
            existing_bytes
        };
    let mut request = client.get(url);
    if existing_bytes > 0 {
        request = request.header("Range", format!("bytes={existing_bytes}-"));
    }
    let response = request
        .send()
        .await
        .map_err(|e| LauncherError::DownloadFailed {
            url: url.to_string(),
            message: format!("请求失败: {e}"),
        })?;
    let status = response.status();
    if status != reqwest::StatusCode::RANGE_NOT_SATISFIABLE && !status.is_success() {
        return Err(LauncherError::DownloadFailed {
            url: url.to_string(),
            message: format!("HTTP {status}"),
        });
    }
    use reqwest::StatusCode;
    let range = response
        .headers()
        .get(reqwest::header::CONTENT_RANGE)
        .and_then(|value| value.to_str().ok())
        .unwrap_or("");
    let total = match status {
        StatusCode::OK => response.content_length(),
        StatusCode::PARTIAL_CONTENT => {
            let valid = parse_content_range(range)
                .filter(|&(start, end, total)| {
                    start == existing_bytes && end.checked_add(1) == Some(total)
                })
                .filter(|&(start, _, total)| {
                    response
                        .content_length()
                        .is_none_or(|length| length == total - start)
                });
            let Some((_, _, total)) = valid else {
                return Err(LauncherError::DownloadFailed {
                    url: url.to_string(),
                    message: "Content-Range 与请求的完整尾段不一致".into(),
                });
            };
            Some(total)
        }
        StatusCode::RANGE_NOT_SATISFIABLE => {
            let total = range
                .strip_prefix("bytes */")
                .and_then(|value| value.parse::<u64>().ok());
            if existing_bytes == 0 || total != Some(existing_bytes) || !item.has_digest() {
                let _ = std::fs::remove_file(&resume_path);
                return Err(LauncherError::DownloadFailed {
                    url: url.to_string(),
                    message: "无法核实 416 响应对应的本地分片".into(),
                });
            }
            total
        }
        _ => {
            return Err(LauncherError::DownloadFailed {
                url: url.to_string(),
                message: format!("不支持的下载状态码: {status}"),
            });
        }
    };
    if total.is_some_and(|value| value > byte_limit || item.size.is_some_and(|size| size != value))
    {
        return Err(LauncherError::DownloadFailed {
            url: url.to_string(),
            message: "响应文件长度不匹配".into(),
        });
    }
    let append = existing_bytes > 0 && status != StatusCode::OK;
    let stage = item.destination.with_file_name(format!(
        ".mpack-download-stage-{}",
        uuid::Uuid::new_v4().simple()
    ));
    let writer = DiskWriter::start(
        stage,
        resume_path.clone(),
        append,
        item.size.or(total),
        item.sha1.clone(),
        item.sha512.clone(),
        target_permit,
        disk_permit,
        instance_owner,
        #[cfg(test)]
        hook,
    );
    if status != reqwest::StatusCode::RANGE_NOT_SATISFIABLE {
        let mut stream = response.bytes_stream();
        let mut received = if append { existing_bytes } else { 0 };
        while let Some(chunk) = stream.next().await {
            let chunk = match chunk {
                Ok(chunk) => chunk,
                Err(e) => {
                    writer.preserve().await?;
                    return Err(LauncherError::DownloadFailed {
                        url: url.to_string(),
                        message: format!("读取数据失败: {e}"),
                    });
                }
            };
            received = received.saturating_add(chunk.len() as u64);
            if received > byte_limit || total.is_some_and(|length| received > length) {
                return Err(LauncherError::DownloadFailed {
                    url: url.to_string(),
                    message: "下载内容超过文件长度限制".into(),
                });
            }
            for bounded_chunk in chunk.chunks(64 * 1024) {
                writer.write(bounded_chunk.to_vec()).await?;
            }
        }
    }
    let staged = match writer.complete().await {
        Ok(stage) => stage,
        Err(err) => {
            if matches!(&err, LauncherError::ChecksumMismatch { .. })
                || err.to_string().contains("文件长度不匹配")
            {
                let _ = std::fs::remove_file(&resume_path);
            }
            return Err(err);
        }
    };
    tracing::debug!("下载完成并校验: {}", item.label);
    Ok(staged)
}

pub(crate) const MAX_METADATA_BYTES: usize = 16 << 20;

pub(crate) async fn read_bounded_response(
    response: reqwest::Response,
    limit: usize,
) -> Result<Vec<u8>> {
    if response
        .content_length()
        .is_some_and(|size| size > limit as u64)
    {
        return Err(LauncherError::InvalidArgument(
            "Metadata response exceeds its byte limit".into(),
        ));
    }
    let mut bytes = Vec::new();
    let mut stream = response.bytes_stream();
    while let Some(chunk) = stream.next().await {
        let chunk = chunk?;
        if chunk.len() > limit - bytes.len() {
            return Err(LauncherError::InvalidArgument(
                "Metadata response exceeds its byte limit".into(),
            ));
        }
        bytes.extend_from_slice(&chunk);
    }
    Ok(bytes)
}

pub(crate) async fn fetch_metadata(url: &str) -> Result<Vec<u8>> {
    let url = reqwest::Url::parse(url)
        .ok()
        .filter(|url| {
            url.scheme() == "https"
                && url.host().is_some()
                && url.username().is_empty()
                && url.password().is_none()
        })
        .ok_or_else(|| LauncherError::InvalidArgument("Invalid HTTPS metadata source".into()))?;
    let response = shared_client()?
        .get(url)
        .timeout(Duration::from_secs(30))
        .send()
        .await?
        .error_for_status()?;
    read_bounded_response(response, MAX_METADATA_BYTES).await
}

/// 构建 reqwest 客户端（自动检测系统代理，不可用则直连）
pub(crate) fn build_client() -> Result<reqwest::Client> {
    let mut builder = reqwest::Client::builder()
        .connect_timeout(CONNECT_TIMEOUT)
        .timeout(DOWNLOAD_TIMEOUT)
        .user_agent("mPackLauncher/0.1")
        .redirect(reqwest::redirect::Policy::custom(|attempt| {
            let https = attempt
                .previous()
                .last()
                .is_some_and(|previous| previous.scheme() == "https");
            if attempt.previous().len() >= 20 || (https && attempt.url().scheme() != "https") {
                attempt.error("unsafe or excessive redirects")
            } else {
                attempt.follow()
            }
        }))
        // 连接池要留着，别下完一个就丢：asset 全是几 KB ~ 几十 KB 的小文件，
        // 复用同一条连接才谈得上吞吐。
        .pool_max_idle_per_host(64)
        .pool_idle_timeout(Duration::from_secs(90))
        .tcp_keepalive(Duration::from_secs(60));

    // 自动检测系统代理（MPACK_PROXY / 环境变量 / 注册表），不可用则直连
    if let Some(proxy_url) = detect_system_proxy() {
        if let Ok(proxy) = reqwest::Proxy::all(&proxy_url) {
            builder = builder.proxy(proxy);
            tracing::debug!("已启用下载代理");
        }
    }

    builder
        .build()
        .map_err(|e| LauncherError::Internal(format!("创建 HTTP 客户端失败: {}", e)))
}

/// 全进程共享的 HTTP 客户端。
///
/// 【为什么要共享】这里曾经是「每个文件 build 一次 client」：
/// `download_file` 及每个源都共享一个客户端，避免重试与竞速源各自创建连接池 ——
/// keep-alive 彻底失效。一个 1.21.1 实例有 ~2900 个 asset 对象，
/// 也就是几千次「TCP + TLS 握手」；走代理时每次还要多一轮 CONNECT 隧道协商。
///
/// 实测症状很有迷惑性：并发上限明明设着 8 路、`netstat` 里也有十几个连接，
/// 但落盘只有 ~0.5 文件/秒、34KB/s —— 因为时间全花在握手上，
/// 16KB 的传输本身可以忽略。单文件冷启动 0.45s、复用连接后 0.05s，差 9 倍。
///
/// `reqwest::Client` 内部就是一个 Arc，clone 很便宜，所以这里直接克隆返回。
static SHARED_CLIENT: std::sync::OnceLock<reqwest::Client> = std::sync::OnceLock::new();
/// 构建共享客户端的互斥锁（双检锁）。
///
/// 只用 `OnceLock` 会有一个启动瞬间的惊群：assets 一起跑时 32 个任务几乎同时
/// 走到这里，都看到「还没初始化」就各建一个客户端，最后只有一个能 `set` 成功，
/// 其余 31 个白建（各自的连接池也就白建）。日志里表现为同一行
/// 「使用 MPACK_PROXY…」在几毫秒内刷出来 8 次 —— 就是这么来的。
static CLIENT_INIT_LOCK: std::sync::Mutex<()> = std::sync::Mutex::new(());

/// 取进程共享的 HTTP 客户端（首次调用时按代理配置构建）。
pub(crate) fn shared_client() -> Result<reqwest::Client> {
    if let Some(client) = SHARED_CLIENT.get() {
        return Ok(client.clone());
    }
    let _guard = CLIENT_INIT_LOCK.lock().unwrap_or_else(|e| e.into_inner());
    if let Some(client) = SHARED_CLIENT.get() {
        return Ok(client.clone());
    }
    let built = build_client()?;
    let _ = SHARED_CLIENT.set(built);
    Ok(SHARED_CLIENT
        .get()
        .expect("SHARED_CLIENT 刚刚被设置")
        .clone())
}

/// 检测 Windows 系统代理设置（验证可用性）
///
/// 三级来源，优先级从高到低：
/// 1. `MPACK_PROXY` —— 显式覆盖，给了就用，不做探活（用户说了算）
/// 2. `HTTP(S)_PROXY` 环境变量 —— dev.ps1 / dev.sh 探活后透传的那份
/// 3. 注册表 `Internet Settings` —— 用户真在系统设置里开了代理的情况
///
/// 为什么需要第 1 级：第 2 级并不总是「用户想要的代理」。本机在受限沙箱里跑时，
/// 沙箱自己会往子进程注入 HTTP_PROXY/HTTPS_PROXY（指向它的透明代理），
/// 而且**覆盖**调用方自己 export 的值。那个透明代理实测只有 ~390KB/s，
/// 是 Clash 的 1/6，下载会慢到像是卡死。有了 MPACK_PROXY，
/// 无论上层怎么塞环境变量，都能把内核钉到指定代理上。
///
/// 另外：注册表这一级历史上是 shell 出 `reg.exe` 读的。本机安全策略把 reg.exe
/// 列进了黑名单，`reg query` 直接返回 "PROGRAM BLOCKED"，
/// 于是整条兜底路径静默失效、内核退化成直连（症状：慢得像断网，但日志干净）。
/// 现在直接走 winreg，既少一次进程创建，也不受外部策略影响。
#[cfg(windows)]
fn detect_system_proxy() -> Option<String> {
    if let Some(url) = proxy_from_override() {
        return Some(url);
    }
    if let Some(url) = proxy_from_env() {
        return Some(url);
    }
    proxy_from_registry()
}

/// 读 `MPACK_PROXY`（唯一一个「不探活、直接采信」的来源）。
///
/// 不探活是刻意的：显式覆盖是排障时最后的抓手，探活失败就静默回退到别的代理
/// 会让排障本身变得不可信 —— 你以为在用 A，实际在走 B。
#[cfg(windows)]
fn proxy_from_override() -> Option<String> {
    let raw = std::env::var("MPACK_PROXY").ok()?;
    let (url, _) = normalize_proxy(&raw)?;
    tracing::info!("使用 MPACK_PROXY 显式指定的代理: {}", url);
    Some(url)
}

/// 从 HTTP(S)_PROXY 读取代理；必须通过 TCP 探活才采用（死代理会拖成「像断网」）。
#[cfg(windows)]
fn proxy_from_env() -> Option<String> {
    for key in ["HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"] {
        let Ok(raw) = std::env::var(key) else {
            continue;
        };
        let Some((url, addr)) = normalize_proxy(&raw) else {
            continue;
        };
        if is_proxy_alive(&addr) {
            tracing::debug!("使用环境变量代理({}): {}", key, url);
            return Some(url);
        }
        tracing::debug!("环境变量 {}={} 不可用，继续回退", key, raw);
    }
    None
}

/// 把代理值规整成 (reqwest 用的 url, 用于 TCP 探活的 host:port)。
///
/// 环境变量里两种写法都常见：`127.0.0.1:7897` 和 `http://127.0.0.1:7897`，
/// 后者还可能带结尾斜杠。带凭据的（`http://user:pass@host:port`）会把
/// 探活地址里的 userinfo 剥掉 —— 否则 `host:port` 解析不出 SocketAddr，
/// 探活必然失败，一个本来能用的代理会被当成死的丢掉。
#[cfg(windows)]
fn normalize_proxy(raw: &str) -> Option<(String, String)> {
    let raw = raw.trim();
    if raw.is_empty() {
        return None;
    }
    let with_scheme = if raw.contains("://") {
        raw.to_string()
    } else {
        format!("http://{}", raw)
    };
    let authority = with_scheme
        .split_once("://")
        .map(|(_, rest)| rest.split(['/', '?', '#']).next().unwrap_or(""))?;
    if authority.is_empty() {
        return None;
    }
    let probe_addr = authority
        .rsplit('@')
        .next()
        .unwrap_or(authority)
        .to_string();
    if probe_addr.is_empty() {
        return None;
    }
    Some((with_scheme.trim_end_matches('/').to_string(), probe_addr))
}

/// 从注册表的 `ProxyServer` 值里取出 `host:port`。
///
/// 这个值有两种形态：裸的 `127.0.0.1:7897`，以及按协议分行写的
/// `http=127.0.0.1:7897;https=127.0.0.1:7897`。只认 http/https 两项；
/// 只配了 socks 之类的一律当没有 —— 本内核用的是 HTTP CONNECT 代理。
#[cfg(windows)]
fn pick_proxy_addr(raw: &str) -> Option<&str> {
    let raw = raw.trim();
    if raw.is_empty() {
        return None;
    }
    for part in raw.split(';') {
        if let Some((scheme, value)) = part.split_once('=') {
            if matches!(scheme.trim(), "http" | "https") && !value.trim().is_empty() {
                return Some(value.trim());
            }
        }
    }
    if raw.contains('=') {
        return None;
    }
    Some(raw)
}

#[cfg(windows)]
fn proxy_from_registry() -> Option<String> {
    use winreg::enums::HKEY_CURRENT_USER;
    use winreg::RegKey;

    let key = RegKey::predef(HKEY_CURRENT_USER)
        .open_subkey(r"Software\Microsoft\Windows\CurrentVersion\Internet Settings")
        .ok()?;

    let enabled: u32 = key.get_value("ProxyEnable").unwrap_or(0);
    if enabled == 0 {
        tracing::debug!("系统代理未启用（ProxyEnable=0）");
        return None;
    }

    let server: String = key.get_value("ProxyServer").ok()?;
    let (url, addr) = normalize_proxy(pick_proxy_addr(&server)?)?;
    if is_proxy_alive(&addr) {
        tracing::debug!("使用注册表系统代理: {}", url);
        Some(url)
    } else {
        tracing::debug!("注册表系统代理 {} 不可用，使用直连", addr);
        None
    }
}

/// 检测代理是否可用（TCP 连接测试）
#[cfg(windows)]
fn is_proxy_alive(addr: &str) -> bool {
    use std::net::TcpStream;
    use std::time::Duration;
    match addr.parse() {
        Ok(socket_addr) => TcpStream::connect_timeout(&socket_addr, Duration::from_secs(2)).is_ok(),
        // 连地址都解析不出来（比如注册表里写的是域名），当作不可用，别去猜默认端口。
        Err(_) => false,
    }
}

#[cfg(not(windows))]
fn detect_system_proxy() -> Option<String> {
    std::env::var("HTTPS_PROXY")
        .or_else(|_| std::env::var("https_proxy"))
        .ok()
}

fn parse_content_range(value: &str) -> Option<(u64, u64, u64)> {
    let (span, total) = value.strip_prefix("bytes ")?.split_once('/')?;
    let (start, end) = span.split_once('-')?;
    let start: u64 = start.parse().ok()?;
    let end: u64 = end.parse().ok()?;
    let total: u64 = total.parse().ok()?;
    (start <= end && end < total).then_some((start, end, total))
}

fn resume_path_for(destination: &Path, url: &str) -> PathBuf {
    let mut hash = Sha256::new();
    hash.update(
        destination
            .file_name()
            .unwrap_or_default()
            .as_encoded_bytes(),
    );
    hash.update([0]);
    hash.update(url);
    let mut key = [0u8; 16];
    key.copy_from_slice(&hash.finalize()[..16]);
    destination.with_file_name(format!(
        ".mpack-partial-{}",
        uuid::Uuid::from_bytes(key).simple()
    ))
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::{Read, Write};
    use std::net::TcpListener;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::sync::mpsc;

    fn respond(
        status: &'static str,
        headers: &'static str,
        body: &'static [u8],
        delay: Duration,
    ) -> String {
        let listener = TcpListener::bind("127.0.0.1:0").expect("bind fixture server");
        let addr = listener.local_addr().unwrap();
        std::thread::spawn(move || {
            let (mut stream, _) = listener.accept().unwrap();
            let mut request = [0u8; 1024];
            let _ = stream.read(&mut request);
            std::thread::sleep(delay);
            let response = format!(
                "HTTP/1.1 {status}\r\nContent-Length: {}\r\nConnection: close\r\n{headers}\r\n",
                body.len()
            );
            stream.write_all(response.as_bytes()).unwrap();
            stream.write_all(body).unwrap();
        });
        format!("http://{addr}/file")
    }

    fn slow_stream(started: std::sync::Arc<AtomicUsize>) -> (String, mpsc::Receiver<()>) {
        let listener = TcpListener::bind("127.0.0.1:0").expect("bind streaming fixture");
        let addr = listener.local_addr().unwrap();
        let (done_tx, done_rx) = mpsc::channel();
        std::thread::spawn(move || {
            let Ok((mut stream, _)) = listener.accept() else {
                let _ = done_tx.send(());
                return;
            };
            let mut request = [0u8; 1024];
            let _ = stream.read(&mut request);
            started.fetch_add(1, Ordering::SeqCst);
            let header =
                b"HTTP/1.1 200 OK\r\nContent-Length: 67108864\r\nConnection: close\r\n\r\n";
            if stream.write_all(header).is_ok() {
                let chunk = [b'x'; 16 * 1024];
                for _ in 0..4096 {
                    if stream.write_all(&chunk).is_err() {
                        break;
                    }
                    std::thread::sleep(Duration::from_millis(1));
                }
            }
            let _ = done_tx.send(());
        });
        (format!("http://{addr}/slow"), done_rx)
    }

    fn test_path(tag: &str) -> PathBuf {
        let dir = crate::test_temp_dir(tag).expect("create download test directory");
        dir.join("asset.bin")
    }

    #[test]
    fn resume_paths_bind_the_full_file_name_and_download_source() {
        let a = Path::new("destination/client.jar");
        let b = Path::new("destination/client.json");
        assert_ne!(
            resume_path_for(a, "https://example.com/src"),
            resume_path_for(b, "https://example.com/src")
        );
        assert_ne!(
            resume_path_for(a, "https://example.com/a"),
            resume_path_for(a, "https://example.com/b")
        );
    }

    #[test]
    fn content_range_rejects_invalid_and_out_of_total_spans() {
        assert_eq!(parse_content_range("bytes 3-5/6"), Some((3, 5, 6)));
        for value in [
            "bytes 3-5/*",
            "bytes 3-5/5",
            "bytes 5-3/8",
            "bytes 2-x/3",
            "bytes */3",
        ] {
            assert_eq!(parse_content_range(value), None);
        }
    }

    #[tokio::test]
    async fn metadata_response_stops_at_its_byte_limit() {
        let body = b"metadata fixture";
        let url = respond("200 OK", "", body, Duration::ZERO);
        let response = reqwest::Client::builder()
            .no_proxy()
            .build()
            .unwrap()
            .get(&url)
            .send()
            .await
            .unwrap();
        assert!(read_bounded_response(response, body.len() - 1)
            .await
            .is_err());
    }

    #[tokio::test]
    async fn metadata_stream_rejects_excess_even_without_content_length() {
        let fixture = TcpListener::bind("127.0.0.1:0").unwrap();
        let address = fixture.local_addr().unwrap();
        let response = std::thread::spawn(move || {
            let (mut client, _) = fixture.accept().unwrap();
            client
                .set_read_timeout(Some(Duration::from_secs(2)))
                .unwrap();
            let mut request = [0; 1024];
            client.read(&mut request).unwrap();
            client
                .write_all(
                    concat!(
                "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n",
                "4\r\n1234\r\n4\r\n5678\r\n0\r\n\r\n"
            )
                    .as_bytes(),
                )
                .unwrap();
        });
        let metadata = reqwest::Client::builder()
            .no_proxy()
            .build()
            .unwrap()
            .get(format!("http://{address}/metadata"))
            .timeout(Duration::from_secs(2))
            .send()
            .await
            .unwrap();
        assert!(metadata.content_length().is_none());
        let result = read_bounded_response(metadata, 7).await;
        assert!(matches!(result, Err(LauncherError::InvalidArgument(_))));
        response.join().unwrap();
    }

    #[tokio::test]
    async fn metadata_rejects_insecure_or_credential_bearing_sources_before_io() {
        for source in [
            "file:///fixture.json",
            "http://127.0.0.1:1/fixture.json",
            "https://fixture-user:fixture-secret@127.0.0.1:1/fixture.json",
        ] {
            let error = fetch_metadata(source).await.unwrap_err();
            assert!(matches!(error, LauncherError::InvalidArgument(_)));
            assert!(!error.to_string().contains("fixture-secret"));
        }
    }

    #[tokio::test]
    async fn range_ignored_200_replaces_partial_instead_of_appending() {
        let destination = test_path("range-ignored");
        let url = respond("200 OK", "", b"abc", Duration::ZERO);
        let partial = resume_path_for(&destination, &url);
        fs::write(&partial, b"bad").await.unwrap();
        let item = DownloadItem::new(&url, &destination, "test")
            .with_size(3)
            .with_sha1("a9993e364706816aba3e25717850c26c9cd0d89d");
        download_file(&item, Mirror::Mojang).await.unwrap();
        assert_eq!(fs::read(&destination).await.unwrap(), b"abc");
        let _ = fs::remove_dir_all(destination.parent().unwrap()).await;
    }

    #[tokio::test]
    async fn verified_range_resume_appends_only_the_requested_suffix() {
        let destination = test_path("range-resume-owned");
        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = listener.local_addr().unwrap();
        let server = std::thread::spawn(move || {
            let (mut stream, _) = listener.accept().unwrap();
            let mut request = [0u8; 2048];
            let size = stream.read(&mut request).unwrap();
            let request = String::from_utf8_lossy(&request[..size]);
            assert!(
                request.to_ascii_lowercase().contains("range: bytes=2-"),
                "{request}"
            );
            stream.write_all(
                b"HTTP/1.1 206 Partial Content\r\nContent-Length: 3\r\nContent-Range: bytes 2-4/5\r\nConnection: close\r\n\r\ncde",
            ).unwrap();
        });
        let url = format!("http://{addr}/file");
        let partial = resume_path_for(&destination, &url);
        fs::write(&partial, b"ab").await.unwrap();
        let item = DownloadItem::new(&url, &destination, "range fixture")
            .with_size(5)
            .with_sha1("03de6c570bfe24bfc328ccd7ca46b76eadaf4334");
        download_file(&item, Mirror::Mojang).await.unwrap();
        server.join().unwrap();
        assert_eq!(fs::read(&destination).await.unwrap(), b"abcde");
        assert!(
            !partial.exists(),
            "published file should retire resume partial"
        );
        let _ = fs::remove_dir_all(destination.parent().unwrap()).await;
    }

    #[tokio::test]
    async fn complete_range_416_requires_matching_total_and_digest() {
        let destination = test_path("already-complete-range");
        let url = respond(
            "416 Range Not Satisfiable",
            "Content-Range: bytes */3\r\n",
            b"",
            Duration::ZERO,
        );
        let partial = resume_path_for(&destination, &url);
        fs::write(&partial, b"abc").await.unwrap();
        let item = DownloadItem::new(&url, &destination, "complete fixture")
            .with_size(3)
            .with_sha1("a9993e364706816aba3e25717850c26c9cd0d89d");
        download_file(&item, Mirror::Mojang).await.unwrap();
        assert_eq!(fs::read(&destination).await.unwrap(), b"abc");
        assert!(!partial.exists());
        let _ = fs::remove_dir_all(destination.parent().unwrap()).await;
    }

    #[tokio::test]
    async fn sha512_only_download_publishes_only_verified_bytes() {
        let destination = test_path("sha512-only");
        let first = respond("200 OK", "", b"xyz", Duration::ZERO);
        let second = respond("200 OK", "", b"abc", Duration::from_millis(40));
        let item = DownloadItem::new(&first, &destination, "test")
            .with_size(3)
            .with_sha512(concat!(
                "ddaf35a193617abacc417349ae204131",
                "12e6fa4e89a97ea20a9eeee64b55d39a",
                "2192992a274fc1a836ba3c23a3feebbd",
                "454d4423643ce80e2a9ac94fa54ca49f"
            ));
        download_with_race(&[first, second], &item).await.unwrap();
        assert_eq!(fs::read(&destination).await.unwrap(), b"abc");
        let _ = fs::remove_dir_all(destination.parent().unwrap()).await;
    }

    #[tokio::test]
    async fn invalid_fast_source_does_not_block_verified_slow_source() {
        let destination = test_path("race-invalid-first");
        let bad = respond("200 OK", "", b"bad", Duration::ZERO);
        let good = respond("200 OK", "", b"abc", Duration::from_millis(40));
        let item = DownloadItem::new("fixture", &destination, "test")
            .with_size(3)
            .with_sha1("a9993e364706816aba3e25717850c26c9cd0d89d");
        download_with_race(&[bad, good], &item).await.unwrap();
        assert_eq!(fs::read(&destination).await.unwrap(), b"abc");
        let leftovers: Vec<_> = std::fs::read_dir(destination.parent().unwrap())
            .unwrap()
            .filter_map(std::result::Result::ok)
            .map(|entry| entry.file_name())
            .filter(|name| name.to_string_lossy().contains("partial"))
            .collect();
        assert!(leftovers.is_empty(), "race left partials: {leftovers:?}");
        let _ = fs::remove_dir_all(destination.parent().unwrap()).await;
    }

    #[tokio::test]
    async fn canceling_race_drops_active_mirrors_and_removes_their_partials() {
        let destination = test_path("cancel-race");
        let started = std::sync::Arc::new(AtomicUsize::new(0));
        let (first, first_done) = slow_stream(started.clone());
        let (second, second_done) = slow_stream(started.clone());
        let urls = vec![first.clone(), second.clone()];
        let item = DownloadItem::new("fixture", &destination, "test");
        let task = tokio::spawn(async move { download_with_race(&urls, &item).await });
        tokio::time::timeout(Duration::from_secs(3), async {
            while started.load(Ordering::SeqCst) < 2 {
                tokio::time::sleep(Duration::from_millis(5)).await;
            }
            loop {
                let partials: Vec<_> = std::fs::read_dir(destination.parent().unwrap())
                    .unwrap()
                    .filter_map(std::result::Result::ok)
                    .map(|entry| entry.path())
                    .filter(|path| {
                        path.file_name()
                            .unwrap_or_default()
                            .to_string_lossy()
                            .contains("partial.")
                    })
                    .filter(|path| {
                        std::fs::metadata(path)
                            .map(|m| m.len() > 0)
                            .unwrap_or(false)
                    })
                    .collect();
                if partials.len() >= 2 {
                    break;
                }
                tokio::time::sleep(Duration::from_millis(5)).await;
            }
        })
        .await
        .expect("both mirrors should be writing their source-specific partials");

        task.abort();
        let join_result = task.await;
        assert!(matches!(join_result, Err(error) if error.is_cancelled()));
        tokio::time::timeout(Duration::from_secs(3), async {
            while owned_io::active_reapers() != 0 {
                tokio::time::sleep(Duration::from_millis(5)).await;
            }
        })
        .await
        .expect("cancelled mirror writers drain through supervisor");
        let partials: Vec<_> = std::fs::read_dir(destination.parent().unwrap())
            .unwrap()
            .filter_map(std::result::Result::ok)
            .map(|entry| entry.file_name())
            .filter(|name| name.to_string_lossy().contains("partial."))
            .collect();
        assert!(
            partials.is_empty(),
            "canceled mirrors left partials: {partials:?}"
        );
        assert!(
            !destination.exists(),
            "canceling a race must not publish a target"
        );
        first_done
            .recv_timeout(Duration::from_secs(3))
            .expect("first server observes disconnect");
        second_done
            .recv_timeout(Duration::from_secs(3))
            .expect("second server observes disconnect");
        let _ = fs::remove_dir_all(destination.parent().unwrap()).await;
    }

    #[tokio::test]
    async fn canceling_production_source_waits_for_blocked_disk_writer_before_reuse() {
        let destination = test_path("cancel-owned-source");
        let started = std::sync::Arc::new(AtomicUsize::new(0));
        let (url, server_done) = slow_stream(started.clone());
        let (entered_tx, entered_rx) = std::sync::mpsc::channel();
        let (release_tx, release_rx) = std::sync::mpsc::channel();
        let release_rx = std::sync::Mutex::new(release_rx);
        let hook = std::sync::Arc::new(move || {
            let _ = entered_tx.send(());
            let _ = release_rx.lock().unwrap().recv();
        });
        let task_destination = destination.clone();
        let task_url = url.clone();
        let task = tokio::spawn(async move {
            let target = owned_io::target_permit(&task_destination).await?;
            let client = shared_client()?;
            download_source_stage_with_client(
                &task_url,
                &DownloadItem::new(&task_url, &task_destination, "cancel fixture"),
                target,
                None,
                &client,
                Some(hook),
            )
            .await
        });
        tokio::time::timeout(Duration::from_secs(3), async {
            while started.load(Ordering::SeqCst) == 0 {
                tokio::time::sleep(Duration::from_millis(5)).await;
            }
        })
        .await
        .expect("production download connected");
        tokio::task::spawn_blocking(move || entered_rx.recv_timeout(Duration::from_secs(3)))
            .await
            .unwrap()
            .expect("disk writer reached injected barrier");

        task.abort();
        let join_result = task.await;
        assert!(matches!(join_result, Err(error) if error.is_cancelled()));
        assert!(
            tokio::time::timeout(
                Duration::from_millis(50),
                owned_io::target_permit(&destination)
            )
            .await
            .is_err(),
            "new download entered while canceled writer was still blocked"
        );
        release_tx.send(()).unwrap();
        tokio::time::timeout(Duration::from_secs(3), async {
            while owned_io::active_reapers() != 0 {
                tokio::time::sleep(Duration::from_millis(5)).await;
            }
        })
        .await
        .expect("supervisor joined canceled production writer");
        server_done
            .recv_timeout(Duration::from_secs(3))
            .expect("server observes canceled response");

        let new_url = respond("200 OK", "", b"new", Duration::ZERO);
        let item = DownloadItem::new(new_url, &destination, "new operation")
            .with_size(3)
            .with_sha1("c2a6b03f190dfb2b4aa91f8af8d477a9bc3401dc");
        download_file(&item, Mirror::Mojang).await.unwrap();
        assert_eq!(fs::read(&destination).await.unwrap(), b"new");
        let leftovers: Vec<_> = std::fs::read_dir(destination.parent().unwrap())
            .unwrap()
            .filter_map(std::result::Result::ok)
            .map(|entry| entry.file_name())
            .filter(|name| name.to_string_lossy().contains("partial."))
            .collect();
        assert!(
            leftovers.is_empty(),
            "old operation left scratch: {leftovers:?}"
        );
        let _ = fs::remove_dir_all(destination.parent().unwrap()).await;
    }

    #[tokio::test]
    async fn mismatched_content_range_is_rejected_without_publishing() {
        let destination = test_path("bad-content-range");
        let url = respond(
            "206 Partial Content",
            "Content-Range: bytes 1-3/4\r\n",
            b"new",
            Duration::ZERO,
        );
        let partial = resume_path_for(&destination, &url);
        fs::write(&partial, b"old").await.unwrap();
        let item = DownloadItem::new(&url, &destination, "bad range");
        let target_lock = owned_io::target_permit(&destination).await.unwrap();
        let result = download_source_stage(&url, &item, target_lock, None).await;
        let err = match result {
            Ok(_) => panic!("mismatched Content-Range must be rejected"),
            Err(error) => error,
        };
        assert!(err.to_string().contains("Content-Range"), "{err}");
        assert!(
            !destination.exists(),
            "unverified data must not be published"
        );
        let _ = fs::remove_dir_all(destination.parent().unwrap()).await;
    }

    #[cfg(windows)]
    #[test]
    fn test_normalize_proxy_accepts_both_forms() {
        let (url, addr) = normalize_proxy("127.0.0.1:7897").unwrap();
        assert_eq!(url, "http://127.0.0.1:7897");
        assert_eq!(addr, "127.0.0.1:7897");

        let (url, addr) = normalize_proxy("http://127.0.0.1:7897/").unwrap();
        assert_eq!(url, "http://127.0.0.1:7897");
        assert_eq!(addr, "127.0.0.1:7897");

        // 带凭据的写法：url 保留凭据（reqwest 要用），探活地址必须剥掉 userinfo，
        // 否则 parse::<SocketAddr>() 失败，能用的代理会被误判成死的。
        let (url, addr) = normalize_proxy("http://user:pass@127.0.0.1:7897").unwrap();
        assert_eq!(url, "http://user:pass@127.0.0.1:7897");
        assert_eq!(addr, "127.0.0.1:7897");
    }

    #[cfg(windows)]
    #[test]
    fn test_normalize_proxy_rejects_garbage() {
        assert!(normalize_proxy("").is_none());
        assert!(normalize_proxy("   ").is_none());
        assert!(normalize_proxy("http://").is_none());
    }

    #[cfg(windows)]
    #[test]
    fn test_pick_proxy_addr_handles_registry_forms() {
        // 裸 host:port
        assert_eq!(pick_proxy_addr("127.0.0.1:7897"), Some("127.0.0.1:7897"));
        // 按协议分行写法
        assert_eq!(
            pick_proxy_addr("http=127.0.0.1:7897;https=127.0.0.1:7898"),
            Some("127.0.0.1:7897")
        );
        assert_eq!(
            pick_proxy_addr("ftp=x;https=127.0.0.1:7897"),
            Some("127.0.0.1:7897")
        );
        // 只配了非 http(s) 的协议：本内核只走 HTTP CONNECT，当没有代理
        assert_eq!(pick_proxy_addr("socks=127.0.0.1:1080"), None);
        assert_eq!(pick_proxy_addr(""), None);
    }

    /// MPACK_PROXY 是最高优先级：哪怕 HTTP(S)_PROXY 都指向别处也必须听它的。
    /// 在沙箱里这直接决定「2.4MB/s」还是「390KB/s」。
    ///
    /// 两个断言合并成一条用例：环境变量是进程级的，拆成两条并发跑会互相抢。
    #[cfg(windows)]
    #[test]
    fn test_proxy_override_priority() {
        // 刻意选一个不会有人监听的端口：override 不做探活，用户说了算。
        std::env::set_var("MPACK_PROXY", "127.0.0.1:59999");
        assert_eq!(
            proxy_from_override().as_deref(),
            Some("http://127.0.0.1:59999")
        );
        assert_eq!(
            detect_system_proxy().as_deref(),
            Some("http://127.0.0.1:59999"),
            "override 必须压过 HTTP(S)_PROXY"
        );
        std::env::remove_var("MPACK_PROXY");
        assert!(proxy_from_override().is_none());
    }
}
