DROP TABLE preview_sessions;
DROP TABLE live_channels;
UPDATE apps
SET machine_operations = array_remove(machine_operations,
                                      'GET /cluster-connection/v1alpha2/clusters/self/channel')
WHERE slug IN ('garam-bot-connector', 'garam-default-cluster');
