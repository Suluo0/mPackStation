ALTER TABLE catalog_generation_sources
  ADD COLUMN expected_parser_version TEXT NOT NULL DEFAULT ''
  CHECK(length(expected_parser_version)<=256);

ALTER TABLE catalog_generation_sources
  ADD COLUMN expected_environment_sha256 TEXT NOT NULL DEFAULT ''
  CHECK(expected_environment_sha256='' OR
    (length(expected_environment_sha256)=64 AND expected_environment_sha256 NOT GLOB '*[^0-9a-f]*'));

ALTER TABLE catalog_generation_sources
  ADD COLUMN source_rules_version TEXT NOT NULL DEFAULT ''
  CHECK(length(source_rules_version)<=128);

ALTER TABLE catalog_generation_sources
  ADD COLUMN condition_rules_version TEXT NOT NULL DEFAULT ''
  CHECK(length(condition_rules_version)<=128);
