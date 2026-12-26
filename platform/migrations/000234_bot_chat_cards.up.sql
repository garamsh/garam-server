-- The cards a bot asks a person with in their chat (ADR-0432). A card
-- goes with the turn that asked it, so the deletion of a chat removes
-- it in its one transaction.
--
-- What it asks, its buttons, what garam says of their targets and the
-- answer are sealed under the organization's space key in the one
-- column sealed. Its kind, state, revision, times and whom it is
-- between are in plaintext, with no word of it.
SET LOCAL lock_timeout = '5s';

CREATE TABLE bot_chat_cards (
    id                uuid PRIMARY KEY,
    org_grn           text NOT NULL,
    bot_grn           text NOT NULL,
    person_grn        text NOT NULL,
    turn_id           uuid NOT NULL UNIQUE REFERENCES bot_chat_turns (id) ON DELETE CASCADE,
    kind              text NOT NULL,
    state             text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'answered', 'withdrawn')),
    revision          text NOT NULL,
    sealed            bytea NOT NULL,
    key_version       integer NOT NULL,
    asked_at          timestamptz NOT NULL DEFAULT now(),
    answered_at       timestamptz,
    answer_message_id uuid REFERENCES org_messages (id) ON DELETE SET NULL,
    -- The task's question this card draws, NULL for none.
    question_id       text,
    -- A card is never in plaintext: there is no column for one.
    CONSTRAINT bot_chat_cards_sealed_check CHECK (key_version > 0
        AND substring(sealed FOR 5) = '\x01'::bytea || int4send(key_version))
);

-- One card waits in a conversation.
CREATE UNIQUE INDEX bot_chat_cards_open_idx ON bot_chat_cards (org_grn, bot_grn, person_grn) WHERE state = 'open';
CREATE INDEX bot_chat_cards_person_idx ON bot_chat_cards (org_grn, person_grn, asked_at DESC, id DESC);
CREATE INDEX bot_chat_cards_bot_idx ON bot_chat_cards (bot_grn, asked_at);
CREATE INDEX bot_chat_cards_answer_idx ON bot_chat_cards (answer_message_id) WHERE answer_message_id IS NOT NULL;
CREATE INDEX bot_chat_cards_question_idx ON bot_chat_cards (question_id) WHERE question_id IS NOT NULL;
CREATE INDEX bot_chat_cards_unsealed_idx ON bot_chat_cards (id) WHERE key_version = 0;
