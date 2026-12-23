-- Cowork's home reads the organization's pages by their last change
-- (ADR-0416), as a search does.
CREATE INDEX cowork_nodes_recent ON cowork_nodes (org_grn, changed_at DESC, id DESC) WHERE trashed_at IS NULL;
