-- garam keeps no organization model key, sealed or not: an organization
-- registers its model routes and their keys on its own cluster, and
-- garam knows each route by the name and state its connector reports
-- (garam ADR-0341, garam#2715). The sealed values go with the table.
DROP TABLE model_keys;
