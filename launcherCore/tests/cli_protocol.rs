use serde_json::Value;
use std::process::Command;

fn invoke(args: &[&str]) -> (bool, Vec<Value>) {
    let output = Command::new(env!("CARGO_BIN_EXE_mpack-launcher"))
        .args(args)
        .env_remove("MPACK_MICROSOFT_CLIENT_ID")
        .env_remove("MPACK_LAUNCH_IDENTITY")
        .output()
        .expect("run launcher CLI fixture");
    let events = String::from_utf8(output.stdout)
        .unwrap()
        .lines()
        .map(|line| serde_json::from_str(line).expect("one JSON event per stdout line"))
        .collect();
    (output.status.success(), events)
}

#[test]
fn command_and_validation_failures_each_emit_one_terminal_result() {
    for args in [
        &["auth", "status"][..],
        &["auth", "login", "--provider", "offline"][..],
    ] {
        let (success, events) = invoke(args);
        assert!(!success);
        assert_eq!(events.len(), 1);
        assert_eq!(events[0]["type"], "result");
        assert_eq!(events[0]["success"], false);
        assert_eq!(events[0]["error"], "InvalidArgument");
    }
}

#[test]
fn offline_login_status_and_logout_use_no_credential_storage() {
    for action in ["login", "status", "logout"] {
        let (success, events) = invoke(&[
            "auth",
            action,
            "--username",
            "FixturePlayer",
            "--provider",
            "offline",
        ]);
        assert!(success);
        assert_eq!(events.len(), 1);
        assert_eq!(events[0]["success"], true);
        assert_eq!(events[0]["data"]["provider"], "offline");
        assert_eq!(events[0]["data"]["username"], "FixturePlayer");
        if action == "logout" {
            assert_eq!(events[0]["data"]["removed"], false);
        } else {
            assert_eq!(events[0]["data"]["stored"], false);
        }
    }
}

#[test]
fn microsoft_flow_requires_owned_configuration_before_any_network_request() {
    let (success, events) = invoke(&["auth", "login", "--provider", "microsoft"]);
    assert!(!success);
    assert_eq!(events.len(), 1);
    assert_eq!(events[0]["type"], "result");
    assert_eq!(events[0]["error"], "AuthFailed");
}

#[test]
fn launch_uses_java_metadata_and_emits_only_one_outcome_for_each_invocation() {
    use std::fs;
    use std::path::Path;
    let root = Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("target/test-fixtures")
        .join(uuid::Uuid::new_v4().to_string());
    let version = "fixture-snapshot";
    let profile = root.join("versions").join(version);
    fs::create_dir_all(&profile).unwrap();
    fs::write(
        profile.join(format!("{version}.json")),
        serde_json::to_vec(&serde_json::json!({
            "id": version, "type": "snapshot", "mainClass": "FixtureMain",
            "assets": "fixture", "assetIndex": {"id": "fixture", "sha1": "0000000000000000000000000000000000000000", "size": 0, "totalSize": 0, "url": "https://example.invalid/unused"},
            "libraries": [], "arguments": {"game": [], "jvm": []},
            "javaVersion": {"component": "fixture-runtime", "majorVersion": 21},
        }))
        .unwrap(),
    )
    .unwrap();
    fs::write(
        profile.join(format!("{version}.jar")),
        b"fixture, never opened",
    )
    .unwrap();
    for (major, should_start) in [(0, false), (17, false), (21, true)] {
        #[cfg(windows)]
        let (extension, script) = (
            "cmd",
            format!("@echo off\r\nif \"%~1\"==\"-version\" (\r\n  >&2 echo openjdk version \"{major}.0.1\"\r\n  exit /b 0\r\n)\r\necho fixture launch %*\r\nexit /b 7\r\n"),
        );
        #[cfg(unix)]
        let (extension, script) = (
            "sh",
            format!("#!/bin/sh\nif [ \"$1\" = -version ]; then\n  echo 'openjdk version \"{major}.0.1\"' >&2\n  exit 0\nfi\nprintf 'fixture launch %s\\n' \"$*\"\nexit 7\n"),
        );
        let java = root.join(format!("java-{major}.{extension}"));
        let script = if major == 0 {
            if cfg!(windows) {
                "@exit /b 1\r\n".to_string()
            } else {
                "#!/bin/sh\nexit 1\n".to_string()
            }
        } else {
            script
        };
        fs::write(&java, script).unwrap();
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            fs::set_permissions(&java, fs::Permissions::from_mode(0o700)).unwrap();
        }
        let (success, events) = invoke(&[
            "launch",
            "--wait",
            "--version",
            version,
            "--dir",
            root.to_str().unwrap(),
            "--java",
            java.to_str().unwrap(),
            "--username",
            "FixturePlayer",
            "--game-args=--fixture-option value",
        ]);
        let results: Vec<_> = events
            .iter()
            .filter(|event| event["type"] == "result")
            .collect();
        assert_eq!(results.len(), 1, "{events:?}");
        assert_eq!(success, should_start, "{events:?}");
        assert_eq!(results[0]["success"], should_start, "{events:?}");
        if should_start {
            assert_eq!(results[0]["data"]["managed"], true);
            assert!(
                events.iter().any(|event| event["type"] == "log"
                    && event["line"]
                        .as_str()
                        .is_some_and(|line| line.contains("--fixture-option value"))),
                "{events:?}"
            );
            assert_eq!(events.last().unwrap()["type"], "exit");
            assert_eq!(events.last().unwrap()["code"], 7);
        } else {
            let expected = if major == 0 {
                "JavaProbeFailed"
            } else {
                "JavaVersionIncompatible"
            };
            assert_eq!(results[0]["error"], expected, "{events:?}");
            assert!(!events
                .iter()
                .any(|event| event["type"] == "log" || event["type"] == "exit"));
        }
    }
}
