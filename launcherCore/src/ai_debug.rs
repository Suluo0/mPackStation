use std::fs::{self, OpenOptions};
use std::io::Write;
use std::path::{Path, PathBuf};

use mpack_launcher::error::LauncherError;
use serde_json::{json, Value};
use uuid::Uuid;

pub struct DebugSession {
    pub id: Uuid,
    directory: PathBuf,
    staged_jar: PathBuf,
    bridge: Vec<u8>,
}

impl DebugSession {
    pub fn prepare(instance: &Path, version: &str) -> Result<Self, LauncherError> {
        if version.is_empty() || version.contains(['/', '\\', ':']) || matches!(version, "." | "..")
        {
            return Err(LauncherError::InvalidArgument(
                "Invalid Minecraft version ID".into(),
            ));
        }
        let metadata: Value = serde_json::from_slice(
            &fs::read(
                instance
                    .join("versions")
                    .join(version)
                    .join(format!("{version}.json")),
            )
            .map_err(|error| {
                LauncherError::LaunchFailed(format!("Read AI debug version metadata: {error}"))
            })?,
        )
        .map_err(|error| {
            LauncherError::InvalidArgument(format!("Invalid version metadata: {error}"))
        })?;
        let game_args = metadata["arguments"]["game"].as_array();
        let option = |name: &str| {
            game_args
                .into_iter()
                .flatten()
                .collect::<Vec<_>>()
                .windows(2)
                .find_map(|pair| {
                    (pair[0].as_str() == Some(name))
                        .then(|| pair[1].as_str())
                        .flatten()
                })
        };
        let neoforge = option("--fml.neoForgeVersion")
            .is_some_and(|version| version.starts_with("21.1."))
            && option("--fml.mcVersion").or_else(|| metadata["inheritsFrom"].as_str())
                == Some("1.21.1");
        if !neoforge {
            return Err(LauncherError::InvalidArgument(
                "AI debugging requires a Minecraft 1.21.1 NeoForge instance".into(),
            ));
        }

        let executable = std::env::current_exe()?;
        let bridge_path = std::env::var_os("MPACK_AI_BRIDGE_JAR")
            .map(PathBuf::from)
            .unwrap_or_else(|| executable.with_file_name("mpack-ai-bridge.jar"));
        let bridge = fs::read(&bridge_path).map_err(|error| {
            LauncherError::LaunchFailed(format!(
                "Cannot read AI debug bridge {}: {error}",
                bridge_path.display()
            ))
        })?;
        if !bridge.starts_with(b"PK\x03\x04") {
            return Err(LauncherError::LaunchFailed(
                "AI debug bridge is not a JAR".into(),
            ));
        }

        let instance = instance.canonicalize().map_err(|error| {
            LauncherError::LaunchFailed(format!("Resolve AI debug instance: {error}"))
        })?;
        let game_directory = mpack_launcher::install::instance_game_directory(&instance, version)?;
        let mods = game_directory.join("mods");
        fs::create_dir_all(&mods).map_err(|error| {
            LauncherError::LaunchFailed(format!("Create AI debug mods directory: {error}"))
        })?;
        if mods.canonicalize().map_err(|error| {
            LauncherError::LaunchFailed(format!("Resolve AI debug mods directory: {error}"))
        })? != mods
        {
            return Err(LauncherError::UnsafePath(
                "AI debug mods directory must belong to the selected instance".into(),
            ));
        }
        let id = Uuid::new_v4();
        let root = session_root()?;
        fs::create_dir_all(&root).map_err(|error| {
            LauncherError::LaunchFailed(format!("Create AI debug session root: {error}"))
        })?;
        let directory = root.join(id.to_string());
        create_session_directory(&directory).map_err(|error| {
            LauncherError::LaunchFailed(format!("Create AI debug session: {error}"))
        })?;
        let staged_jar = mods.join("mpack-ai-bridge.jar");
        let mut staged = match OpenOptions::new()
            .write(true)
            .create_new(true)
            .open(&staged_jar)
        {
            Ok(file) => file,
            Err(error) => {
                let _ = fs::write(directory.join("closed"), []);
                return Err(LauncherError::LaunchFailed(format!(
                    "Cannot stage AI debug bridge: {error}"
                )));
            }
        };
        if let Err(error) = staged.write_all(&bridge) {
            drop(staged);
            let _ = fs::remove_file(&staged_jar);
            let _ = fs::write(directory.join("closed"), []);
            return Err(error.into());
        }
        drop(staged);
        let session = Self {
            id,
            directory,
            staged_jar,
            bridge,
        };
        let config = json!({
            "sessionId": id.to_string(),
            "instance": instance,
            "launcherPid": std::process::id(),
            "token": format!("{}{}", Uuid::new_v4().simple(), Uuid::new_v4().simple())
        });
        fs::write(session.directory.join("session.json"), config.to_string())?;
        Ok(session)
    }

    pub fn jvm_option(&self) -> String {
        format!("-Dmpack.aiSession={}", self.directory.display())
    }

    pub fn started(&self, pid: u32) {
        if let Err(error) = fs::write(self.directory.join("pid"), pid.to_string()) {
            tracing::warn!(%error, "Could not record AI debug game PID");
        }
    }
}

impl Drop for DebugSession {
    fn drop(&mut self) {
        let _ = fs::write(self.directory.join("closed"), []);
        let _ = fs::remove_file(self.directory.join("session.json"));
        if fs::read(&self.staged_jar).is_ok_and(|content| content == self.bridge) {
            if let Err(error) = fs::remove_file(&self.staged_jar) {
                tracing::warn!(%error, "Could not clean up the staged AI debug bridge");
            }
        }
    }
}

fn create_session_directory(path: &Path) -> std::io::Result<()> {
    #[cfg(unix)]
    {
        use std::os::unix::fs::DirBuilderExt;
        fs::DirBuilder::new().mode(0o700).create(path)
    }
    #[cfg(not(unix))]
    {
        fs::create_dir(path)
    }
}

fn session_root() -> Result<PathBuf, LauncherError> {
    if let Some(root) = std::env::var_os("MPACK_AI_DEBUG_DIR") {
        let root = PathBuf::from(root);
        if !root.is_absolute() {
            return Err(LauncherError::InvalidArgument(
                "MPACK_AI_DEBUG_DIR must be absolute".into(),
            ));
        }
        return Ok(root);
    }
    if let Some(local) = std::env::var_os("LOCALAPPDATA") {
        return Ok(PathBuf::from(local).join("mPackStation").join("ai-debug"));
    }
    std::env::var_os("HOME")
        .map(|home| PathBuf::from(home).join(".local/state/mpackstation/ai-debug"))
        .ok_or_else(|| {
            LauncherError::LaunchFailed("Cannot locate the local AI debug session directory".into())
        })
}
