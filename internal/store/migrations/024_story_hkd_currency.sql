-- Isolated Shenmue II Hong Kong Dollar balance.
-- Kept strictly separate from the shared Free Roam / S1 yen balance.
ALTER TABLE characters
    ADD COLUMN hkd bigint NOT NULL DEFAULT 0 CHECK (hkd >= 0);

ALTER TABLE economy_events
    ADD COLUMN hkd_delta bigint NOT NULL DEFAULT 0;
