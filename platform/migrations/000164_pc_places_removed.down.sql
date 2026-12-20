-- The PC places the up removed do not come back; the app's description
-- names a PC again.
UPDATE apps
SET description = 'Connects a cluster, a PC or any host garam-bot runs on, and applies what garam declares for it.'
WHERE grn = 'grn:root/iam/app/garam-bot-connector';
