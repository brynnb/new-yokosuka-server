ALTER TABLE cutscene_review_feedback
    ADD COLUMN deleted_at timestamptz,
    ADD COLUMN delete_token_hash bytea CHECK (octet_length(delete_token_hash) = 32);
