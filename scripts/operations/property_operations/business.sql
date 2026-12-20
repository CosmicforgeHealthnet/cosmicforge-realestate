-- The email candidate is deliberately a different account ID.
INSERT INTO business_accounts(id,email,display_name)
VALUES('01900000-0000-7000-8000-000000000001','office@example.invalid','Fixture Business'),
 ('01900000-0000-7000-8000-00000000000a','duplicate@example.invalid','Candidate'),
 ('01900000-0000-7000-8000-00000000000b','unrelated@example.invalid','Independent');
INSERT INTO business_mfa_methods(id,account_id,kind,status,key_id,encrypted_secret)
VALUES('01900000-0000-7000-8000-000000000003','01900000-0000-7000-8000-000000000001',
 'TOTP','PENDING','fixture-other-key',decode('0002ff00a33b','hex'));
INSERT INTO organisations(id,representative_account_id,name)
VALUES('01900000-0000-7000-8000-000000000010','01900000-0000-7000-8000-000000000001','Synthetic organisation');
INSERT INTO branches(id,organisation_id,name,timezone,currency)
VALUES('01900000-0000-7000-8000-000000000011','01900000-0000-7000-8000-000000000010','North','Africa/Lagos','NGN');
BEGIN;
INSERT INTO inventory_nodes(id,organisation_id,branch_id,kind,code,name,timezone,currency,created_by,updated_by)
SELECT id::uuid,'01900000-0000-7000-8000-000000000010','01900000-0000-7000-8000-000000000011',
 kind,code,code,'Africa/Lagos','NGN','01900000-0000-7000-8000-000000000001','01900000-0000-7000-8000-000000000001'
FROM (VALUES ('01900000-0000-7000-8000-000000000004','PROPERTY','SiteA'),
 ('01900000-0000-7000-8000-000000000005','BUILDING','BuildingA')) n(id,kind,code);
INSERT INTO inventory_edges(id,organisation_id,parent_id,child_id,relation,created_by)
VALUES('01900000-0000-7000-8000-000000000012','01900000-0000-7000-8000-000000000010',
 '01900000-0000-7000-8000-000000000004','01900000-0000-7000-8000-000000000005','CONTAINS',
 '01900000-0000-7000-8000-000000000001');
COMMIT;
INSERT INTO cost_centres(id,organisation_id,code,name,property_id,created_by)
VALUES('01900000-0000-7000-8000-000000000013','01900000-0000-7000-8000-000000000010','CC1',
 'Site A cost centre','01900000-0000-7000-8000-000000000004','01900000-0000-7000-8000-000000000001');
INSERT INTO financial_obligations(id,organisation_id,property_id,cost_centre_id,direction,category,
 counterparty_reference,source_type,source_reference,original_amount_minor,amount_minor,currency,
 due_on,created_by)
VALUES('01900000-0000-7000-8000-000000000014','01900000-0000-7000-8000-000000000010',
 '01900000-0000-7000-8000-000000000004','01900000-0000-7000-8000-000000000013','PAYABLE',
 'repairs','external-worker','MANUAL','fixture-invoice',12500,12500,'NGN','2026-03-15',
 '01900000-0000-7000-8000-000000000001');
INSERT INTO audit_events(id,organisation_id,action,target_type,target_id)
VALUES('01900000-0000-7000-8000-000000000009','01900000-0000-7000-8000-000000000010',
 'property.fixture','property','01900000-0000-7000-8000-000000000004');
