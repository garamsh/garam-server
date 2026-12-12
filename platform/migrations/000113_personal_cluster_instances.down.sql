-- A person's installation holding more than one instance is reduced to
-- its first, since the narrower index admitted no more than one. This is
-- lossy: the removed instances take their keys, tokens and declarations.
DELETE FROM instances AS i
WHERE i.user_grn IS NOT NULL
  AND i.grn <> (SELECT min(o.grn) FROM instances AS o WHERE o.installation_grn = i.installation_grn);
DROP INDEX instances_user_installation_unique;
CREATE UNIQUE INDEX instances_user_installation_unique ON instances (installation_grn) WHERE user_grn IS NOT NULL;
