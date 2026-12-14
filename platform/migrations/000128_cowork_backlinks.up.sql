-- A body links a node as the markdown link `[name](node:<id>)`, so a bot
-- reads it as text (ADR-0298). cowork_node_links answers the ids a body
-- links, and its index answers a node's backlinks without reading every
-- body of the organization.
CREATE FUNCTION cowork_node_links(body text) RETURNS text[]
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
AS $$
    SELECT coalesce(array_agg(DISTINCT m[1]), '{}'::text[])
    FROM regexp_matches(body, '\]\(node:([0-9a-f-]{36})\)', 'g') AS m
$$;

CREATE INDEX cowork_nodes_links_idx ON cowork_nodes USING gin (cowork_node_links(body));
