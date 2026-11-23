-- One row per post the earn rules have decided, written in the same transaction as the decision.
-- The per-day qualified post count reads it, so it no longer depends on how long inbound_events
-- (dedupe only) is retained. A post is decided once: a later post.created for the same post_id
-- (edited content, new event_id) earns nothing extra. Deleted posts keep their row (Spec §1.2).

-- +goose Up
CREATE TABLE post_decisions (
    user_id    text        NOT NULL,
    post_id    text        NOT NULL,
    action_day date        NOT NULL,
    qualified  boolean     NOT NULL,
    outcome    text        NOT NULL,
    event_id   text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, post_id)
);

CREATE INDEX post_decisions_qualified_day_idx ON post_decisions (user_id, action_day) WHERE qualified;

INSERT INTO post_decisions (user_id, post_id, action_day, qualified, outcome, event_id, created_at)
SELECT DISTINCT ON (user_id, qualified_post_id)
       user_id, qualified_post_id, action_day, true, COALESCE(result ->> 'outcome', 'awarded'), event_id, received_at
FROM inbound_events
WHERE qualified_post_id IS NOT NULL
ORDER BY user_id, qualified_post_id, received_at;

DROP INDEX inbound_events_qualified_posts_idx;
ALTER TABLE inbound_events
    DROP COLUMN user_id,
    DROP COLUMN action_day,
    DROP COLUMN qualified_post_id;

-- +goose Down
ALTER TABLE inbound_events
    ADD COLUMN user_id text NULL,
    ADD COLUMN action_day date NULL,
    ADD COLUMN qualified_post_id text NULL;

UPDATE inbound_events e
SET user_id = d.user_id, action_day = d.action_day, qualified_post_id = CASE WHEN d.qualified THEN d.post_id END
FROM post_decisions d
WHERE d.event_id = e.event_id;

CREATE INDEX inbound_events_qualified_posts_idx ON inbound_events (user_id, action_day)
    WHERE qualified_post_id IS NOT NULL;

DROP TABLE post_decisions;
