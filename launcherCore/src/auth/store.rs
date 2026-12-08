//! 凭证存储：基于 keyring 的安全存储
//!
//! 存储 Minecraft 账号的 access_token / refresh_token / username / uuid。
//! Windows 使用 Credential Manager、macOS 使用 Keychain。其他系统的离线启动仍可用。

use serde::{Deserialize, Serialize};

use crate::error::LauncherError;
use crate::Result;

const KEYRING_SERVICE: &str = "mPackLauncher";

/// 存储的账号凭证
#[derive(Clone, Serialize, Deserialize)]
pub struct StoredAccount {
    /// 用户名（Minecraft 玩家名）
    pub username: String,
    /// Minecraft UUID（无连字符格式）
    pub uuid: String,
    /// Minecraft access token
    pub access_token: String,
    /// 微软 refresh token（用于刷新 access token）
    pub refresh_token: Option<String>,
    /// 账号类型（microsoft / offline）
    pub account_type: String,
}

impl StoredAccount {
    /// 创建微软账号凭证
    pub fn microsoft(
        username: impl Into<String>,
        uuid: impl Into<String>,
        access_token: impl Into<String>,
        refresh_token: impl Into<String>,
    ) -> Self {
        Self {
            username: username.into(),
            uuid: uuid.into(),
            access_token: access_token.into(),
            refresh_token: Some(refresh_token.into()),
            account_type: "microsoft".to_string(),
        }
    }

    /// 创建离线账号凭证
    pub fn offline(username: impl Into<String>, uuid: impl Into<String>) -> Self {
        Self {
            username: username.into(),
            uuid: uuid.into(),
            access_token: String::new(),
            refresh_token: None,
            account_type: "offline".to_string(),
        }
    }
}

pub fn ensure_credential_store_supported() -> Result<()> {
    if cfg!(any(windows, target_os = "macos")) {
        Ok(())
    } else {
        Err(LauncherError::AuthFailed(
            "此平台未启用系统凭据存储，可使用离线启动".into(),
        ))
    }
}

/// 保存账号凭证到 keyring
pub fn save_account(account: &StoredAccount) -> Result<()> {
    ensure_credential_store_supported()?;
    let entry = keyring::Entry::new(KEYRING_SERVICE, &account.username)
        .map_err(|e| LauncherError::Internal(format!("keyring 创建失败: {e}")))?;

    let json = serde_json::to_string(account)
        .map_err(|e| LauncherError::Internal(format!("序列化凭证失败: {e}")))?;

    entry
        .set_password(&json)
        .map_err(|e| LauncherError::Internal(format!("keyring 写入失败: {e}")))?;

    tracing::info!(
        "账号凭证已保存: {} ({})",
        account.username,
        account.account_type
    );
    Ok(())
}

/// 从 keyring 加载指定用户名的账号凭证
pub fn load_account(username: &str) -> Result<Option<StoredAccount>> {
    ensure_credential_store_supported()?;
    let entry = keyring::Entry::new(KEYRING_SERVICE, username)
        .map_err(|e| LauncherError::Internal(format!("keyring 创建失败: {e}")))?;

    match entry.get_password() {
        Ok(json) => {
            let account: StoredAccount = serde_json::from_str(&json)
                .map_err(|e| LauncherError::Internal(format!("解析凭证失败: {e}")))?;
            Ok(Some(account))
        }
        Err(keyring::Error::NoEntry) => Ok(None),
        Err(e) => Err(LauncherError::Internal(format!("keyring 读取失败: {e}"))),
    }
}

/// 删除指定用户名的账号凭证
pub fn delete_account(username: &str) -> Result<bool> {
    ensure_credential_store_supported()?;
    let entry = keyring::Entry::new(KEYRING_SERVICE, username)
        .map_err(|e| LauncherError::Internal(format!("keyring 创建失败: {e}")))?;

    match entry.delete_credential() {
        Ok(()) => {
            tracing::info!("账号凭证已删除: {}", username);
            Ok(true)
        }
        Err(keyring::Error::NoEntry) => Ok(false),
        Err(e) => Err(LauncherError::Internal(format!("keyring 删除失败: {e}"))),
    }
}

/// 列出所有已保存的账号用户名
///
/// 注意：keyring crate 不支持枚举所有条目，此函数返回空列表。
/// 实际使用中，应在本地配置文件中记录已登录的用户名列表。
pub fn list_accounts() -> Result<Vec<String>> {
    // keyring 不支持枚举，返回空
    // 调用方应维护一个本地的账号列表配置
    Ok(Vec::new())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_stored_account_serialization() {
        let account = StoredAccount::offline("TestPlayer", "abc123");
        let json = serde_json::to_string(&account).unwrap();
        let parsed: StoredAccount = serde_json::from_str(&json).unwrap();
        assert_eq!(parsed.username, "TestPlayer");
        assert_eq!(parsed.uuid, "abc123");
        assert_eq!(parsed.account_type, "offline");
    }

    #[test]
    fn test_microsoft_account() {
        let account = StoredAccount::microsoft("Player", "uuid", "access", "refresh");
        assert_eq!(account.account_type, "microsoft");
        assert_eq!(account.refresh_token.as_deref(), Some("refresh"));
    }

    #[cfg(any(windows, target_os = "macos"))]
    #[test]
    fn keyring_process_fixture_helper() {
        let Ok(username) = std::env::var("MPACK_CREDENTIAL_FIXTURE_USER") else {
            return;
        };
        let id = username
            .strip_prefix("mpack-credential-fixture-")
            .and_then(|value| uuid::Uuid::parse_str(value).ok())
            .expect("fixture helper safeguards the credential namespace");
        let token = format!("synthetic-access-{id}");
        let refresh = format!("synthetic-refresh-{id}");
        match std::env::var("MPACK_CREDENTIAL_FIXTURE_OPERATION").as_deref() {
            Ok("write") => {
                assert!(load_account(&username)
                    .expect("fixture preflight")
                    .is_none());
                let account =
                    StoredAccount::microsoft(&username, "synthetic-uuid", &token, &refresh);
                save_account(&account).expect("save unique fixture");
            }
            Ok("read") => {
                let account = load_account(&username)
                    .expect("read fixture")
                    .expect("fixture available");
                assert!(account.username == username && account.access_token == token);
                assert!(account.refresh_token.as_deref() == Some(refresh.as_str()));
            }
            Ok("delete") => {
                let _ = delete_account(&username).expect("delete fixture");
            }
            Ok("absent") => assert!(load_account(&username).expect("verify deletion").is_none()),
            _ => panic!("unknown credential fixture operation"),
        }
    }

    #[cfg(any(windows, target_os = "macos"))]
    fn credential_fixture_process(username: &str, operation: &str) -> std::process::Output {
        std::process::Command::new(std::env::current_exe().expect("test executable"))
            .args([
                "--exact",
                "auth::store::tests::keyring_process_fixture_helper",
            ])
            .env("MPACK_CREDENTIAL_FIXTURE_USER", username)
            .env("MPACK_CREDENTIAL_FIXTURE_OPERATION", operation)
            .output()
            .expect("run isolated keyring subprocess")
    }

    #[cfg(any(windows, target_os = "macos"))]
    #[test]
    #[ignore = "requires opting in to an isolated operating-system credential fixture"]
    fn test_keyring_save_load_delete() {
        let username = format!("mpack-credential-fixture-{}", uuid::Uuid::new_v4());
        struct Cleanup<'a>(&'a str);
        impl Drop for Cleanup<'_> {
            fn drop(&mut self) {
                let _ = credential_fixture_process(self.0, "delete");
            }
        }
        let _cleanup = Cleanup(&username);
        for operation in ["write", "read", "delete", "absent"] {
            let result = credential_fixture_process(&username, operation);
            assert!(
                result.status.success(),
                "credential fixture {operation} failed ({})",
                result.status
            );
        }
    }
}
