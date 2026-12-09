-- Review earning (intent 0039; Spec §1.3, §4.4, Appendix A): one row per review the earn rules have
-- decided, written in the event transaction, then moved by staff decisions (queue) and deletion.
-- Points live only in point_entries; this table keeps the decision, the automatic check and the
-- queue state. The backend sends hashes of the text and files, never the content.

-- +goose Up
CREATE TABLE reviews (
    review_id       text        PRIMARY KEY CHECK (review_id <> ''),
    user_id         text        NOT NULL CHECK (user_id <> ''),
    -- NULL only on a tombstone: a review.deleted processed before its review.created.
    place_id        text        NULL CHECK (place_id <> ''),
    vendor_id       text        NULL CHECK (vendor_id <> ''),
    written_at      timestamptz NOT NULL,
    action_day      date        NOT NULL,
    stars           smallint    NOT NULL CHECK (stars BETWEEN 0 AND 5),
    text_length     integer     NOT NULL CHECK (text_length >= 0),
    text_sha256     text        NULL CHECK (text_sha256 ~ '^[0-9a-f]{64}$'),
    photo_count     integer     NOT NULL CHECK (photo_count >= 0),
    video_count     integer     NOT NULL CHECK (video_count >= 0),
    visited         boolean     NOT NULL,
    -- Holds a daily and a place slot (it passed every rule and earned or waits for staff).
    qualified       boolean     NOT NULL,
    -- What the review is worth after the cap at receipt; paid (re-clamped) on approval.
    points          integer     NOT NULL CHECK (points >= 0),
    outcome         text        NOT NULL CHECK (outcome IN ('paused', 'user_banned', 'not_eligible', 'phone_unverified',
                        'own_venue', 'place_review_limit', 'daily_review_limit', 'daily_cap_reached', 'awarded',
                        'held_for_review', 'review_deleted')),
    status          text        NOT NULL CHECK (status IN ('refused', 'flagged', 'approved', 'rejected', 'deleted')),
    flags           text[]      NOT NULL DEFAULT '{}' CHECK (flags <@ ARRAY['duplicate_text', 'photo_reused']::text[]),
    spot_check      boolean     NOT NULL DEFAULT false,
    spot_checked_at timestamptz NULL,
    -- When it entered the staff queue (flagged, or sampled for the spot-check); the 36 h alert reads it.
    queued_at       timestamptz NULL,
    entry_id        bigint      NULL UNIQUE REFERENCES point_entries (id),
    paid            integer     NOT NULL DEFAULT 0 CHECK (paid >= 0),
    taken_back      integer     NOT NULL DEFAULT 0 CHECK (taken_back <= 0),
    written_off     integer     NOT NULL DEFAULT 0 CHECK (written_off >= 0),
    decided_by      text        NULL,
    decided_at      timestamptz NULL,
    decision_reason text        NULL,
    event_id        text        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT reviews_tombstone CHECK ((place_id IS NULL) = (outcome = 'review_deleted')),
    CONSTRAINT reviews_paid CHECK ((entry_id IS NOT NULL) = (paid > 0)),
    CONSTRAINT reviews_queued CHECK (status <> 'flagged' OR queued_at IS NOT NULL),
    CONSTRAINT reviews_spot_check CHECK (NOT spot_check OR queued_at IS NOT NULL)
);

-- Daily slots (3 per Lao day) and place slots (once per 30 days).
CREATE INDEX reviews_user_day_idx ON reviews (user_id, action_day) WHERE qualified;
CREATE INDEX reviews_user_place_idx ON reviews (user_id, place_id, written_at) WHERE qualified;
-- Exact duplicate text by any account within 30 days.
CREATE INDEX reviews_text_idx ON reviews (text_sha256, written_at) WHERE text_sha256 IS NOT NULL;
-- The staff queue, oldest first.
CREATE INDEX reviews_queue_idx ON reviews (queued_at)
    WHERE status = 'flagged' OR (status = 'approved' AND spot_check AND spot_checked_at IS NULL);

-- Every photo and video file hash a user's reviews carried: "same file already used by this account".
CREATE TABLE review_media (
    user_id    text        NOT NULL,
    sha256     text        NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    review_id  text        NOT NULL REFERENCES reviews (review_id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, sha256, review_id)
);

-- +goose Down
DROP TABLE review_media;
DROP TABLE reviews;
