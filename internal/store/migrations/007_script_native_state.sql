-- Native-consuming scripts pin the dialogue snapshot they evaluate. NULL keeps
-- existing scripts independent of native dialogue persistence. Never infer a
-- revision for already-running events during an upgrade.
ALTER TABLE script_event_runs
    ADD COLUMN native_dialogue_revision bigint
    CHECK (native_dialogue_revision >= 0);

ALTER TABLE script_version_dependencies
    DROP CONSTRAINT script_version_dependencies_kind_check,
    ADD CONSTRAINT script_version_dependencies_kind_check
    CHECK (kind IN ('flag', 'progress', 'item', 'actor', 'object', 'script',
                   'scene', 'activity', 'native-value'));
