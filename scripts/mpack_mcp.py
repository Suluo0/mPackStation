#!/usr/bin/env python3
"""mpack_mcp.py - Native stdio MCP server for the mPackStation workbench.

Provides MCP tools directly backed by mpack_workbench_core (no CLI shelling),
coexisting independently alongside scripts/mpack_agent.py and the existing
in-game debug MCP (launcherCore/ai-debug/mcp_server.py).
"""
import json
import os
import sys

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
if SCRIPT_DIR not in sys.path:
    sys.path.insert(0, SCRIPT_DIR)

import mpack_workbench_core as core  # noqa: E402

SUPPORTED_PROTOCOLS = ("2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05")
PACK_ID = {"type": "string", "minLength": 1}
NON_EMPTY_STR = {"type": "string", "minLength": 1}
PROVIDER_ENUM = {"type": "string", "enum": ["modrinth", "curseforge"]}

TOOL_SPECS = {
    "mpack_packs_list": (
        "List all modpacks in the local mPackStation workbench with their id, MC version, loader, and pack version.",
        {},
        [],
    ),
    "mpack_pack_context": (
        "Read compact metadata, installed mod list, and root workspace entries for a modpack.",
        {"packId": PACK_ID},
        ["packId"],
    ),
    "mpack_find_files": (
        "Search or list project files inside a modpack by optional directory prefix and path substring.",
        {
            "packId": PACK_ID,
            "prefix": {"type": "string"},
            "q": {"type": "string"},
            "limit": {"type": "integer", "minimum": 1, "maximum": 200},
        },
        ["packId"],
    ),
    "mpack_read_file": (
        "Read a bounded line range of a project file and return its ETag revision.",
        {
            "packId": PACK_ID,
            "path": NON_EMPTY_STR,
            "start": {"type": "integer", "minimum": 1},
            "end": {"type": "integer", "minimum": 0},
        },
        ["packId", "path"],
    ),
    "mpack_create_file": (
        "Create a new project file (KubeJS script, datapack JSON, config, quest), auto-creating parent folders and validating JSON.",
        {
            "packId": PACK_ID,
            "path": NON_EMPTY_STR,
            "content": {"type": "string"},
        },
        ["packId", "path", "content"],
    ),
    "mpack_patch_file": (
        "Surgically replace text in an existing project file with ETag optimistic locking and return a compact unified diff.",
        {
            "packId": PACK_ID,
            "path": NON_EMPTY_STR,
            "find": NON_EMPTY_STR,
            "replace": {"type": "string"},
            "all": {"type": "boolean"},
        },
        ["packId", "path", "find", "replace"],
    ),
    "mpack_delete_file": (
        "Delete an existing project file from a modpack.",
        {
            "packId": PACK_ID,
            "path": NON_EMPTY_STR,
        },
        ["packId", "path"],
    ),
    "mpack_mod_search": (
        "Search compatible mods for a modpack across Modrinth and/or CurseForge.",
        {
            "packId": PACK_ID,
            "q": NON_EMPTY_STR,
            "provider": {"type": "string", "enum": ["", "modrinth", "curseforge"]},
            "limit": {"type": "integer", "minimum": 1, "maximum": 50},
        },
        ["packId", "q"],
    ),
    "mpack_mod_versions": (
        "List versions of a mod project filtered by the pack's MC version and loader by default.",
        {
            "packId": PACK_ID,
            "provider": PROVIDER_ENUM,
            "projectId": NON_EMPTY_STR,
            "limit": {"type": "integer", "minimum": 1, "maximum": 50},
            "includeIncompatible": {"type": "boolean"},
        },
        ["packId", "provider", "projectId"],
    ),
    "mpack_mod_add": (
        "Add a mod to a modpack (auto-selecting the newest compatible release if versionId is omitted; supports dryRun).",
        {
            "packId": PACK_ID,
            "provider": PROVIDER_ENUM,
            "projectId": NON_EMPTY_STR,
            "versionId": {"type": "string"},
            "dryRun": {"type": "boolean"},
        },
        ["packId", "provider", "projectId"],
    ),
    "mpack_mod_remove": (
        "Remove an installed mod from a modpack by its pack modId.",
        {
            "packId": PACK_ID,
            "modId": NON_EMPTY_STR,
        },
        ["packId", "modId"],
    ),
    "mpack_recipe_search": (
        "Search recipes in a modpack's mounted resource catalog.",
        {
            "packId": PACK_ID,
            "q": NON_EMPTY_STR,
            "limit": {"type": "integer", "minimum": 1, "maximum": 50},
        },
        ["packId", "q"],
    ),
    "mpack_recipe_get": (
        "Read the recipe override payload for a recipe ID in a modpack.",
        {
            "packId": PACK_ID,
            "recipeId": NON_EMPTY_STR,
        },
        ["packId", "recipeId"],
    ),
    "mpack_pack_check_build": (
        "Run conflict check and server delivery checks for a modpack, and build a .mrpack artifact unless blocked or checkOnly=true.",
        {
            "packId": PACK_ID,
            "versionId": {"type": "string"},
            "version": {"type": "string"},
            "channel": {"type": "string", "enum": ["draft", "release"]},
            "exportDir": {"type": "string"},
            "checkOnly": {"type": "boolean"},
        },
        ["packId"],
    ),
}


def build_tools():
    tools = []
    for name, (desc, props, req) in TOOL_SPECS.items():
        tools.append({
            "name": name,
            "description": desc,
            "inputSchema": {
                "type": "object",
                "properties": props,
                "required": req,
                "additionalProperties": False,
            },
        })
    return tools


TOOLS = build_tools()


def validate_arguments(name, arguments):
    if name not in TOOL_SPECS:
        raise ValueError(f"Unknown tool: {name}")
    if not isinstance(arguments, dict):
        raise ValueError(f"{name}: arguments must be a JSON object.")
    _, props, req = TOOL_SPECS[name]
    missing = [k for k in req if k not in arguments]
    unexpected = [k for k in arguments if k not in props]
    if missing or unexpected:
        parts = []
        if missing:
            parts.append("missing " + ", ".join(sorted(missing)))
        if unexpected:
            parts.append("unexpected " + ", ".join(sorted(unexpected)))
        raise ValueError(f"{name}: {'; '.join(parts)}. Accepted parameters: {', '.join(props)}.")


def call_tool(name, arguments, base=None):
    validate_arguments(name, arguments)
    api_base = base or os.environ.get("MPACK_API_BASE", core.DEFAULT_BASE)
    if name == "mpack_packs_list":
        return core.packs_list(api_base)
    if name == "mpack_pack_context":
        return core.pack_context(api_base, arguments["packId"])
    if name == "mpack_find_files":
        return core.find_files(
            api_base,
            arguments["packId"],
            prefix=arguments.get("prefix", ""),
            q=arguments.get("q", ""),
            limit=arguments.get("limit", 40),
        )
    if name == "mpack_read_file":
        return core.read_file(
            api_base,
            arguments["packId"],
            arguments["path"],
            start=arguments.get("start", 1),
            end=arguments.get("end", 0),
        )
    if name == "mpack_create_file":
        return core.create_file(api_base, arguments["packId"], arguments["path"], arguments["content"])
    if name == "mpack_patch_file":
        return core.patch_file(
            api_base,
            arguments["packId"],
            arguments["path"],
            arguments["find"],
            arguments["replace"],
            replace_all=bool(arguments.get("all", False)),
        )
    if name == "mpack_delete_file":
        return core.delete_file(api_base, arguments["packId"], arguments["path"])
    if name == "mpack_mod_search":
        return core.mod_search(
            api_base,
            arguments["packId"],
            arguments["q"],
            provider=arguments.get("provider", ""),
            limit=arguments.get("limit", 6),
        )
    if name == "mpack_mod_versions":
        return core.mod_versions(
            api_base,
            arguments["packId"],
            arguments["provider"],
            arguments["projectId"],
            limit=arguments.get("limit", 5),
            include_incompatible=bool(arguments.get("includeIncompatible", False)),
        )
    if name == "mpack_mod_add":
        return core.mod_add(
            api_base,
            arguments["packId"],
            arguments["provider"],
            arguments["projectId"],
            version=arguments.get("versionId", ""),
            dry_run=bool(arguments.get("dryRun", False)),
        )
    if name == "mpack_mod_remove":
        return core.mod_remove(api_base, arguments["packId"], arguments["modId"])
    if name == "mpack_recipe_search":
        return core.recipe_search(api_base, arguments["packId"], arguments["q"], limit=arguments.get("limit", 8))
    if name == "mpack_recipe_get":
        return core.recipe_get(api_base, arguments["packId"], arguments["recipeId"])
    if name == "mpack_pack_check_build":
        return core.pack_check_build(
            api_base,
            arguments["packId"],
            version_id=arguments.get("versionId", ""),
            version=arguments.get("version", ""),
            channel=arguments.get("channel", "draft"),
            export_dir=arguments.get("exportDir", ""),
            check_only=bool(arguments.get("checkOnly", False)),
        )
    raise ValueError(f"Unknown tool: {name}")


def dispatch(request, base=None):
    method = request.get("method")
    params = request.get("params") or {}
    if method == "initialize":
        version = params.get("protocolVersion")
        if version not in SUPPORTED_PROTOCOLS:
            version = SUPPORTED_PROTOCOLS[0]
        return {
            "protocolVersion": version,
            "capabilities": {"tools": {}},
            "serverInfo": {"name": "mpack-workbench", "version": "0.1.0"},
        }
    if method == "ping":
        return {}
    if method == "tools/list":
        return {"tools": TOOLS}
    if method == "tools/call":
        try:
            name = params["name"]
            payload = call_tool(name, params.get("arguments") or {}, base=base)
            text = json.dumps(payload, ensure_ascii=False, separators=(",", ":"))
            return {"content": [{"type": "text", "text": text}], "structuredContent": payload}
        except core.WorkbenchError as err:
            text = json.dumps(err.payload, ensure_ascii=False, separators=(",", ":"))
            return {"isError": True, "content": [{"type": "text", "text": text}], "structuredContent": err.payload}
        except (OSError, ValueError, KeyError, TypeError, AttributeError) as err:
            return {"isError": True, "content": [{"type": "text", "text": str(err)}]}
    raise NotImplementedError(method)


def main():
    for line in sys.stdin.buffer:
        if not line.strip():
            continue
        try:
            request = json.loads(line)
        except (ValueError, UnicodeError):
            print(json.dumps({"jsonrpc": "2.0", "id": None, "error": {"code": -32700, "message": "Parse error"}}), flush=True)
            continue
        if not isinstance(request, dict):
            print(json.dumps({"jsonrpc": "2.0", "id": None, "error": {"code": -32600, "message": "Invalid request"}}), flush=True)
            continue
        if "id" not in request:
            # JSON-RPC notification (e.g. notifications/initialized)
            continue
        response = {"jsonrpc": "2.0", "id": request["id"]}
        try:
            response["result"] = dispatch(request)
        except NotImplementedError:
            response["error"] = {"code": -32601, "message": "Method not found"}
        print(json.dumps(response, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    main()
