CREATE TABLE cutscene_review_feedback (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    scene_id text NOT NULL CHECK (scene_id ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$'),
    position_ms integer NOT NULL CHECK (position_ms BETWEEN 0 AND 86400000),
    comment text NOT NULL CHECK (char_length(comment) BETWEEN 1 AND 2000),
    submitted_at timestamptz NOT NULL DEFAULT now()
);
