-- Every device has to be approved anew after this: the lists and what
-- waited for the devices go with the tables.
SET LOCAL lock_timeout = '5s';

DROP TABLE remote_leavings;
DROP TABLE remote_envelopes;
DROP TABLE remote_approvals;
DROP TABLE remote_key_documents;
DROP TABLE remote_devices;
DROP TABLE remote_list_entries;
DROP TABLE remote_lists;
