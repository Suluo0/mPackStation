-- The v6 builder put one raw identity list in warnings[1]. Every source
-- revision rewrites this mutable row, sometimes with several MiB of JSON.
-- Compact only a proven duplicate. Keep the generation's immutable diagnostics
-- and every other warning, as well as caches without matching history.
UPDATE pack_catalog_state AS s
SET warnings = json_set(s.warnings, '$[1]', '部分资源暂时无法确认，相关物品、标签或配方可能不完整。')
WHERE json_type(s.warnings, '$[1]') = 'text'
  AND json_extract(s.warnings, '$[1]') GLOB '部分普通资源存在无法证明的来源覆盖顺序，已保留为未决资源：*'
  AND instr(s.warnings, '\u0000') > 0
  AND EXISTS (
    SELECT 1 FROM catalog_generations g
    WHERE g.pack_id = s.pack_id AND g.started_at = s.built_at
      AND g.status IN ('ready', 'superseded')
      AND json_extract(g.diagnostics, '$.warnings') = s.warnings
  );
