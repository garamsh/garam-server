-- The bodies 000069 gave them.
CREATE OR REPLACE FUNCTION grn_org(g text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT COALESCE((grn_segments(g))[1], '')
$$;

CREATE OR REPLACE FUNCTION grn_service(g text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT COALESCE((grn_segments(g))[2], '')
$$;

CREATE OR REPLACE FUNCTION grn_type(g text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT COALESCE((SELECT a[cardinality(a) - 1] FROM (SELECT grn_segments(g) AS a) q), '')
$$;

CREATE OR REPLACE FUNCTION grn_id(g text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT COALESCE((SELECT a[cardinality(a)] FROM (SELECT grn_segments(g) AS a) q), '')
$$;
