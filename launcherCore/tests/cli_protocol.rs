use serde_json::Value;
use std::process::Command;

fn invoke(args: &[&str]) -> (bool, Vec<Value>) {
    let output = Command::new(env!("CARGO_BIN_EXE_mpack-launcher"))
        .args(args)
        .env_remove("MPACK_MICROSOFT_CLIENT_ID")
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
