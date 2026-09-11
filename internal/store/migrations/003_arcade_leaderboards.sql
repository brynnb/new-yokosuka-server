-- Keep one personal best per character and cabinet, not an unbounded play log.
CREATE TABLE arcade_personal_bests (
    machine_id text NOT NULL REFERENCES arcade_high_scores(machine_id),
    character_id bigint NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    score double precision NOT NULL CHECK (
        score >= 0 AND score < 'Infinity'::double precision AND (
            (machine_id = 'qte-0' AND score <= 1000000000 AND score = trunc(score)) OR
            (machine_id = 'qte-1' AND score <= 99999 AND score = trunc(score)) OR
            (machine_id IN ('darts-0', 'darts-1') AND score <= 300)
        )
    ),
    achieved_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (machine_id, character_id)
);

CREATE INDEX arcade_personal_bests_ranking_idx
    ON arcade_personal_bests(machine_id, score DESC, achieved_at ASC, character_id ASC);

-- Earlier versions retained only the machine record. Preserve its real date;
-- scores with no surviving character cannot be attributed to a player.
INSERT INTO arcade_personal_bests(machine_id, character_id, score, achieved_at)
SELECT machine_id, character_id, score, achieved_at
FROM arcade_high_scores WHERE character_id IS NOT NULL;
