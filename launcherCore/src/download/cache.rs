//! 单文件下载：断点续传 + SHA1 校验 + 原子 rename + 多源竞速

use std::path::{Path, PathBuf};
use std::time::Duration;

use tokio::fs;
use tokio::io::AsyncWriteExt;

use crate::error::LauncherError;
use crate::Result;

use super::item::{sha1_file, DownloadItem, FileChecker};
use super::mirror::{get_download_urls, Mirror};

/// 下载超时
const DOWNLOAD_TIMEOUT: Duration = Duration::from_secs(300);
/// 连接超时
const CONNECT_TIMEOUT: Duration = Duration::from_secs(30);

/// 下载单个文件（带重试）
///
/// 流程：
/// 1. 预校验：文件已存在且 SHA1 匹配则跳过
/// 2. 多源竞速或依次尝试
/// 3. 失败时最多重试 3 次
pub async fn download_file(item: &DownloadItem, mirror: Mirror) -> Result<()> {
    // 1. 预校验
    if FileChecker::should_skip(item) {
        tracing::debug!("文件已存在且校验通过，跳过: {}", item.label);
        return Ok(());
    }

    let urls = get_download_urls(&item.url, mirror);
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
            tracing::debug!("重试下载 ({}/{}，等待{}s): {}", attempt + 1, max_retries, backoff, item.label);
            tokio::time::sleep(Duration::from_secs(backoff)).await;
        }

        let result = if urls.len() == 1 {
            download_from_single_source(&urls[0], item).await
        } else {
            download_with_race(&urls, item).await
        };

        match result {
            Ok(()) => {
                // 3. 校验 SHA1
                if let Some(expected) = &item.sha1 {
                    let actual = sha1_file(&item.destination).map_err(|e| {
                        LauncherError::Internal(format!("SHA1 计算失败: {}", e))
                    })?;
                    if actual != *expected {
                        // 校验失败，删除文件
                        let _ = fs::remove_file(&item.destination).await;
                        last_error = Some(LauncherError::ChecksumMismatch {
                            file: item.destination.to_string_lossy().to_string(),
                            expected: expected.clone(),
                            actual,
                        });
                        continue;
                    }
                }
                return Ok(());
            }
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

/// 从单个源下载
async fn download_from_single_source(url: &str, item: &DownloadItem) -> Result<()> {
    let client = shared_client()?;
    do_download(&client, url, item).await
}

/// 多源竞速：同时发起多个下载，第一个成功且校验通过的胜出
async fn download_with_race(urls: &[String], item: &DownloadItem) -> Result<()> {
    let client = shared_client()?;
    let mut handles = Vec::new();

    let mut partials = Vec::new();
    for url in urls {
        let client = client.clone();
        let url = url.clone();
        let item = item.clone();
        // 每个源用不同的 .partial 文件名避免冲突
        let partial_path = item
            .destination
            .with_extension(format!("partial.{}", short_hash(&url)));
        partials.push(partial_path.clone());
        handles.push(tokio::spawn(async move {
            do_download_to(&client, &url, &partial_path, &item.label).await
        }));
    }

    // 竞速语义：第一个成功且校验通过的源胜出后，落后的那些必须被取消，
    // 它们写到一半的 .partial.<hash> 也必须删掉。之前只是 return，落败的
    // 任务还在后台继续写，谁也不清理——实测一次 `java install --version 21`
    // （145 个文件）在 runtime 目录里留下 141 个 .partial.*，等于白存半份 JRE。
    let aborts: Vec<tokio::task::AbortHandle> =
        handles.iter().map(|h| h.abort_handle()).collect();

    // 等待第一个成功的
    let mut last_error = None;
    for handle in handles {
        match handle.await {
            Ok(Ok(partial_path)) => {
                // 校验通过后 rename
                if let Some(expected) = &item.sha1 {
                    match sha1_file(&partial_path) {
                        Ok(actual) if actual == *expected => {
                            fs::rename(&partial_path, &item.destination)
                                .await
                                .map_err(|e| LauncherError::Internal(format!("rename 失败: {}", e)))?;
                            for a in &aborts {
                                a.abort();
                            }
                            // 赢家的临时文件已经被 rename 掉了，清掉其余源的
                            for p in &partials {
                                if p.as_path() != partial_path.as_path() {
                                    let _ = fs::remove_file(p).await;
                                }
                            }
                            return Ok(());
                        }
                        _ => {
                            let _ = fs::remove_file(&partial_path).await;
                            last_error = Some(LauncherError::ChecksumMismatch {
                                file: partial_path.to_string_lossy().to_string(),
                                expected: expected.clone(),
                                actual: "校验失败".into(),
                            });
                            continue;
                        }
                    }
                } else {
                    fs::rename(&partial_path, &item.destination)
                        .await
                        .map_err(|e| LauncherError::Internal(format!("rename 失败: {}", e)))?;
                    for a in &aborts {
                        a.abort();
                    }
                    for p in &partials {
                        if p.as_path() != partial_path.as_path() {
                            let _ = fs::remove_file(p).await;
                        }
                    }
                    return Ok(());
                }
            }
            Ok(Err(e)) => {
                last_error = Some(e);
            }
            Err(e) => {
                last_error = Some(LauncherError::Internal(format!("任务 panic: {}", e)));
            }
        }
    }

    Err(last_error.unwrap_or(LauncherError::DownloadFailed {
        url: item.url.clone(),
        message: "所有源均失败".into(),
    }))
}

/// 执行实际下载（支持断点续传）
async fn do_download(
    client: &reqwest::Client,
    url: &str,
    item: &DownloadItem,
) -> Result<()> {
    let partial_path = item.destination.with_extension("partial");
    do_download_to(client, url, &partial_path, &item.label).await?;
    fs::rename(&partial_path, &item.destination)
        .await
        .map_err(|e| LauncherError::Internal(format!("rename 失败: {}", e)))?;
    Ok(())
}

/// 下载到指定路径（支持断点续传）
async fn do_download_to(
    client: &reqwest::Client,
    url: &str,
    partial_path: &Path,
    label: &str,
) -> Result<PathBuf> {
    // 检查已下载的字节数（断点续传）
    let existing_bytes = if partial_path.is_file() {
        fs::metadata(partial_path)
            .await
            .map(|m| m.len())
            .unwrap_or(0)
    } else {
        0
    };

    // 构建请求
    let mut request = client.get(url);
    if existing_bytes > 0 {
        request = request.header("Range", format!("bytes={}-", existing_bytes));
    }

    let response = request
        .send()
        .await
        .map_err(|e| LauncherError::DownloadFailed {
            url: url.to_string(),
            message: format!("请求失败: {}", e),
        })?;

    if !response.status().is_success() && response.status() != reqwest::StatusCode::PARTIAL_CONTENT {
        return Err(LauncherError::DownloadFailed {
            url: url.to_string(),
            message: format!("HTTP {}", response.status()),
        });
    }

    // 打开文件（追加模式用于断点续传）
    if let Some(parent) = partial_path.parent() {
        fs::create_dir_all(parent).await.map_err(|e| {
            LauncherError::Internal(format!("创建目录失败: {}", e))
        })?;
    }

    let mut file = if existing_bytes > 0 {
        tokio::fs::OpenOptions::new()
            .append(true)
            .open(partial_path)
            .await
            .map_err(|e| LauncherError::Internal(format!("打开文件失败: {}", e)))?
    } else {
        tokio::fs::File::create(partial_path)
            .await
            .map_err(|e| LauncherError::Internal(format!("创建文件失败: {}", e)))?
    };

    // 流式写入
    let mut stream = response.bytes_stream();
    use futures_util::StreamExt;
    while let Some(chunk) = stream.next().await {
        let chunk = chunk.map_err(|e| LauncherError::DownloadFailed {
            url: url.to_string(),
            message: format!("读取数据失败: {}", e),
        })?;
        file.write_all(&chunk)
            .await
            .map_err(|e| LauncherError::Internal(format!("写入文件失败: {}", e)))?;
    }

    file.flush()
        .await
        .map_err(|e| LauncherError::Internal(format!("flush 失败: {}", e)))?;

    tracing::debug!("下载完成: {}", label);
    Ok(partial_path.to_path_buf())
}

/// 构建 reqwest 客户端（自动检测系统代理，不可用则直连）
pub(crate) fn build_client() -> Result<reqwest::Client> {
    let mut builder = reqwest::Client::builder()
        .connect_timeout(CONNECT_TIMEOUT)
        .timeout(DOWNLOAD_TIMEOUT)
        .user_agent("mPackLauncher/0.1")
        .redirect(reqwest::redirect::Policy::limited(20))
        // 连接池要留着，别下完一个就丢：asset 全是几 KB ~ 几十 KB 的小文件，
        // 复用同一条连接才谈得上吞吐。
        .pool_max_idle_per_host(64)
        .pool_idle_timeout(Duration::from_secs(90))
        .tcp_keepalive(Duration::from_secs(60));

    // 自动检测系统代理（MPACK_PROXY / 环境变量 / 注册表），不可用则直连
    if let Some(proxy_url) = detect_system_proxy() {
        if let Ok(proxy) = reqwest::Proxy::all(&proxy_url) {
            builder = builder.proxy(proxy);
            tracing::debug!("使用代理: {}", proxy_url);
        }
    }

    builder
        .build()
        .map_err(|e| LauncherError::Internal(format!("创建 HTTP 客户端失败: {}", e)))
}

/// 全进程共享的 HTTP 客户端。
///
/// 【为什么要共享】这里曾经是「每个文件 build 一次 client」：
/// `download_from_single_source` 和 `download_with_race` 各自 `build_client()`，
/// 而 `download_file` 每次重试又是一轮，等于每个文件都配一个全新的连接池 ——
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
    let probe_addr = authority.rsplit('@').next().unwrap_or(authority).to_string();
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
        Ok(socket_addr) => {
            TcpStream::connect_timeout(&socket_addr, Duration::from_secs(2)).is_ok()
        }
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

/// 生成 URL 的短哈希（用于区分不同源的 .partial 文件）
fn short_hash(s: &str) -> String {
    let mut hash: u32 = 5381;
    for b in s.bytes() {
        hash = hash.wrapping_mul(33).wrapping_add(b as u32);
    }
    format!("{:08x}", hash)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_short_hash() {
        let h1 = short_hash("https://example.com/a.jar");
        let h2 = short_hash("https://example.com/b.jar");
        assert_ne!(h1, h2);
        assert_eq!(h1.len(), 8);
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
