-- A chat room of an organization's Cowork (ADR-0293): a chat_room node
-- whose people and bots talk together, and in which a meeting starts.
-- Each table goes with the room node, so purging the room deletes what
-- was said in it and its meetings, and an organization's rooms go with
-- its nodes.
--
-- Who is in a room: members and active registered bots of the
-- organization, kept as GRNs the store checked when they were added. A
-- member who writes in the room joins it.
CREATE TABLE cowork_room_members (
    room_id    uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    member_grn text NOT NULL,
    added_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (room_id, member_grn)
);

-- What is said in a room, oldest first by seq. The bytes count against
-- the organization's Cowork limit as its nodes do.
CREATE TABLE cowork_room_messages (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    seq        bigint GENERATED ALWAYS AS IDENTITY,
    room_id    uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    sender_grn text NOT NULL,
    body       text NOT NULL CHECK (octet_length(body) BETWEEN 1 AND 32768),
    sent_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (seq)
);

CREATE INDEX cowork_room_messages_room_idx ON cowork_room_messages (room_id, seq);

-- A meeting held in a room. Its notes are the body of its meeting page,
-- a page node made when it started; note_taker is the member or bot
-- asked to take them. A room holds one live meeting at a time.
CREATE TABLE cowork_meetings (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    room_id    uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    page_id    uuid NOT NULL UNIQUE REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    note_taker text,
    started_by text NOT NULL,
    started_at timestamptz NOT NULL DEFAULT now(),
    ended_at   timestamptz,
    CHECK (ended_at IS NULL OR ended_at >= started_at)
);

CREATE UNIQUE INDEX cowork_meetings_live_idx ON cowork_meetings (room_id) WHERE ended_at IS NULL;
CREATE INDEX cowork_meetings_room_idx ON cowork_meetings (room_id, started_at DESC);
