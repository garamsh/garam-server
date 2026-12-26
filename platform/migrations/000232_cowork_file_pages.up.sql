-- Cowork's files screen reads the organization's files by their last
-- change, however many pages that are none lie between them.
CREATE INDEX cowork_nodes_files ON cowork_nodes (org_grn, changed_at DESC, id DESC) WHERE kind = 'file' AND trashed_at IS NULL;
