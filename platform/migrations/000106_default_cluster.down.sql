DELETE FROM instances WHERE installation_grn IN
    (SELECT grn FROM installations WHERE app_grn = 'grn:root/iam/app/garam-default-cluster');
DELETE FROM installations WHERE app_grn = 'grn:root/iam/app/garam-default-cluster';
DELETE FROM apps WHERE grn = 'grn:root/iam/app/garam-default-cluster';
