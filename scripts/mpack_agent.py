#!/usr/bin/env python3
"""mpack_agent.py - Low-token, deterministic Agent CLI for mPackStation.

Covers the core Agent capabilities without affecting existing Web UI/API:
  1. Discover packs & context (packs-list, pack-context)
  2. Create arbitrary pack content (create-file)
  3. Search, inspect compatible versions, and add/remove mods (mod-*)
  4. Inspect, search, and surgically patch project files & recipes
  5. Run delivery checks & build .mrpack (pack-check-build)
"""
import argparse
import json
import os
import sys

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
if SCRIPT_DIR not in sys.path:
    sys.path.insert(0, SCRIPT_DIR)

import mpack_workbench_core as core  # noqa: E402


def emit(obj, exit_code=0):
    print(json.dumps(obj, ensure_ascii=False, separators=(",", ":")))
    sys.exit(exit_code)


def run_cmd(fn):
    try:
        res = fn()
    except core.WorkbenchError as e:
        emit(e.payload, 1)
    except Exception as e:
        emit({"error": True, "message": str(e)}, 1)
    emit(res, 0)


def cmd_packs_list(args):
    run_cmd(lambda: core.packs_list(args.base))


def cmd_pack_context(args):
    run_cmd(lambda: core.pack_context(args.base, args.pack))


def cmd_create_file(args):
    if args.content_file:
        with open(args.content_file, "r", encoding="utf-8") as f:
            text = f.read()
    elif args.content is not None:
        text = args.content
    else:
        text = sys.stdin.read()
    run_cmd(lambda: core.create_file(args.base, args.pack, args.path, text))


def cmd_find_files(args):
    run_cmd(lambda: core.find_files(args.base, args.pack, prefix=args.prefix, q=args.q, limit=args.limit))


def cmd_read_file(args):
    run_cmd(lambda: core.read_file(args.base, args.pack, args.path, start=args.start, end=args.end))


def cmd_patch_file(args):
    run_cmd(lambda: core.patch_file(args.base, args.pack, args.path, args.find, args.replace, replace_all=args.all))


def cmd_delete_file(args):
    run_cmd(lambda: core.delete_file(args.base, args.pack, args.path))


def cmd_mod_search(args):
    run_cmd(lambda: core.mod_search(args.base, args.pack, args.q, provider=args.provider, limit=args.limit))


def cmd_mod_versions(args):
    run_cmd(lambda: core.mod_versions(
        args.base, args.pack, args.provider, args.project,
        limit=args.limit, include_incompatible=args.include_incompatible,
    ))


def cmd_mod_add(args):
    run_cmd(lambda: core.mod_add(args.base, args.pack, args.provider, args.project, version=args.version, dry_run=args.dry_run))


def cmd_mod_remove(args):
    run_cmd(lambda: core.mod_remove(args.base, args.pack, args.mod))


def cmd_recipe_search(args):
    run_cmd(lambda: core.recipe_search(args.base, args.pack, args.q, limit=args.limit))


def cmd_recipe_get(args):
    run_cmd(lambda: core.recipe_get(args.base, args.pack, args.id))


def cmd_pack_check_build(args):
    run_cmd(lambda: core.pack_check_build(
        args.base,
        args.pack,
        version_id=args.version_id,
        version=args.version,
        channel=args.channel,
        export_dir=args.export_dir,
        check_only=args.check_only,
    ))


def main():
    p = argparse.ArgumentParser(prog="mpack-agent")
    p.add_argument("--base", default=core.DEFAULT_BASE)
    sub = p.add_subparsers(dest="cmd", required=True)

    s = sub.add_parser("packs-list")
    s.set_defaults(fn=cmd_packs_list)

    s = sub.add_parser("pack-context")
    s.add_argument("--pack", required=True)
    s.set_defaults(fn=cmd_pack_context)

    s = sub.add_parser("create-file")
    s.add_argument("--pack", required=True)
    s.add_argument("--path", required=True)
    s.add_argument("--content", default=None)
    s.add_argument("--content-file", default=None)
    s.set_defaults(fn=cmd_create_file)

    s = sub.add_parser("find-files")
    s.add_argument("--pack", required=True)
    s.add_argument("--prefix", default="")
    s.add_argument("--q", default="")
    s.add_argument("--limit", type=int, default=40)
    s.set_defaults(fn=cmd_find_files)

    s = sub.add_parser("read-file")
    s.add_argument("--pack", required=True)
    s.add_argument("--path", required=True)
    s.add_argument("--start", type=int, default=1)
    s.add_argument("--end", type=int, default=0)
    s.set_defaults(fn=cmd_read_file)

    s = sub.add_parser("patch-file")
    s.add_argument("--pack", required=True)
    s.add_argument("--path", required=True)
    s.add_argument("--find", required=True)
    s.add_argument("--replace", required=True)
    s.add_argument("--all", action="store_true")
    s.set_defaults(fn=cmd_patch_file)

    s = sub.add_parser("delete-file")
    s.add_argument("--pack", required=True)
    s.add_argument("--path", required=True)
    s.set_defaults(fn=cmd_delete_file)

    s = sub.add_parser("mod-search")
    s.add_argument("--pack", required=True)
    s.add_argument("--q", required=True)
    s.add_argument("--provider", default="")
    s.add_argument("--limit", type=int, default=6)
    s.set_defaults(fn=cmd_mod_search)

    s = sub.add_parser("mod-versions")
    s.add_argument("--pack", required=True)
    s.add_argument("--provider", required=True)
    s.add_argument("--project", required=True)
    s.add_argument("--limit", type=int, default=5)
    s.add_argument("--include-incompatible", action="store_true")
    s.set_defaults(fn=cmd_mod_versions)

    s = sub.add_parser("mod-add")
    s.add_argument("--pack", required=True)
    s.add_argument("--provider", required=True)
    s.add_argument("--project", required=True)
    s.add_argument("--version", default="")
    s.add_argument("--dry-run", action="store_true")
    s.set_defaults(fn=cmd_mod_add)

    s = sub.add_parser("mod-remove")
    s.add_argument("--pack", required=True)
    s.add_argument("--mod", required=True)
    s.set_defaults(fn=cmd_mod_remove)

    s = sub.add_parser("recipe-search")
    s.add_argument("--pack", required=True)
    s.add_argument("--q", required=True)
    s.add_argument("--limit", type=int, default=8)
    s.set_defaults(fn=cmd_recipe_search)

    s = sub.add_parser("recipe-get")
    s.add_argument("--pack", required=True)
    s.add_argument("--id", required=True)
    s.set_defaults(fn=cmd_recipe_get)

    s = sub.add_parser("pack-check-build")
    s.add_argument("--pack", required=True)
    s.add_argument("--version-id", default="")
    s.add_argument("--version", default="")
    s.add_argument("--channel", default="draft", choices=["draft", "release"])
    s.add_argument("--export-dir", default="")
    s.add_argument("--check-only", action="store_true")
    s.set_defaults(fn=cmd_pack_check_build)

    args = p.parse_args()
    args.fn(args)


if __name__ == "__main__":
    main()
