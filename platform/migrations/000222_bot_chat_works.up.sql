-- What a bot does for a chat turn (ADR-0418 decisions 1 and 2): the
-- work beside the turn and a row for each of its steps. They go with the
-- turn, so the deletion of a chat removes them in its one transaction.
--
-- Every word of them is sealed under the organization's space key, in
-- the columns name, words and output, each NULL where there is none. A
-- row holding no word has no key_version, and none is ever in plaintext.
SET LOCAL lock_timeout = '5s';

CREATE TABLE bot_chat_works (
    turn_id      uuid PRIMARY KEY REFERENCES bot_chat_turns (id) ON DELETE CASCADE,
    claim_id     uuid NOT NULL,
    key_version  integer,
    name         bytea,
    started_at   timestamptz NOT NULL DEFAULT now(),
    news_at      timestamptz,
    done         integer,
    total        integer,
    failed       boolean NOT NULL DEFAULT false,
    step_count   integer NOT NULL DEFAULT 0
);

-- seq tells a step in the order it was first reported, which is the
-- order the oldest go in.
CREATE TABLE bot_chat_steps (
    turn_id      uuid NOT NULL REFERENCES bot_chat_works (turn_id) ON DELETE CASCADE,
    step_id      text NOT NULL,
    seq          bigint GENERATED ALWAYS AS IDENTITY,
    parent_id    text,
    state        text NOT NULL CHECK (state IN ('running', 'done', 'failed', 'cancelled')),
    started_at   timestamptz NOT NULL,
    ended_at     timestamptz,
    key_version  integer,
    words        bytea,
    output       bytea,
    -- The bytes of the output in plaintext, which the work's bound
    -- counts, and when garam kept it, which its removal counts from.
    output_size  integer NOT NULL DEFAULT 0,
    output_at    timestamptz,
    cut_at       integer,
    cut_bytes    bigint,
    withheld     boolean NOT NULL DEFAULT false,
    exit_code    integer,
    -- A step past the work's number keeps its row with its id, state,
    -- times and exit code, and none of its parent, words or output, so
    -- that a later report of it is neither kept nor counted again.
    dropped      boolean NOT NULL DEFAULT false,
    PRIMARY KEY (turn_id, step_id)
);

-- The sealing reads every table it knows for plaintext rows each pass;
-- these hold none.
CREATE INDEX bot_chat_works_unsealed_idx ON bot_chat_works (turn_id) WHERE key_version = 0;
CREATE INDEX bot_chat_steps_unsealed_idx ON bot_chat_steps (turn_id) WHERE key_version = 0;
CREATE INDEX bot_chat_steps_output_idx ON bot_chat_steps (output_at) WHERE output IS NOT NULL;
