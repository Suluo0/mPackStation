#!/usr/bin/env python3
"""Offline regression tests for mpack_workbench_core, mpack_agent.py, and mpack_mcp.py.

Uses a local loopback mock HTTP server so no external network or Minecraft
process is ever touched.
"""
import base64
import http.server
import json
import os
import subprocess
import sys
import threading
import unittest
import urllib.parse

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
AGENT_SCRIPT = os.path.join(SCRIPT_DIR, "mpack_agent.py")
MCP_SCRIPT = os.path.join(SCRIPT_DIR, "mpack_mcp.py")


class MockWorkbenchState:
    def __init__(self):
        self.pack_id = "pack-test-1"
        self.files = {}
        self.dirs = set()
        self.conflicts = []
        self.blocked_check = False
        self.versions = [{"id": "ver-1", "version": "0.1.0", "channel": "draft"}]
        self.export_dirs = [{"name": "local-out", "directory": "out"}]
        self.build_calls = []
        self.mod_versions_requests = []
        self.seq = 0

    def next_id(self, prefix):
        self.seq += 1
        return f"{prefix}-{self.seq}"


def make_handler(state: MockWorkbenchState):
    class Handler(http.server.BaseHTTPRequestHandler):
        def log_message(self, fmt, *args):
            return

        def send_json(self, code, payload, extra_headers=None):
            raw = json.dumps(payload, ensure_ascii=False).encode("utf-8")
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(raw)))
            if extra_headers:
                for k, v in extra_headers.items():
                    self.send_header(k, v)
            self.end_headers()
            self.wfile.write(raw)

        def read_json(self):
            length = int(self.headers.get("Content-Length") or "0")
            if length <= 0:
                return {}
            return json.loads(self.rfile.read(length).decode("utf-8"))

        def _dir_entries(self, dir_path):
            prefix = (dir_path.strip("/") + "/") if dir_path else ""
            seen_dirs = set()
            items = []
            for d in sorted(state.dirs):
                if prefix and not d.startswith(prefix):
                    continue
                rest = d[len(prefix):] if prefix else d
                if not rest:
                    continue
                top = rest.split("/", 1)[0]
                full = prefix + top
                if full not in seen_dirs:
                    seen_dirs.add(full)
                    items.append({"kind": "directory", "name": top, "directoryId": full, "entryId": full, "path": full})
            for p, meta in sorted(state.files.items()):
                if prefix and not p.startswith(prefix):
                    continue
                rest = p[len(prefix):] if prefix else p
                if "/" in rest:
                    top = rest.split("/", 1)[0]
                    full = prefix + top
                    if full not in seen_dirs:
                        seen_dirs.add(full)
                        items.append({"kind": "directory", "name": top, "directoryId": full, "entryId": full, "path": full})
                else:
                    items.append({
                        "kind": "file",
                        "name": rest,
                        "entryId": meta["entryId"],
                        "path": p,
                        "size": len(meta["content"].encode("utf-8")),
                        "revision": meta["revision"],
                    })
            return items

        def do_GET(self):
            parsed = urllib.parse.urlparse(self.path)
            path = parsed.path
            qs = urllib.parse.parse_qs(parsed.query)

            if path == "/api/packs":
                return self.send_json(200, {
                    "items": [{
                        "id": state.pack_id,
                        "name": "Test NeoForge Pack",
                        "mcVersion": "1.21.1",
                        "loader": "neoforge",
                        "loaderVersion": "21.1.247",
                        "packVersion": "0.1.0",
                    }]
                })
            if path == f"/api/packs/{state.pack_id}":
                return self.send_json(200, {
                    "id": state.pack_id,
                    "name": "Test NeoForge Pack",
                    "mcVersion": "1.21.1",
                    "loader": "neoforge",
                    "loaderVersion": "21.1.247",
                    "packVersion": "0.1.0",
                })
            if path == f"/api/packs/{state.pack_id}/mods":
                return self.send_json(200, {"items": [{"id": "mod-1", "name": "KubeJS", "slug": "kubejs", "versionNumber": "2101.7"}]})
            if path == f"/api/packs/{state.pack_id}/project-files":
                dir_id = (qs.get("directoryId") or [""])[0]
                return self.send_json(200, {"items": self._dir_entries(dir_id), "next_cursor": None})
            if path.startswith(f"/api/packs/{state.pack_id}/project-files/") and path.endswith("/content"):
                eid = path.split("/")[-2]
                for meta in state.files.values():
                    if meta["entryId"] == eid:
                        raw = meta["content"].encode("utf-8")
                        self.send_response(200)
                        self.send_header("Content-Type", "application/octet-stream")
                        self.send_header("ETag", f'"{meta["revision"]}"')
                        self.send_header("Content-Length", str(len(raw)))
                        self.end_headers()
                        self.wfile.write(raw)
                        return
                return self.send_json(404, {"code": "not_found"})
            if path == f"/api/packs/{state.pack_id}/mod-versions":
                inc = (qs.get("includeIncompatible") or ["false"])[0].lower() in ("true", "1")
                state.mod_versions_requests.append({"includeIncompatible": inc})
                all_versions = [
                    {"id": "v-fabric-26", "versionNumber": "9.0.0-fabric", "gameVersions": ["26.1"], "loaders": ["fabric"]},
                    {"id": "v-neo-1211", "versionNumber": "7.0.3-neoforge", "gameVersions": ["1.21.1"], "loaders": ["neoforge"]},
                ]
                items = all_versions if inc else [all_versions[1]]
                return self.send_json(200, {"items": items, "total": len(items)})
            if path == f"/api/packs/{state.pack_id}/conflicts":
                return self.send_json(200, {"items": state.conflicts, "total": len(state.conflicts)})
            if path == f"/api/packs/{state.pack_id}/versions":
                return self.send_json(200, {"items": state.versions, "total": len(state.versions)})
            if path == "/api/export-dirs":
                return self.send_json(200, {"items": state.export_dirs, "total": len(state.export_dirs)})
            return self.send_json(404, {"code": "not_found", "path": path})

        def do_POST(self):
            parsed = urllib.parse.urlparse(self.path)
            path = parsed.path
            body = self.read_json()

            if path == f"/api/packs/{state.pack_id}/project-files":
                parent = (body.get("parentDirectoryId") or "").strip("/")
                name = body["name"]
                full = f"{parent}/{name}" if parent else name
                if body.get("kind") == "directory":
                    state.dirs.add(full)
                    return self.send_json(201, {"kind": "directory", "name": name, "directoryId": full, "entryId": full, "path": full})
                content = base64.b64decode(body["contentBase64"]).decode("utf-8")
                eid = state.next_id("pfile")
                rev = state.next_id("rev")
                state.files[full] = {"entryId": eid, "content": content, "revision": rev}
                return self.send_json(201, {"entryId": eid, "path": full, "revision": rev})

            if path == f"/api/packs/{state.pack_id}/delivery-checks/run":
                checks = [
                    {"kind": "conflicts", "status": "blocked" if state.blocked_check else "passed", "detail": "gate"},
                    {"kind": "manifest", "status": "passed", "detail": "ok"},
                ]
                return self.send_json(200, {"items": checks})

            if path == f"/api/packs/{state.pack_id}/build":
                state.build_calls.append(body)
                return self.send_json(201, {
                    "artifact": {
                        "id": "art-1",
                        "fileName": "test-pack-0.1.0.mrpack",
                        "kind": "mrpack",
                        "sizeBytes": 1024,
                        "sha256": "abc123",
                    },
                    "sourceFingerprint": "fp-xyz",
                })

            return self.send_json(404, {"code": "not_found", "path": path})

        def do_PUT(self):
            parsed = urllib.parse.urlparse(self.path)
            eid = parsed.path.split("/")[-1]
            body = self.read_json()
            for p, meta in state.files.items():
                if meta["entryId"] == eid:
                    expected = f'"{meta["revision"]}"'
                    if self.headers.get("If-Match") != expected:
                        return self.send_json(412, {"code": "etag_mismatch"})
                    meta["content"] = base64.b64decode(body["contentBase64"]).decode("utf-8")
                    meta["revision"] = state.next_id("rev")
                    return self.send_json(200, {"entryId": eid, "path": p, "revision": meta["revision"]}, {"ETag": f'"{meta["revision"]}"'})
            return self.send_json(404, {"code": "not_found"})

        def do_DELETE(self):
            parsed = urllib.parse.urlparse(self.path)
            eid = parsed.path.split("/")[-1]
            for p, meta in list(state.files.items()):
                if meta["entryId"] == eid:
                    del state.files[p]
                    return self.send_json(200, {"ok": True})
            return self.send_json(404, {"code": "not_found"})

    return Handler


class TestAgentAndMCP(unittest.TestCase):
    def setUp(self):
        self.state = MockWorkbenchState()
        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), make_handler(self.state))
        self.port = self.server.server_address[1]
        self.base = urllib.parse.urlunparse(("http", f"127.0.0.1:{self.port}", "", "", "", ""))
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()

    def run_cli(self, *cli_args):
        cmd = [sys.executable, AGENT_SCRIPT, "--base", self.base, *cli_args]
        proc = subprocess.run(cmd, capture_output=True, text=True, encoding="utf-8", timeout=15)
        return proc.returncode, json.loads(proc.stdout.strip())

    def test_agent_cli_end_to_end(self):
        rc, packs = self.run_cli("packs-list")
        self.assertEqual(rc, 0)
        self.assertEqual(packs["total"], 1)
        self.assertEqual(packs["items"][0]["id"], "pack-test-1")

        rc, created = self.run_cli(
            "create-file", "--pack", "pack-test-1",
            "--path", "kubejs/server_scripts/test.js",
            "--content", "const x = 1;\nconst y = 2;\n",
        )
        self.assertEqual(rc, 0)
        self.assertTrue(created["ok"])

        rc, read_res = self.run_cli("read-file", "--pack", "pack-test-1", "--path", "kubejs/server_scripts/test.js")
        self.assertEqual(rc, 0)
        self.assertEqual(read_res["totalLines"], 2)

        rc, patched = self.run_cli(
            "patch-file", "--pack", "pack-test-1",
            "--path", "kubejs/server_scripts/test.js",
            "--find", "const x = 1;", "--replace", "const x = 42;",
        )
        self.assertEqual(rc, 0)
        self.assertTrue(patched["ok"])

        rc, mod_res = self.run_cli(
            "mod-add", "--pack", "pack-test-1",
            "--provider", "modrinth", "--project", "ferrite", "--dry-run",
        )
        self.assertEqual(rc, 0)
        self.assertEqual(mod_res["versionId"], "v-neo-1211")

        self.state.blocked_check = True
        rc, chk = self.run_cli("pack-check-build", "--pack", "pack-test-1")
        self.assertEqual(rc, 0)
        self.assertFalse(chk["buildable"])
        self.assertEqual(chk["stage"], "check")
        self.assertEqual(len(self.state.build_calls), 0)

        self.state.blocked_check = False
        rc, built = self.run_cli("pack-check-build", "--pack", "pack-test-1")
        self.assertEqual(rc, 0)
        self.assertTrue(built["ok"])
        self.assertEqual(built["stage"], "built")
        self.assertEqual(built["artifact"]["fileName"], "test-pack-0.1.0.mrpack")
        self.assertEqual(len(self.state.build_calls), 1)

    def test_mcp_stdio_protocol_and_tools(self):
        env = os.environ.copy()
        env["MPACK_API_BASE"] = self.base
        proc = subprocess.Popen(
            [sys.executable, MCP_SCRIPT],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            encoding="utf-8",
            env=env,
        )
        try:
            def rpc(payload):
                proc.stdin.write(json.dumps(payload) + "\n")
                proc.stdin.flush()
                if "id" not in payload:
                    return None
                line = proc.stdout.readline()
                return json.loads(line)

            init = rpc({"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-11-25"}})
            self.assertEqual(init["result"]["serverInfo"]["name"], "mpack-workbench")
            rpc({"jsonrpc": "2.0", "method": "notifications/initialized"})

            listed = rpc({"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
            names = {t["name"] for t in listed["result"]["tools"]}
            self.assertIn("mpack_packs_list", names)
            self.assertIn("mpack_pack_check_build", names)
            self.assertIn("mpack_create_file", names)
            self.assertEqual(len(names), 14)

            call_packs = rpc({"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": {"name": "mpack_packs_list", "arguments": {}}})
            self.assertFalse(call_packs["result"].get("isError", False))
            self.assertEqual(call_packs["result"]["structuredContent"]["total"], 1)

            call_build = rpc({
                "jsonrpc": "2.0", "id": 4, "method": "tools/call",
                "params": {"name": "mpack_pack_check_build", "arguments": {"packId": "pack-test-1", "checkOnly": False}},
            })
            self.assertFalse(call_build["result"].get("isError", False))
            self.assertEqual(call_build["result"]["structuredContent"]["stage"], "built")
            self.assertEqual(call_build["result"]["structuredContent"]["artifact"]["id"], "art-1")

            bad_call = rpc({
                "jsonrpc": "2.0", "id": 5, "method": "tools/call",
                "params": {"name": "mpack_read_file", "arguments": {"packId": "pack-test-1"}},
            })
            self.assertTrue(bad_call["result"]["isError"])

            unknown = rpc({"jsonrpc": "2.0", "id": 6, "method": "resources/nonexistent"})
            self.assertEqual(unknown["error"]["code"], -32601)
        finally:
            proc.stdin.close()
            proc.wait(timeout=10)


if __name__ == "__main__":
    unittest.main()
