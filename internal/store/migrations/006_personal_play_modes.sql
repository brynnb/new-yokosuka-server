-- Existing characters keep their avatar, location and progression in free roam.
ALTER TABLE characters
    ADD COLUMN play_mode text NOT NULL DEFAULT 'free_roam'
        CHECK (play_mode IN ('story', 'free_roam')),
    ADD COLUMN mode_revision bigint NOT NULL DEFAULT 0 CHECK (mode_revision >= 0),
    ADD COLUMN opening_completed boolean NOT NULL DEFAULT false,
    ADD COLUMN story_time_ms bigint NOT NULL DEFAULT 533983800000;
UPDATE characters SET opening_completed = last_login_at IS NOT NULL;

-- The existing character/dialogue/script tables remain the active context.
-- Inactive contexts are checkpointed here atomically when changing mode.
CREATE TABLE character_play_contexts (
    character_id bigint NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    mode text NOT NULL CHECK (mode IN ('story', 'free_roam')),
    world_id text NOT NULL,
    x double precision NOT NULL, y double precision NOT NULL,
    z double precision NOT NULL, yaw double precision NOT NULL,
    opening_completed boolean NOT NULL,
    story_time_ms bigint NOT NULL,
    dialogue jsonb NOT NULL,
    flags jsonb NOT NULL DEFAULT '{}',
    progress jsonb NOT NULL DEFAULT '{}',
    PRIMARY KEY (character_id, mode)
);
