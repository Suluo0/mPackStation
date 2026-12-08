//! 并发下载调度：assets 高并发 / libraries 中并发

use std::sync::Arc;

use futures_util::stream::{FuturesUnordered, StreamExt};
use tokio::sync::Semaphore;

use super::item::DownloadItem;
use super::mirror::Mirror;

/// 下载文件类型（决定使用哪个并发组）
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum DownloadGroup {
    /// 资源文件（assets），高并发
    Assets,
    /// 支持库（libraries），中并发
    Libraries,
    /// 其他（client.jar 等），中并发
    Other,
}

/// assets 组并发上限。
///
/// asset 是「几千个几 KB ~ 几十 KB 的小文件」，整批的耗时由**单文件延迟**决定，
/// 不是带宽：实测单文件冷启动 ~1.4s、连接复用后 ~0.05s，而文件本身只有 16KB。
/// 换句话说并发度直接等于吞吐。一个 1.21.1 实例的 assets 索引里有 3911 个对象 /
/// 787MB，给 8 路的话光是「等延迟」就要十几分钟。
///
/// 这两个值曾经和模块头注释对不上：注释写 32/16，代码里却是 8/4，
/// 而 `concurrency_info()` 又把 8/4 写死了一遍（构造器改了它也不会跟着变）。
/// 现在常量、信号量、`concurrency_info()` 单一来源。
const ASSETS_CONCURRENCY: usize = 32;
/// libraries 组并发上限。库文件普遍几百 KB ~ 几 MB，是带宽型而非延迟型，
/// 给太高只是白白抢 assets 的带宽。
const LIBRARIES_CONCURRENCY: usize = 16;
/// Bound the number of admitted futures as well as the number holding permits.
const MAX_ADMITTED_DOWNLOADS: usize = ASSETS_CONCURRENCY + LIBRARIES_CONCURRENCY;

/// 并发下载器
pub struct ConcurrentDownloader {
    /// assets 组信号量（32 并发）
    assets_sem: Arc<Semaphore>,
    /// libraries 组信号量（16 并发）
    libraries_sem: Arc<Semaphore>,
    /// 镜像模式
    mirror: Mirror,
    instance_owner: Option<Arc<dyn Send + Sync>>,
}

impl ConcurrentDownloader {
    /// 创建新的并发下载器
    pub fn new(mirror: Mirror) -> Self {
        Self {
            assets_sem: Arc::new(Semaphore::new(ASSETS_CONCURRENCY)),
            libraries_sem: Arc::new(Semaphore::new(LIBRARIES_CONCURRENCY)),
            mirror,
            instance_owner: None,
        }
    }

    pub(crate) fn with_instance_owner(mut self, owner: Arc<dyn Send + Sync>) -> Self {
        self.instance_owner = Some(owner);
        self
    }

    /// 并发下载一批文件
    ///
    /// 按 DownloadGroup 分配到不同的并发组。
    /// 全部完成后返回；任何一个失败则返回第一个错误。
    pub async fn download_all(
        &self,
        items: Vec<(DownloadItem, DownloadGroup)>,
    ) -> crate::Result<()> {
        let mut pending = items.into_iter();
        let mut downloads = FuturesUnordered::new();
        let mut first_error = None;
        loop {
            while downloads.len() < MAX_ADMITTED_DOWNLOADS {
                let Some((item, group)) = pending.next() else {
                    break;
                };
                let sem = match group {
                    DownloadGroup::Assets => self.assets_sem.clone(),
                    DownloadGroup::Libraries | DownloadGroup::Other => self.libraries_sem.clone(),
                };
                let mirror = self.mirror;
                let instance_owner = self.instance_owner.clone();
                downloads.push(async move {
                    let _permit = sem.acquire().await.expect("semaphore 不应被关闭");
                    super::cache::download_file_with_owner(&item, mirror, instance_owner).await
                });
            }
            let Some(result) = downloads.next().await else {
                break;
            };
            match result {
                Ok(()) => {}
                Err(e) => {
                    if first_error.is_none() {
                        first_error = Some(e);
                    }
                }
            }
        }

        match first_error {
            Some(e) => Err(e),
            None => Ok(()),
        }
    }

    /// 获取当前并发配置（assets, libraries）。
    ///
    /// 直接报信号量的实际容量，而不是另写一份常量 —— 之前这里硬编码 `(8, 4)`，
    /// 构造器改了就静默说谎。
    pub fn concurrency_info(&self) -> (usize, usize) {
        (
            self.assets_sem.available_permits(),
            self.libraries_sem.available_permits(),
        )
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_concurrency_info() {
        let downloader = ConcurrentDownloader::new(Mirror::Auto);
        let (assets, libs) = downloader.concurrency_info();
        assert_eq!(assets, ASSETS_CONCURRENCY);
        assert_eq!(libs, LIBRARIES_CONCURRENCY);
        // assets 是延迟型的（几千个小文件），必须比带宽型的 libraries 更宽，
        // 反过来的话整批 assets 会被单文件延迟拖死。
        assert!(assets > libs);
    }
}
