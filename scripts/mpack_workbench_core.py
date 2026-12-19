#!/usr/bin/env python3
"""mpack_workbench_core.py - Shared, low-token workbench client for mPackStation.

Used independently by:
  - scripts/mpack_agent.py (CLI for shell/script Agents)
  - scripts/mpack_mcp.py   (Stdio MCP Server for MCP-compatible hosts/Agents)

Zero third-party dependencies; talks to the local loopback Go server without
modifying or bypassing any existing workbench HTTP contracts.
"""
import base64
import difflib
import json
import os
import urllib.error
import urllib.parse
import urllib.request
import uuid

DEFAULT_BASE = os.environ.get("MPACK_API_BASE", "http://127.0.0.1:18872")
SKIP_DIRS = {".git", ".mpack-install", "logs", "crash-reports", "saves", "libraries", "assets"}


class WorkbenchError(Exception):
    """Structured error carrying a compact JSON-serializable payload."""

    def __init__(self, payload):
        self.payload = payload if isinstance(payload, dict) else {"error": True, "message": str(payload)}
        msg = self.payload.get("message") or self.payload.get("code") or json.dumps(self.payload, ensure_ascii=False)
        super().__init__(str(msg))


def api_request(base, method, path, body=None, headers=None, raw=False, timeout=20):
    url = base.rstrip("/") + path
    hdrs = {"Accept": "application/json"}
    if headers:
        hdrs.update(headers)
    data = None
    if body is not None:
        data = json.dumps(body, ensure_ascii=False).encode("utf-8")
        hdrs["Content-Type"] = "application/json"
    req = urllib.request.Request(url, data=data, headers=hdrs, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            content = resp.read()
            etag = resp.headers.get("ETag", "").strip('"')
            if raw:
                return resp.status, content, etag
            if not content:
                return resp.status, {}, etag
            return resp.status, json.loads(content.decode("utf-8")), etag
    except urllib.error.HTTPError as e:
        err_body = e.read().decode("utf-8", errors="replace")
        try:
            err_json = json.loads(err_body)
        except Exception:
            err_json = {"raw": err_body[:400]}
        return e.code, {"error": True, "status": e.code, "detail": err_json}, ""
    except Exception as e:
        return 0, {"error": True, "status": 0, "detail": str(e)}, ""


def list_dir(base, pack_id, directory_id=""):
    items = []
    cursor = ""
    for _ in range(20):
        qs = {"limit": "100"}
        if directory_id:
            qs["directoryId"] = directory_id
        if cursor:
            qs["cursor"] = cursor
        st, data, _ = api_request(base, "GET", f"/api/packs/{pack_id}/project-files?" + urllib.parse.urlencode(qs))
        if st != 200:
            return None, data
        items.extend(data.get("items") or [])
        cursor = data.get("nextCursor") or data.get("next_cursor") or ""
        if not cursor:
            break
    return items, None


def resolve_path_entry(base, pack_id, rel_path):
    parts = [p for p in rel_path.replace("\\", "/").strip("/").split("/") if p]
    if not parts:
        return None, None, "empty path"
    dir_id = ""
    entry = None
    for idx, seg in enumerate(parts):
        items, err = list_dir(base, pack_id, dir_id)
        if err:
            return None, None, err
        match = next((it for it in items if it.get("name") == seg), None)
        if not match:
            return None, dir_id, None
        entry = match
        if idx < len(parts) - 1:
            if match.get("kind") != "directory":
                return None, None, f"segment '{seg}' is not a directory"
            dir_id = match.get("directoryId") or match.get("entryId") or ""
    return entry, dir_id, None


def ensure_parent_dirs(base, pack_id, parts):
    dir_id = ""
    for seg in parts:
        items, err = list_dir(base, pack_id, dir_id)
        if err:
            return None, err
        match = next((it for it in items if it.get("name") == seg), None)
        if match:
            if match.get("kind") != "directory":
                return None, {"error": True, "message": f"'{seg}' exists as file"}
            dir_id = match.get("directoryId") or match.get("entryId") or ""
            continue
        body = {"kind": "directory", "name": seg}
        if dir_id:
            body["parentDirectoryId"] = dir_id
        st, res, _ = api_request(
            base, "POST", f"/api/packs/{pack_id}/project-files",
            body=body,
            headers={"Idempotency-Key": f"agent-mkdir-{uuid.uuid4().hex[:12]}"},
        )
        if st not in (200, 201):
            return None, res
        dir_id = res.get("directoryId") or res.get("entryId") or ""
    return dir_id, None


def filter_compatible(base, pack_id, items):
    st, pack, _ = api_request(base, "GET", f"/api/packs/{pack_id}")
    if st != 200:
        return items, None
    mc = (pack.get("mcVersion") or "").strip().lower()
    loader = (pack.get("loader") or "").strip().lower()
    out = []
    for v in items:
        gvs = [str(x).strip().lower() for x in (v.get("mcVersions") or v.get("gameVersions") or [])]
        lds = [str(x).strip().lower() for x in (v.get("loaders") or [])]
        mc_ok = (not mc) or (not gvs) or (mc in gvs)
        ld_ok = (not loader) or (not lds) or (loader in lds)
        if mc_ok and ld_ok:
            out.append(v)
    return out, {"mc": mc, "loader": loader}


def packs_list(base=DEFAULT_BASE):
    st, data, _ = api_request(base, "GET", "/api/packs")
    if st != 200:
        raise WorkbenchError(data)
    items = data.get("items") or []
    compact = [
        {
            "id": p.get("id"),
            "name": p.get("name"),
            "mc": p.get("mcVersion"),
            "loader": p.get("loader"),
            "loaderVer": p.get("loaderVersion"),
            "version": p.get("packVersion"),
        }
        for p in items
    ]
    return {"total": len(compact), "items": compact}


def pack_context(base, pack_id):
    st, pack, _ = api_request(base, "GET", f"/api/packs/{pack_id}")
    if st != 200:
        raise WorkbenchError(pack)
    _, mods, _ = api_request(base, "GET", f"/api/packs/{pack_id}/mods")
    mod_items = mods.get("items") or []
    root_items, _ = list_dir(base, pack_id, "")
    root_names = [
        it.get("name") + ("/" if it.get("kind") == "directory" else "")
        for it in (root_items or [])
        if it.get("name") not in SKIP_DIRS
    ]
    return {
        "pack": {
            "id": pack.get("id"),
            "name": pack.get("name"),
            "mc": pack.get("mcVersion"),
            "loader": pack.get("loader"),
            "loaderVer": pack.get("loaderVersion"),
            "version": pack.get("packVersion"),
        },
        "mods": [
            {
                "id": m.get("id"),
                "name": m.get("name") or m.get("displayName"),
                "slug": m.get("slug"),
                "ver": m.get("versionNumber"),
            }
            for m in mod_items
        ],
        "rootEntries": root_names,
    }


def create_file(base, pack_id, path, content):
    rel = path.replace("\\", "/").strip("/")
    parts = [p for p in rel.split("/") if p]
    if not parts:
        raise WorkbenchError({"error": True, "message": "invalid path"})
    if rel.endswith(".json"):
        try:
            json.loads(content)
        except Exception as e:
            raise WorkbenchError({"error": True, "code": "invalid_json", "message": str(e)})
    existing, _, err = resolve_path_entry(base, pack_id, rel)
    if err:
        raise WorkbenchError({"error": True, "detail": err})
    if existing:
        raise WorkbenchError({
            "error": True,
            "code": "already_exists",
            "entryId": existing.get("entryId"),
            "path": rel,
            "hint": "use patch-file to modify existing files",
        })
    parent_id, err = ensure_parent_dirs(base, pack_id, parts[:-1])
    if err:
        raise WorkbenchError(err)
    b64 = base64.b64encode(content.encode("utf-8")).decode("ascii")
    body = {"kind": "file", "name": parts[-1], "contentBase64": b64}
    if parent_id:
        body["parentDirectoryId"] = parent_id
    st, res, _ = api_request(
        base, "POST", f"/api/packs/{pack_id}/project-files",
        body=body,
        headers={"Idempotency-Key": f"agent-create-{uuid.uuid4().hex[:12]}"},
    )
    if st not in (200, 201):
        raise WorkbenchError(res)
    return {
        "ok": True,
        "action": "created",
        "entryId": res.get("entryId"),
        "path": res.get("path") or rel,
        "revision": res.get("revision"),
        "bytes": len(content.encode("utf-8")),
    }


def find_files(base, pack_id, prefix="", q="", limit=40):
    prefix = (prefix or "").replace("\\", "/").strip("/")
    start_dir = ""
    if prefix:
        entry, _, err = resolve_path_entry(base, pack_id, prefix)
        if err or not entry:
            return {"items": [], "note": f"prefix '{prefix}' not found"}
        if entry.get("kind") != "directory":
            return {
                "total": 1,
                "items": [{
                    "entryId": entry.get("entryId"),
                    "path": entry.get("path"),
                    "size": entry.get("size"),
                    "revision": entry.get("revision"),
                }],
            }
        start_dir = entry.get("directoryId") or entry.get("entryId") or ""
    results = []
    queue = [start_dir]
    visited = set()
    q_low = (q or "").lower()
    while queue and len(results) < limit:
        d = queue.pop(0)
        if d in visited:
            continue
        visited.add(d)
        items, err = list_dir(base, pack_id, d)
        if err or not items:
            continue
        for it in items:
            name = it.get("name") or ""
            if it.get("kind") == "directory":
                if name not in SKIP_DIRS:
                    sub_id = it.get("directoryId") or it.get("entryId") or ""
                    if sub_id:
                        queue.append(sub_id)
            else:
                p = it.get("path") or name
                if not q_low or q_low in p.lower():
                    results.append({
                        "entryId": it.get("entryId"),
                        "path": p,
                        "size": it.get("size"),
                        "revision": it.get("revision"),
                    })
                    if len(results) >= limit:
                        break
    return {"total": len(results), "items": results}


def read_file(base, pack_id, path, start=1, end=0):
    entry, _, err = resolve_path_entry(base, pack_id, path)
    if err or not entry or not entry.get("entryId"):
        raise WorkbenchError({"error": True, "code": "not_found", "path": path, "detail": err})
    st, raw, etag = api_request(
        base, "GET", f"/api/packs/{pack_id}/project-files/{entry['entryId']}/content", raw=True
    )
    if st != 200:
        raise WorkbenchError({"error": True, "status": st})
    lines = raw.decode("utf-8", errors="replace").splitlines()
    start_line = max(1, int(start))
    end_line = min(len(lines), int(end)) if int(end) > 0 else min(len(lines), start_line + 119)
    numbered = [f"{i}:{lines[i - 1]}" for i in range(start_line, end_line + 1)]
    return {
        "entryId": entry.get("entryId"),
        "path": entry.get("path") or path,
        "revision": etag or entry.get("revision"),
        "totalLines": len(lines),
        "range": [start_line, end_line],
        "lines": numbered,
    }


def patch_file(base, pack_id, path, find, replace, replace_all=False):
    entry, _, err = resolve_path_entry(base, pack_id, path)
    if err or not entry or not entry.get("entryId"):
        raise WorkbenchError({"error": True, "code": "not_found", "path": path})
    eid = entry["entryId"]
    st, raw, etag = api_request(base, "GET", f"/api/packs/{pack_id}/project-files/{eid}/content", raw=True)
    if st != 200:
        raise WorkbenchError({"error": True, "status": st})
    rev = etag or entry.get("revision") or ""
    old_text = raw.decode("utf-8", errors="replace")
    count = old_text.count(find)
    if count == 0:
        raise WorkbenchError({"error": True, "code": "match_not_found", "path": path})
    if count > 1 and not replace_all:
        raise WorkbenchError({
            "error": True,
            "code": "ambiguous_match",
            "matches": count,
            "hint": "provide more context or set all=true",
        })
    new_text = old_text.replace(find, replace) if replace_all else old_text.replace(find, replace, 1)
    if path.endswith(".json"):
        try:
            json.loads(new_text)
        except Exception as e:
            raise WorkbenchError({"error": True, "code": "invalid_json_after_patch", "message": str(e)})
    b64 = base64.b64encode(new_text.encode("utf-8")).decode("ascii")
    st, res, new_etag = api_request(
        base, "PUT", f"/api/packs/{pack_id}/project-files/{eid}",
        body={"contentBase64": b64},
        headers={
            "If-Match": f'"{rev}"',
            "Idempotency-Key": f"agent-patch-{uuid.uuid4().hex[:12]}",
        },
    )
    if st not in (200, 201):
        raise WorkbenchError(res)
    diff = list(difflib.unified_diff(
        old_text.splitlines(), new_text.splitlines(),
        fromfile=path, tofile=path, lineterm="", n=2,
    ))
    return {
        "ok": True,
        "action": "patched",
        "entryId": eid,
        "path": path,
        "replacements": count if replace_all else 1,
        "revision": new_etag or res.get("revision"),
        "diff": diff[:40],
    }


def delete_file(base, pack_id, path):
    entry, _, err = resolve_path_entry(base, pack_id, path)
    if err or not entry or not entry.get("entryId"):
        raise WorkbenchError({"error": True, "code": "not_found", "path": path})
    rev = entry.get("revision") or ""
    hdrs = {"Idempotency-Key": f"agent-del-{uuid.uuid4().hex[:12]}"}
    if rev:
        hdrs["If-Match"] = f'"{rev}"'
    st, res, _ = api_request(base, "DELETE", f"/api/packs/{pack_id}/project-files/{entry['entryId']}", headers=hdrs)
    if st not in (200, 204):
        raise WorkbenchError(res)
    return {"ok": True, "action": "deleted", "path": path}


def mod_search(base, pack_id, q, provider="", limit=6):
    qs = {"q": q, "limit": str(limit)}
    if provider:
        qs["provider"] = provider
    st, data, _ = api_request(base, "GET", f"/api/packs/{pack_id}/mod-search?" + urllib.parse.urlencode(qs))
    if st != 200:
        raise WorkbenchError(data)
    raw_items = data.get("items") or []
    compact = []
    for it in raw_items[:limit]:
        desc = (it.get("summary") or it.get("description") or "").replace("\n", " ").strip()
        compact.append({
            "provider": it.get("provider"),
            "projectId": it.get("projectId") or it.get("id"),
            "slug": it.get("slug"),
            "name": it.get("name") or it.get("title"),
            "downloads": it.get("downloads"),
            "summary": desc[:90],
            "installed": bool(it.get("installed") or it.get("inPack")),
        })
    return {"query": q, "total": len(compact), "items": compact}


def mod_versions(base, pack_id, provider, project, limit=5, include_incompatible=False):
    qs = {"provider": provider, "projectId": project}
    if include_incompatible:
        qs["includeIncompatible"] = "true"
    st, data, _ = api_request(base, "GET", f"/api/packs/{pack_id}/mod-versions?" + urllib.parse.urlencode(qs))
    if st != 200:
        raise WorkbenchError(data)
    items = data.get("items") or []
    if not include_incompatible:
        items, _ = filter_compatible(base, pack_id, items)
    compact = []
    for v in items[:limit]:
        compact.append({
            "versionId": v.get("versionId") or v.get("id"),
            "ver": v.get("versionNumber") or v.get("name"),
            "type": v.get("releaseType") or v.get("versionType"),
            "mc": v.get("mcVersions") or v.get("gameVersions"),
            "loaders": v.get("loaders"),
            "deps": len(v.get("dependencies") or []),
        })
    return {"provider": provider, "projectId": project, "total": len(items), "items": compact}


def mod_add(base, pack_id, provider, project, version="", dry_run=False):
    vid = version
    chosen_meta = None
    if not vid:
        qs = {"provider": provider, "projectId": project}
        st, data, _ = api_request(base, "GET", f"/api/packs/{pack_id}/mod-versions?" + urllib.parse.urlencode(qs))
        if st != 200:
            raise WorkbenchError(data)
        items, pf = filter_compatible(base, pack_id, data.get("items") or [])
        if not items:
            raise WorkbenchError({
                "error": True,
                "code": "no_compatible_version",
                "provider": provider,
                "projectId": project,
                "packFilter": pf,
            })
        chosen_meta = next((v for v in items if (v.get("releaseType") or v.get("versionType")) == "release"), items[0])
        vid = chosen_meta.get("versionId") or chosen_meta.get("id")
    if dry_run:
        return {
            "ok": True,
            "dryRun": True,
            "provider": provider,
            "projectId": project,
            "versionId": vid,
            "meta": chosen_meta,
        }
    st, res, _ = api_request(
        base, "POST", f"/api/packs/{pack_id}/mods",
        body={"provider": provider, "projectId": project, "versionId": vid, "required": True},
    )
    if st not in (200, 201):
        raise WorkbenchError(res)
    return {
        "ok": True,
        "action": "mod_added",
        "modId": res.get("id"),
        "name": res.get("name") or res.get("displayName"),
        "versionId": vid,
    }


def mod_remove(base, pack_id, mod_id):
    st, res, _ = api_request(base, "DELETE", f"/api/packs/{pack_id}/mods/{mod_id}")
    if st not in (200, 204):
        raise WorkbenchError(res)
    return {"ok": True, "action": "mod_removed", "modId": mod_id}


def recipe_search(base, pack_id, q, limit=8):
    qs = {"q": q, "kind": "recipe", "limit": str(limit)}
    st, data, _ = api_request(base, "GET", f"/api/packs/{pack_id}/catalog/resources?" + urllib.parse.urlencode(qs))
    if st != 200:
        raise WorkbenchError(data)
    items = data.get("items") or []
    compact = [
        {
            "keyId": it.get("keyId") or it.get("id"),
            "resourceId": it.get("resourceId"),
            "source": it.get("sourceName") or it.get("source"),
            "label": it.get("displayName") or it.get("title"),
        }
        for it in items[:limit]
    ]
    return {"query": q, "total": len(compact), "items": compact}


def recipe_get(base, pack_id, recipe_id):
    qs = {"id": recipe_id}
    st, data, _ = api_request(base, "GET", f"/api/packs/{pack_id}/catalog/recipe-override?" + urllib.parse.urlencode(qs))
    if st != 200:
        raise WorkbenchError(data)
    return data


def _compact_check(c):
    detail = c.get("detail")
    if isinstance(detail, str) and len(detail) > 160:
        detail = detail[:157] + "..."
    return {
        "kind": c.get("kind"),
        "status": c.get("status"),
        "detail": detail,
    }


def _resolve_pack_version(base, pack_id, version_id="", version="", channel="draft"):
    if version_id:
        return version_id, None
    if version:
        st, created, _ = api_request(
            base, "POST", f"/api/packs/{pack_id}/versions",
            body={"version": version, "channel": channel or "draft", "source": "build"},
        )
        if st not in (200, 201):
            raise WorkbenchError(created)
        return created.get("id"), created
    st, versions_data, _ = api_request(base, "GET", f"/api/packs/{pack_id}/versions")
    if st != 200:
        raise WorkbenchError(versions_data)
    items = versions_data.get("items") or []
    if items:
        return items[0].get("id"), items[0]
    st, pack, _ = api_request(base, "GET", f"/api/packs/{pack_id}")
    if st != 200:
        raise WorkbenchError(pack)
    ver_label = (pack.get("packVersion") or "0.1.0").strip() or "0.1.0"
    st, created, _ = api_request(
        base, "POST", f"/api/packs/{pack_id}/versions",
        body={"version": ver_label, "channel": channel or "draft", "source": "build"},
    )
    if st not in (200, 201):
        raise WorkbenchError(created)
    return created.get("id"), created


def pack_check_build(base, pack_id, version_id="", version="", channel="draft", export_dir="", check_only=False):
    st, conf_data, _ = api_request(base, "GET", f"/api/packs/{pack_id}/conflicts")
    if st != 200:
        raise WorkbenchError(conf_data)
    all_conflicts = conf_data.get("items") or []
    unresolved = [c for c in all_conflicts if (c.get("status") or "open") not in ("resolved", "ignored")]
    err_conflicts = [c for c in unresolved if (c.get("severity") or "").lower() == "error"]
    warn_conflicts = [c for c in unresolved if (c.get("severity") or "").lower() != "error"]

    vid, ver_meta = _resolve_pack_version(base, pack_id, version_id=version_id, version=version, channel=channel)

    st, chk_data, _ = api_request(
        base, "POST", f"/api/packs/{pack_id}/delivery-checks/run",
        body={"packVersionId": vid},
        timeout=60,
    )
    if st != 200:
        raise WorkbenchError(chk_data)
    checks = chk_data.get("items") or []
    blocked = [c for c in checks if (c.get("status") or "").lower() == "blocked"]
    warnings = [c for c in checks if (c.get("status") or "").lower() == "warning"]

    summary = {
        "packId": pack_id,
        "packVersionId": vid,
        "version": (ver_meta or {}).get("version"),
        "conflicts": {
            "openErrors": len(err_conflicts),
            "openWarnings": len(warn_conflicts),
            "items": [
                {"id": c.get("id"), "severity": c.get("severity"), "summary": c.get("summary") or c.get("message")}
                for c in unresolved[:8]
            ],
        },
        "checks": {
            "total": len(checks),
            "blocked": len(blocked),
            "warnings": len(warnings),
            "items": [_compact_check(c) for c in checks],
        },
        "buildable": len(err_conflicts) == 0 and len(blocked) == 0,
    }

    if check_only or not summary["buildable"]:
        summary["ok"] = summary["buildable"]
        summary["stage"] = "check"
        return summary

    chosen_export = export_dir
    if not chosen_export:
        st, dirs_data, _ = api_request(base, "GET", "/api/export-dirs")
        if st != 200:
            raise WorkbenchError(dirs_data)
        dirs = dirs_data.get("items") or []
        if not dirs:
            raise WorkbenchError({
                "error": True,
                "code": "no_export_dir",
                "message": "no approved export directory registered; pass exportDir or register one first",
                "checks": summary["checks"],
            })
        chosen_export = dirs[0].get("name")

    st, build_res, _ = api_request(
        base, "POST", f"/api/packs/{pack_id}/build",
        body={"packVersionId": vid, "exportDirName": chosen_export},
        timeout=120,
    )
    if st not in (200, 201):
        raise WorkbenchError(build_res)
    art = build_res.get("artifact") or {}
    summary["ok"] = True
    summary["stage"] = "built"
    summary["exportDir"] = chosen_export
    summary["artifact"] = {
        "id": art.get("id"),
        "fileName": art.get("fileName"),
        "kind": art.get("kind"),
        "sizeBytes": art.get("sizeBytes"),
        "sha256": art.get("sha256"),
        "sourceFingerprint": build_res.get("sourceFingerprint") or art.get("sourceFingerprint"),
    }
    return summary
