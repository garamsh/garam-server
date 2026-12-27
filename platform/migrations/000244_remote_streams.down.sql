SET LOCAL lock_timeout = '5s';

LOCK TABLE remote_lists, remote_leavings, remote_envelopes, remote_devices, remote_key_documents
    IN ACCESS EXCLUSIVE MODE;

DROP TRIGGER remote_lists_announce ON remote_lists;
DROP TRIGGER remote_devices_announce ON remote_devices;
DROP TRIGGER remote_key_documents_announce ON remote_key_documents;
DROP TRIGGER remote_envelopes_announce ON remote_envelopes;
DROP TRIGGER remote_leavings_announce ON remote_leavings;
DROP TRIGGER remote_envelopes_note_kept ON remote_envelopes;
DROP TABLE remote_streams;
DROP TABLE remote_kept_numbers;
DROP FUNCTION remote_announce();
DROP FUNCTION remote_note_kept();
