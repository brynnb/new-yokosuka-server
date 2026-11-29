ALTER TABLE cutscene_review_feedback
    ADD COLUMN reviewer_id uuid,
    ADD COLUMN client_ip inet,
    ADD COLUMN hidden_at timestamptz;

CREATE INDEX cutscene_review_feedback_active_reviewer
    ON cutscene_review_feedback (reviewer_id, id DESC)
    WHERE hidden_at IS NULL AND deleted_at IS NULL;

CREATE INDEX cutscene_review_feedback_active_ip
    ON cutscene_review_feedback (client_ip, id DESC)
    WHERE hidden_at IS NULL AND deleted_at IS NULL;
