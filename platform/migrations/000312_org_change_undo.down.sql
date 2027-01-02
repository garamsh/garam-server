DROP TRIGGER org_change_undoing ON org_changes;
DROP FUNCTION org_change_undoing();
DROP FUNCTION org_change_changed_by(bigint, bigint);
DROP FUNCTION org_change_touched(text, text, jsonb, jsonb);
DROP INDEX org_changes_item_idx;
