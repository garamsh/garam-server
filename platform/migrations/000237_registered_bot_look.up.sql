-- How a registered bot is drawn, as its owner's PC says it: the names of
-- the parts, as personal_bots holds them. Null is a bot no PC told of.
ALTER TABLE registered_bots ADD COLUMN look jsonb CHECK (jsonb_typeof(look) = 'object');
