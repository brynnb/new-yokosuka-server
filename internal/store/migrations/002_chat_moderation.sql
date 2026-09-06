CREATE TABLE account_chat_moderation (
    account_id bigint PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    window_started_at timestamptz NOT NULL,
    violation_count integer NOT NULL CHECK (violation_count >= 0),
    muted_until timestamptz NOT NULL
);
