-- The Org `consents` attribute is withdrawn without a mapping
-- (#2975): the tenant isolation consent exception that read it is
-- deleted, so a stored list decides nothing, and a document holding
-- one states an attribute the schema no longer admits. The key goes
-- from every stored Org document, so each then states exactly what
-- the schema admits.
--
-- References are not touched: entity_references has never held a
-- consent (they are an entity's parents, its org and its members),
-- and a tombstone's NULL document holds no key to strip.
UPDATE entities
SET document = document #- '{attrs,consents}'
WHERE entity_type = 'Iam::Org'
  AND document #> '{attrs,consents}' IS NOT NULL;