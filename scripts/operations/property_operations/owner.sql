-- Synthetic, non-login Owner rows. Deliberately reuse two Business UUIDs.
INSERT INTO owner_accounts(account_id,status,email,display_name,password_hash,password_changed_at,
 status_changed_at,created_at,updated_at)
VALUES
 ('01900000-0000-7000-8000-000000000001','ACTIVE','collision@example.invalid','Fixture Owner',
  '$argon2id$offline-fixture',now(),now(),now(),now()),
 ('01900000-0000-7000-8000-000000000002','PENDING_VERIFICATION','duplicate@example.invalid',
  'Pending Owner','$argon2id$offline-fixture',now(),now(),now(),now());
INSERT INTO mfa_totp_credentials(credential_id,account_id,status,secret_ciphertext,key_id,created_at)
VALUES('01900000-0000-7000-8000-000000000003','01900000-0000-7000-8000-000000000001','PENDING',
 decode('0001fffda23b','hex'),'fixture-key',now());
INSERT INTO properties(id,owner_account_id,status,category,property_type,title,timezone,created_at,updated_at)
VALUES('01900000-0000-7000-8000-000000000004','01900000-0000-7000-8000-000000000001',
 'ACTIVE','RESIDENTIAL','HOUSE','SiteA','Africa/Lagos',now(),now());
INSERT INTO ownership_records(id,property_id,claimant_account_id,claim_type,status,is_primary,created_at,updated_at)
VALUES('01900000-0000-7000-8000-0000000000f0','01900000-0000-7000-8000-000000000004',
 '01900000-0000-7000-8000-000000000001','JOINT','CONFLICT',true,now(),now());
INSERT INTO ownership_parties(id,ownership_record_id,property_id,party_role,account_id,display_name,share_bps,status,created_at,updated_at)
VALUES('01900000-0000-7000-8000-0000000000f1','01900000-0000-7000-8000-0000000000f0','01900000-0000-7000-8000-000000000004',
 'CO_OWNER','01900000-0000-7000-8000-000000000002','Synthetic co-owner',4000,'ACTIVE',now(),now());
INSERT INTO property_units(id,property_id,unit_type,label,parent_unit_id,created_at,updated_at)
VALUES('01900000-0000-7000-8000-000000000005','01900000-0000-7000-8000-000000000004',
 'BUILDING','Block A',NULL,now(),now()),
 ('01900000-0000-7000-8000-000000000006','01900000-0000-7000-8000-000000000004',
 'UNIT','Unit A','01900000-0000-7000-8000-000000000005',now(),now());
INSERT INTO professional_appointments(id,owner_account_id,property_id,purpose,scope,professional_ref,
 professional_label,status,quote_amount_minor,currency,created_at,updated_at,payment_intent_ref,paid_minor)
VALUES('01900000-0000-7000-8000-000000000007','01900000-0000-7000-8000-000000000001',
 '01900000-0000-7000-8000-000000000004','INSPECTION','Check roofing',
 '01900000-0000-7000-8000-000000000008','Fixture inspector','APPOINTED',10500,'NGN',now(),now(),
 'fixture-payment',5000);
INSERT INTO audit_events(audit_id,occurred_at,service,action,actor_type,target_type,target_id,result)
VALUES('01900000-0000-7000-8000-000000000009',now(),'individual-owner-service','property.fixture',
 'SYSTEM','property','01900000-0000-7000-8000-000000000004','SUCCESS');
