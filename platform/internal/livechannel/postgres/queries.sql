-- name: HoldChannel :exec
INSERT INTO live_channels (record, relay, opened_at)
VALUES (@record, @relay, now())
ON CONFLICT (record) DO UPDATE SET relay = EXCLUDED.relay, opened_at = EXCLUDED.opened_at;

-- name: ReleaseChannel :exec
-- A channel's end forgets its holder only where no newer channel of
-- the record replaced it.
DELETE FROM live_channels WHERE record = @record AND relay = @relay;

-- name: ChannelHolder :one
SELECT relay FROM live_channels WHERE record = @record;
