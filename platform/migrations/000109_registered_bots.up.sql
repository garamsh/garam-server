-- A personal bot registered with an organization, and the mail the
-- organization's members send it (ADR-0251).
--
-- A registration is a handshake. The bot's owner asks to register it
-- and an administrator accepts, or an administrator invites a member
-- and the member accepts with a bot. Only the bot's SOUL crosses: its
-- text and a version that the acceptance names, so a SOUL revised after
-- the administrator read it is not the one accepted. Ending a
-- registration keeps the row and its mail with the organization, since
-- what a bot builds there stays there.
--
-- The owner's membership is the registration's foreign key, so a person
-- who leaves or is removed from the organization takes their
-- registrations, and the mail they hold, with it. An invitation has no
-- bot yet: its SOUL, place and isolation are written when the owner
-- accepts it.
CREATE TABLE registered_bots (
    grn          text PRIMARY KEY,
    org_grn      text NOT NULL,
    owner_grn    text NOT NULL,
    name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 128),
    state        text NOT NULL CHECK (state IN ('requested', 'invited', 'active', 'ended')),
    started_by   text NOT NULL CHECK (started_by IN ('owner', 'organization')),
    -- Where the bot runs: on a member's PC, which its owner and their
    -- personal bots can open, or on a cluster, which only the
    -- organization's administrators can.
    runs_on      text CHECK (runs_on IN ('member_pc', 'cluster')),
    -- How well the bot is kept apart from what else runs where it does.
    -- It is reported, never a reason to refuse.
    isolation    text CHECK (isolation IN ('isolated', 'on_this_pc')),
    soul         text CHECK (char_length(soul) BETWEEN 1 AND 65536),
    soul_version integer CHECK (soul_version >= 1),
    created_at   timestamptz NOT NULL DEFAULT now(),
    decided_at   timestamptz,
    -- When where the bot runs or its isolation last changed while it
    -- was active. The organization is shown the change and is not asked
    -- again.
    place_changed_at timestamptz,
    ended_at     timestamptz,
    FOREIGN KEY (org_grn, owner_grn) REFERENCES org_members (org_grn, user_grn) ON DELETE CASCADE,
    CHECK (state IN ('invited', 'ended')
        OR (runs_on IS NOT NULL AND isolation IS NOT NULL AND soul IS NOT NULL AND soul_version IS NOT NULL)),
    CHECK ((state = 'ended') = (ended_at IS NOT NULL))
);

CREATE INDEX registered_bots_org_idx ON registered_bots (org_grn, created_at);
CREATE INDEX registered_bots_owner_idx ON registered_bots (org_grn, owner_grn);

-- `in` is mail a member sent a registered bot, waiting for the bot to
-- take it (`taken_at`); `out` is a reply the bot sent back to that
-- member, answering the mail named by `in_reply_to`. Nothing yet reads
-- or answers it as the bot: that is the bot's own credential (#2775).
CREATE TABLE registered_bot_mail (
    id          text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    bot_grn     text NOT NULL REFERENCES registered_bots (grn) ON DELETE CASCADE,
    person_grn  text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    direction   text NOT NULL CHECK (direction IN ('in', 'out')),
    body        text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 65536),
    in_reply_to text REFERENCES registered_bot_mail (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    taken_at    timestamptz
);

CREATE INDEX registered_bot_mail_waiting_idx ON registered_bot_mail (bot_grn, created_at)
    WHERE direction = 'in' AND taken_at IS NULL;
CREATE INDEX registered_bot_mail_person_idx ON registered_bot_mail (person_grn, created_at)
    WHERE direction = 'out';

-- A piece of mail is answered once.
CREATE UNIQUE INDEX registered_bot_mail_answer_idx ON registered_bot_mail (in_reply_to)
    WHERE direction = 'out';
