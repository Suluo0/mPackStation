-- 0031: 运行会话（B3）。
--
-- 为什么必须有独立的会话实体：launcher_launch 任务在 detach 与托管两种模式下
-- 都只活几百毫秒（实测 195ms），任务一结束 task_events 就不再增长，而用户要看的
-- 是「整场游戏」的输出。把游戏日志挂在任务上必然丢失尾部。
--
-- 所以：任务只负责把会话推进到 running 就退出，会话自己活到游戏进程结束，
-- 并记下退出码（顺带解掉 G-008「崩溃也报 success」）。
--
-- 会话的日志正文不落表（与 B1 同口径：结构化输出走文件），只在库里留元数据，
-- 正文写 <dataDir>/run-sessions/<id>.ndjson。

CREATE TABLE IF NOT EXISTS run_sessions (
    id             TEXT PRIMARY KEY,
    pack_id        TEXT NOT NULL DEFAULT '',
    minecraft_dir  TEXT NOT NULL DEFAULT '',
    version_id     TEXT NOT NULL DEFAULT '',
    pid            INTEGER NOT NULL DEFAULT 0,
    status         TEXT NOT NULL DEFAULT 'starting',
    started_at     INTEGER NOT NULL,
    ended_at       INTEGER,
    exit_code      INTEGER,
    error          TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_run_sessions_pack ON run_sessions(pack_id, started_at DESC);
