-- The readers of a name (000069) call grn_segments from a body kept as
-- text, which is resolved each time by the search path of who runs it.
-- pg_dump restores with an empty search path, where the call names
-- nothing, so a row whose CHECK reads a name was refused. Each body is
-- kept parsed instead: it holds the function it was defined with, and
-- pg_dump writes that function with its schema.
CREATE OR REPLACE FUNCTION grn_org(g text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT
RETURN COALESCE((grn_segments(g))[1], '');

CREATE OR REPLACE FUNCTION grn_service(g text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT
RETURN COALESCE((grn_segments(g))[2], '');

CREATE OR REPLACE FUNCTION grn_type(g text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT
RETURN COALESCE((SELECT a[cardinality(a) - 1] FROM (SELECT grn_segments(g) AS a) q), '');

CREATE OR REPLACE FUNCTION grn_id(g text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT
RETURN COALESCE((SELECT a[cardinality(a)] FROM (SELECT grn_segments(g) AS a) q), '');
