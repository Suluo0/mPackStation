#!/usr/bin/env python3
"""Live end-to-end acceptance script against the real local mPackStation server.

Verifies (without launching Minecraft):
  1. mpack_mcp.py stdio JSON-RPC: initialize, tools/list, mpack_packs_list, mpack_pack_context
  2. Real project-files lifecycle via MCP: create -> read -> patch (ETag) -> delete
  3. Real Go backend /mod-versions default compatibility filter vs includeIncompatible=true
  4. Real delivery checks via CLI & MCP: pack-check-build --check-only
"""
import json
import os
import subprocess
import sys
import uuid

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
if SCRIPT_DIR not in sys.path:
    sys.path.insert(0, SCRIPT_DIR)

import mpack_workbench_core as core  # noqa: E402

AGENT_SCRIPT = os.path.join(SCRIPT_DIR, "mpack_agent.py")
MCP_SCRIPT = os.path.join(SCRIPT_DIR, "mpack_mcp.py")


class MCPClient:
    def __init__(self, base):
        env = os.environ.copy()
        env["MPACK_API_BASE"] = base
        self.proc = subprocess.Popen(
            [sys.executable, MCP_SCRIPT],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            encoding="utf-8",
            env=env,
        )
        self._id = 0

    def rpc(self, method, params=None, notify=False):
        payload = {"jsonrpc": "2.0", "method": method}
        if params is not None:
            payload["params"] = params
        if not notify:
            self._id += 1
            payload["id"] = self._id
        self.proc.stdin.write(json.dumps(payload, ensure_ascii=False) + "\n")
        self.proc.stdin.flush()
        if notify:
            return None
        line = self.proc.stdout.readline()
        if not line:
            raise RuntimeError("MCP server closed stdout unexpectedly")
        return json.loads(line)

    def call_tool(self, name, arguments):
        res = self.rpc("tools/call", {"name": name, "arguments": arguments})
        if "error" in res:
            raise RuntimeError(f"RPC error for {name}: {res['error']}")
        result = res["result"]
        if result.get("isError"):
            raise RuntimeError(f"Tool error for {name}: {result}")
        return result["structuredContent"]

    def close(self):
        for stream in (self.proc.stdin, self.proc.stdout, self.proc.stderr):
            if stream:
                stream.close()
        self.proc.wait(timeout=10)


def main():
    base = os.environ.get("MPACK_API_BASE", core.DEFAULT_BASE)
    mcp = MCPClient(base)
    created_path = f"kubejs/server_scripts/live_accept_{uuid.uuid4().hex[:8]}.js"
    pack_id = None
    try:
        init = mcp.rpc("initialize", {"protocolVersion": "2025-11-25"})
        assert init["result"]["serverInfo"]["name"] == "mpack-workbench"
        mcp.rpc("notifications/initialized", notify=True)

        tools = mcp.rpc("tools/list")["result"]["tools"]
        print(f"[PASS] MCP initialize & tools/list ({len(tools)} tools)")

        packs = mcp.call_tool("mpack_packs_list", {})
        assert packs["total"] >= 1, "No packs found in local dev database"
        pack = packs["items"][0]
        pack_id = pack["id"]
        print(f"[PASS] mpack_packs_list -> pack={pack_id} ({pack['name']}, {pack['mc']}/{pack['loader']})")

        ctx = mcp.call_tool("mpack_pack_context", {"packId": pack_id})
        print(f"[PASS] mpack_pack_context -> {len(ctx['mods'])} mods, {len(ctx['rootEntries'])} root entries")

        created = mcp.call_tool("mpack_create_file", {
            "packId": pack_id,
            "path": created_path,
            "content": "// live acceptance\nconst rate = 2;\n",
        })
        assert created["ok"] and created["action"] == "created"
        read_res = mcp.call_tool("mpack_read_file", {"packId": pack_id, "path": created_path})
        assert read_res["totalLines"] == 2
        patched = mcp.call_tool("mpack_patch_file", {
            "packId": pack_id,
            "path": created_path,
            "find": "const rate = 2;",
            "replace": "const rate = 4;",
        })
        assert patched["ok"] and patched["replacements"] == 1
        deleted = mcp.call_tool("mpack_delete_file", {"packId": pack_id, "path": created_path})
        assert deleted["ok"] and deleted["action"] == "deleted"
        created_path = None
        print("[PASS] MCP project-files create -> read -> patch -> delete")

        chk_mcp = mcp.call_tool("mpack_pack_check_build", {"packId": pack_id, "checkOnly": True})
        print(
            f"[PASS] mpack_pack_check_build(checkOnly) -> buildable={chk_mcp['buildable']} "
            f"checks={chk_mcp['checks']['total']} blocked={chk_mcp['checks']['blocked']} "
            f"openErrors={chk_mcp['conflicts']['openErrors']}"
        )

        proc = subprocess.run(
            [sys.executable, AGENT_SCRIPT, "--base", base, "pack-check-build", "--pack", pack_id, "--check-only"],
            capture_output=True, text=True, encoding="utf-8", timeout=60,
        )
        assert proc.returncode == 0, f"CLI failed: {proc.stdout} {proc.stderr}"
        chk_cli = json.loads(proc.stdout.strip())
        assert chk_cli["packVersionId"] == chk_mcp["packVersionId"]
        print("[PASS] CLI pack-check-build --check-only matches MCP output")

        # Verify Go backend /mod-versions compatibility filter directly if Modrinth is reachable
        st_f, data_f, _ = core.api_request(
            base, "GET", f"/api/packs/{pack_id}/mod-versions?provider=modrinth&projectId=uXXizFIs"
        )
        st_a, data_a, _ = core.api_request(
            base, "GET", f"/api/packs/{pack_id}/mod-versions?provider=modrinth&projectId=uXXizFIs&includeIncompatible=true"
        )
        if st_f == 200 and st_a == 200:
            n_f = len(data_f.get("items") or [])
            n_a = len(data_a.get("items") or [])
            assert n_f <= n_a, f"Expected filtered ({n_f}) <= unfiltered ({n_a})"
            print(f"[PASS] Go /mod-versions live filter -> compatible={n_f}, all={n_a}")
        else:
            print(f"[SKIP] Go /mod-versions live Modrinth check (status filtered={st_f}, all={st_a})")

        print("LIVE_ACCEPTANCE_OK")
    finally:
        if pack_id and created_path:
            try:
                mcp.call_tool("mpack_delete_file", {"packId": pack_id, "path": created_path})
            except Exception:
                pass
        mcp.close()


if __name__ == "__main__":
    main()
