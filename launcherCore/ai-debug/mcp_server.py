"""Local stdio MCP for Minecraft instances launched by mPackStation in debug mode."""

import json
from datetime import datetime, timezone
import os
from pathlib import Path
import socket
import sys
from uuid import UUID

ROOT = (Path(os.environ["LOCALAPPDATA"]) / "mPackStation" / "ai-debug"
        if "LOCALAPPDATA" in os.environ else Path.home() / ".local/state/mpackstation/ai-debug")
ROOT = Path(os.environ.get("MPACK_AI_DEBUG_DIR", ROOT))
SESSION = {"type": "string", "format": "uuid"}
COORDINATE_SPACE = {"type": "string", "enum": ["gui", "pixel"]}
METHODS = {
    "mc_sessions": ("List live and starting mPackStation debug sessions.", {}, []),
    "mc_status": ("Read whether the selected Minecraft client is ready or in a world.", {}, []),
    "mc_ui": ("Read compact GUI targets, labels and GUI bounds without capturing an image. Use mc_observe for visual verification.",
              {"match": {"type": "string"}, "limit": {"type": "integer", "minimum": 1, "maximum": 200}}, []),
    "mc_observe": ("Get the rendered Minecraft PNG and GUI node tree from the same frame.", {}, []),
    "mc_click": ("Click a node or GUI coordinates. Copy observationId from the latest mc_ui response, then pass nodeId or both x and y. Check lastClick in mc_status.",
                 {"observationId": SESSION, "nodeId": {"type": "string"},
                   "x": {"type": "number"}, "y": {"type": "number"}, "space": COORDINATE_SPACE, "button": {"type": "string", "enum": ["left", "right"]}}, ["observationId"]),
    "mc_hover": ("Move the in-game pointer to a node or coordinates from the latest mc_ui observation.",
                 {"observationId": SESSION, "nodeId": {"type": "string"}, "x": {"type": "number"}, "y": {"type": "number"}, "space": COORDINATE_SPACE}, ["observationId"]),
    "mc_inventory": ("Read item IDs and counts in the current player's inventory.", {}, []),
    "mc_give_test_item": ("Give the local player one item through Minecraft's give command. Requires an integrated world with commands enabled.",
                          {"item": {"type": "string", "maxLength": 200}, "count": {"type": "integer", "minimum": 1, "maximum": 64},
                           "variant": {"type": "string", "enum": ["fully_charged"]}}, ["item"]),
    "mc_stop": ("Leave and stop the selected AI debug client using Minecraft's shutdown path.", {}, []),
}


def describe(name, definition):
    description, properties, required = definition
    if name != "mc_sessions":
        properties = {"sessionId": SESSION, **properties}
        required = ["sessionId", *required]
    schema = {"type": "object", "properties": properties, "required": required, "additionalProperties": False}
    if name in ("mc_click", "mc_hover"):
        schema["oneOf"] = [{"required": ["nodeId"]}, {"required": ["x", "y"]}]
    return {"name": name, "description": description, "inputSchema": schema}


POSITION = {axis: {"type": "integer"} for axis in ("x", "y", "z")}
ITEM = {"type": "string"}
DIRECTION = {"type": "string", "enum": ["up", "down", "north", "south", "east", "west"]}
METHODS.update({
    "mc_recipes": ("Read active recipes from the integrated server. Pass output for an exact item ID (for example minecraft:iron_ingot), or type for a recipe type. Use match to filter recipe IDs.",
                   {"type": {"type": "string"}, "match": {"type": "string"}, "limit": {"type": "integer"}, "output": ITEM}, []),
    "mc_item_probe": ("Read the default stack's current unculled model sprites and optionally check one integrated-server item tag (without #). Tag members are sorted and limited to 256. Custom renderers may have no static sprites.",
                      {"item": ITEM, "tag": ITEM}, ["item"]),
    "mc_environment": ("Set weather and time in the authorized local test world.",
                   {"time": {"type": "integer", "minimum": 0, "maximum": 23999},
                    "weather": {"type": "string", "enum": ["clear", "rain", "thunder"]}}, []),
    "mc_ae2": ("Use native AE2 menus. Pass op=menu to inspect the currently open AE2 screen, or op=grid with x/y/z to inspect a placed network anchor. Other op values perform the named AE2 action.", {
        "op": {"type": "string", "enum": ["menu", "pattern_mode", "pattern_clear", "pattern_fill",
               "pattern_encode", "terminal_entries", "terminal_click", "craft_amount", "craft_start", "grid"]},
        "mode": ITEM, "item": ITEM, "action": {"type": "string", "enum": ["craft", "take", "pick", "deposit"]},
        "count": {"type": "integer", "minimum": 1}, "limit": {"type": "integer", "minimum": 1},
        **POSITION, "face": ITEM, "items": {"type": "array", "items": ITEM},
        "slots": {"type": "array", "items": {"type": "object", "additionalProperties": False,
            "properties": {"role": {"type": "string", "enum": ["crafting", "processing_input", "processing_output"]},
                           "index": {"type": "integer", "minimum": 0}, "item": ITEM,
                           "count": {"type": "integer", "minimum": 1}},
            "required": ["role", "index", "item"]}},
    }, ["op"]),
    "mc_inspect_block": ("Read a loaded block and its real sided item and energy capabilities. Set sides and includeNbt to narrow the response.",
                         {**POSITION, "sides": {"type": "array", "items": DIRECTION, "minItems": 1, "maxItems": 6},
                          "includeNbt": {"type": "boolean"}}, list(POSITION)),
    "mc_menu": ("Read a container. Choose a scope, or pass an item ID to check which active machine slots accept it.",
                {"scope": {"type": "string", "enum": ["all", "machine", "occupied", "overlays"]}, "item": ITEM}, []),
    "mc_slot_click": ("Click a server-synchronized menu slot with the normal inventory packet.",
                      {"containerId": {"type": "integer"}, "slot": {"type": "integer"}, "shift": {"type": "boolean"},
                       "button": {"type": "string", "enum": ["left", "right"]}}, ["containerId", "slot"]),
    "mc_select_item": ("Move a held inventory item to the hotbar if needed and select it.", {"item": ITEM}, ["item"]),
    "mc_interact_block": ("Right-click a reachable block face using normal Minecraft player interaction.",
                          {**POSITION, "face": DIRECTION, "sneak": {"type": "boolean"}}, [*POSITION, "face"]),
    "mc_close_menu": ("Close the current Minecraft container.", {}, []),
    "mc_player": ("Read the player coordinates in the local test world.", {}, []),
    "mc_prepare_test_area": ("Build a small smooth-stone test platform at Y=200 in the local QA world.", {}, []),
    "mc_test_pose": ("Move the QA player a short distance around the elevated test platform.",
                     {axis: {"type": "number"} for axis in ("x", "y", "z", "yaw")}, ["x", "y", "z", "yaw"]),
})

TOOLS = [describe(name, definition) for name, definition in METHODS.items()]


def load(path):
    return json.loads(path.read_text(encoding="utf-8"))


def debug_request(directory, method, arguments=None, timeout=15):
    if (directory / "closed").exists():
        raise ValueError("The debug session has ended.")
    session = load(directory / "session.json")
    endpoint = load(directory / "endpoint.json")
    port = endpoint["port"]
    if type(port) is not int or not 1 <= port <= 65535:
        raise ValueError("Invalid debug endpoint.")
    pid = int((directory / "pid").read_text(encoding="utf-8"))
    if endpoint["pid"] != pid:
        raise ValueError("The debug bridge did not start in the launched Java process.")
    payload = {"token": session["token"], "method": method, "arguments": arguments or {}}
    with socket.create_connection(("127.0.0.1", port), timeout=timeout) as connection:
        connection.sendall((json.dumps(payload, allow_nan=False) + "\n").encode())
        with connection.makefile("rb") as stream:
            data = stream.readline(64 * 1024 * 1024)
    if not data.endswith(b"\n"):
        raise ValueError("The debug bridge did not return a complete response.")
    result = json.loads(data)
    if "error" in result:
        raise ValueError(result["error"])
    return result


def sessions():
    result = []
    for directory in sorted(ROOT.glob("*"), key=lambda path: path.stat().st_mtime, reverse=True):
        if not directory.is_dir() or (directory / "closed").exists():
            continue
        try:
            session = load(directory / "session.json")
            row = {"sessionId": session["sessionId"], "instance": session["instance"], "state": "starting"}
            if (directory / "endpoint.json").is_file():
                try:
                    status = debug_request(directory, "status", timeout=0.8)
                    row.update(status, state="ready" if status["ready"] else "starting")
                except (OSError, ValueError, KeyError):
                    row["state"] = "unreachable"
            result.append(row)
        except (OSError, ValueError, KeyError):
            continue
    return {"sessions": result}


def give_test_item(directory, payload):
    session = load(directory / "session.json")
    rule_path = Path(session["instance"]) / ".mpack-qa-supply.json"
    if not rule_path.is_file():
        return debug_request(directory, "give_test_item", payload)
    rule = load(rule_path).get(payload["item"])
    if rule is None:
        raise ValueError(f"Item is outside the QA supply allowlist: {payload['item']}")
    if "variant" in payload and payload["variant"] not in rule.get("variants", []):
        raise ValueError(f"Item variant is outside the QA supply allowlist: {payload['item']}")
    audit_path = Path(os.environ.get("MPACK_QA_SUPPLY_LOG", rule_path.with_suffix(".jsonl")))
    # Refuse before dispatch if this runtime cannot open the audit file.
    with audit_path.open("a", encoding="utf-8") as log:
        result = debug_request(directory, "give_test_item", payload)
        variant = {"variant": result["variant"]} if "variant" in result else {}
        log.write(json.dumps({"at": datetime.now(timezone.utc).isoformat(), "sessionId": session["sessionId"],
                              "item": result["requested"], "count": result["count"],
                              "category": rule["category"], "purpose": rule["purpose"], **variant}) + "\n")
    return result


def call(name, arguments):
    if name not in METHODS:
        raise ValueError("Unknown tool.")
    description = describe(name, METHODS[name])["inputSchema"]
    unexpected = arguments.keys() - description["properties"].keys()
    missing = set(description["required"]) - arguments.keys()
    if missing or unexpected:
        details = []
        if missing:
            details.append("missing " + ", ".join(sorted(missing)))
        if unexpected:
            details.append("unexpected " + ", ".join(sorted(unexpected)))
        allowed = ", ".join(description["properties"])
        raise ValueError(f"{name}: {'; '.join(details)}. Accepted parameters: {allowed}.")
    if name == "mc_sessions":
        return sessions()
    directory = ROOT / str(UUID(arguments["sessionId"]))
    payload = {key: value for key, value in arguments.items() if key != "sessionId"}
    if name == "mc_give_test_item":
        return give_test_item(directory, payload)
    if name == "mc_ae2" and payload["op"] == "pattern_fill" and ("slots" not in payload or "items" in payload):
        raise ValueError("mc_ae2 pattern_fill requires slots: [{role, index, item, count}]. Use items only with op=grid.")
    if name in ("mc_click", "mc_hover"):
        if set(payload) - {"button", "space"} not in ({"observationId", "nodeId"}, {"observationId", "x", "y"}):
            raise ValueError("Pass nodeId or both x and y from the observation.")
        if "space" in payload and "nodeId" in payload:
            raise ValueError("Coordinate space applies to x and y only.")
        UUID(payload["observationId"])
        if "x" in payload and any(type(payload[key]) not in (int, float) for key in ("x", "y")):
            raise ValueError("Coordinates must be numbers.")
    scope = payload.pop("scope", "all") if name == "mc_menu" else "all"
    if scope not in ("all", "machine", "occupied", "overlays"):
        raise ValueError("Unsupported menu scope.")
    sides = payload.pop("sides", None) if name == "mc_inspect_block" else None
    if sides is not None and (not isinstance(sides, list) or not 1 <= len(sides) <= 6
                              or any(side not in DIRECTION["enum"] for side in sides)):
        raise ValueError("Choose one to six valid block sides.")
    include_nbt = payload.pop("includeNbt", True) if name == "mc_inspect_block" else True
    if type(include_nbt) is not bool:
        raise ValueError("includeNbt must be a boolean.")
    result = debug_request(directory, name.removeprefix("mc_"), payload)
    if sides is not None:
        result["neighbors"] = {side: result["neighbors"][side] for side in sides if side in result["neighbors"]}
    if not include_nbt:
        result.pop("stateNbt", None)
    if scope == "overlays":
        return {key: result[key] for key in ("class", "containerId", "overlays")}
    if scope == "machine":
        result["slots"] = [slot for slot in result["slots"] if slot["owner"] == "machine"]
    elif scope == "occupied":
        result["slots"] = [slot for slot in result["slots"] if slot["stack"]["count"] > 0]
    return result


def dispatch(request):
    method = request.get("method")
    params = request.get("params", {})
    if method == "initialize":
        version = params.get("protocolVersion")
        if version not in ("2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"):
            version = "2025-11-25"
        return {"protocolVersion": version, "capabilities": {"tools": {}},
                "serverInfo": {"name": "mpack-mc", "version": "0.1.0"}}
    if method == "ping":
        return {}
    if method == "tools/list":
        return {"tools": TOOLS}
    if method == "tools/call":
        try:
            name = params["name"]
            payload = call(name, params.get("arguments", {}))
            arguments = params.get("arguments", {})
            scoped_menu = name == "mc_menu" and arguments.get("scope", "all") != "all"
            scoped_block = name == "mc_inspect_block" and ("sides" in arguments or arguments.get("includeNbt") is False)
            if name == "mc_ui" or scoped_menu or scoped_block:
                return {"content": [{"type": "text", "text": json.dumps(
                    payload, ensure_ascii=False, separators=(",", ":"))}]}
            image = payload.pop("png", None)
            content = [{"type": "text", "text": json.dumps(payload, ensure_ascii=False)}]
            if image:
                content.append({"type": "image", "data": image, "mimeType": "image/png"})
            return {"content": content, "structuredContent": payload}
        except (OSError, ValueError, KeyError, TypeError, AttributeError) as error:
            return {"isError": True, "content": [{"type": "text", "text": str(error)}]}
    raise NotImplementedError(method)


def main():
    for line in sys.stdin.buffer:
        try:
            request = json.loads(line)
        except (ValueError, UnicodeError):
            print(json.dumps({"jsonrpc": "2.0", "id": None,
                              "error": {"code": -32700, "message": "Parse error"}}), flush=True)
            continue
        if not isinstance(request, dict):
            print(json.dumps({"jsonrpc": "2.0", "id": None,
                              "error": {"code": -32600, "message": "Invalid request"}}), flush=True)
            continue
        if "id" not in request:
            continue
        response = {"jsonrpc": "2.0", "id": request["id"]}
        try:
            response["result"] = dispatch(request)
        except NotImplementedError:
            response["error"] = {"code": -32601, "message": "Method not found"}
        print(json.dumps(response), flush=True)


if __name__ == "__main__":
    main()
