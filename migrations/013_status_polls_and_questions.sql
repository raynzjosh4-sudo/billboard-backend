-- Billboard Migration 013: Persistent Status Poll Votes, Question Sticker Answers,
-- and Bell Poll Votes across devices and account switches. Standard PostgreSQL only.

CREATE TABLE IF NOT EXISTS status_poll_votes (
    status_id    UUID NOT NULL REFERENCES statuses(id) ON DELETE CASCADE,
    sticker_id   TEXT NOT NULL,
    voter_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    option_index INT NOT NULL CHECK (option_index >= 0 AND option_index < 12),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (status_id, sticker_id, voter_id)
);

CREATE INDEX IF NOT EXISTS idx_status_poll_votes_lookup
    ON status_poll_votes (status_id, sticker_id, option_index);

CREATE TABLE IF NOT EXISTS status_question_answers (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    status_id  UUID NOT NULL REFERENCES statuses(id) ON DELETE CASCADE,
    sticker_id TEXT NOT NULL,
    author_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    prompt     TEXT NOT NULL DEFAULT '',
    answer     TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_status_question_answers_lookup
    ON status_question_answers (status_id, sticker_id, author_id, created_at DESC);

CREATE TABLE IF NOT EXISTS bell_poll_votes (
    bell_id      TEXT NOT NULL,
    poll_id      TEXT NOT NULL,
    voter_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    option_index INT NOT NULL CHECK (option_index >= 0 AND option_index < 12),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (bell_id, poll_id, voter_id, option_index)
);

CREATE INDEX IF NOT EXISTS idx_bell_poll_votes_bell
    ON bell_poll_votes (bell_id, poll_id);
