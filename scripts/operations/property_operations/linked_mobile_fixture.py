"""POJ-04 and POJ-05. Check verified linking or conflicting legacy accounts on a disposable signed gateway."""
import argparse
from pathlib import Path
import re
import secrets
from uuid import UUID

import mobile_gateway_fixture as mobile
import owner_mobile_fixture as owner
import process_fixture as fixture
import staff_mobile_fixture as staff


def submitted_identity(db):
    """Model the pre-existing submitted case without uploading an identity document."""
    user = UUID(db.sql(fixture.TARGET, "SELECT account_id FROM po_owner.owner_accounts WHERE status='ACTIVE';"))
    case = UUID(db.sql(staff.VERIFICATION_DB, f"""
        INSERT INTO verification_cases (verification_id,verification_type,subject_type,subject_domain,subject_id,
            status,provider,requested_by_service,requested_by_actor_domain,requested_by_actor_id,
            submitted_at,created_at,updated_at)
        VALUES (uuidv7(),'IDENTITY','USER','individual-owner','{user}','SUBMITTED','local-test',
            'individual-owner-service','individual-owner','{user}',now(),now(),now()) RETURNING verification_id;
    """))
    db.sql(fixture.TARGET, f"""
        INSERT INTO po_owner.verification_links (id,verification_id,verification_type,subject_type,subject_id,
            account_id,status,last_synced_at,created_at)
        VALUES(uuidv7(),'{case}','IDENTITY','USER','{user}','{user}','SUBMITTED',now(),now());
    """)
    print('Seeded a submitted identity case and pending Owner projection only', flush=True)
    return user, case


def approve(db, user, case):
    changed = db.sql(staff.VERIFICATION_DB, f"""
        UPDATE verification_cases SET status='VERIFIED', decided_at=statement_timestamp(),
            expires_at=statement_timestamp()+interval '1 hour', updated_at=statement_timestamp()
        WHERE verification_id='{case}' AND status='SUBMITTED' AND verification_type='IDENTITY'
            AND subject_domain='individual-owner' AND subject_type='USER' AND subject_id='{user}'
        RETURNING 1;
    """)
    if changed != '1':
        raise RuntimeError('Expected exactly one submitted fixture identity')
    print('Assigned a temporary synthetic identity decision in Verification', flush=True)


def check_one_account(db, user, employee, org):
    # The sandbox started empty. Check global counts as well as both exact
    # source identities, so extra unrelated accounts or grants also fail.
    summary = db.sql(fixture.TARGET, f"""
        SET search_path=property_operations,public;
        SELECT (SELECT count(*) FROM accounts), (SELECT count(*) FROM account_origins),
            (SELECT count(*) FROM origin_link_decisions), (SELECT count(*) FROM workspaces),
            (SELECT count(*) FROM legal_parties), (SELECT count(*) FROM memberships),
            (SELECT count(*) FROM property_workspace_grants),
            (SELECT count(*) FROM accounts a
                JOIN memberships p ON p.account_id=a.id AND p.state='ACTIVE' AND p.role='OWNER'
                    AND p.source_origin='OWNER' AND p.source_account_id='{user}'
                JOIN memberships b ON b.account_id=a.id AND b.state='ACTIVE' AND b.role='REPRESENTATIVE'
                    AND b.source_origin='BUSINESS' AND b.source_account_id='{employee}'
                    AND b.source_organisation_id='{org}' AND p.workspace_id<>b.workspace_id
                JOIN origin_link_decisions x ON x.account_id=a.id AND x.decision='SELF_ENROLLED'
                    AND x.origin='OWNER' AND x.source_account_id=p.source_account_id
                JOIN origin_link_decisions y ON y.account_id=a.id AND y.decision='BOTH_IDENTITIES_VERIFIED'
                    AND y.origin='BUSINESS' AND y.source_account_id=b.source_account_id);
    """)
    if summary != '1|2|2|2|2|2|0|1':
        raise RuntimeError('Expected one account, two exact source identities and no property grants')
    print('Confirmed one account, two source decisions, two legal parties and zero property grants', flush=True)


def run(runtime, mailbox):
    db = runtime['db']
    with mobile.mobile_gateway(runtime) as port:
        inputs = owner.setup_source(port, mailbox)
        user, case = submitted_identity(db)
        employee, org, business = mobile.setup_source(port, separate_login=True)
        login = mobile.post(port, 'login', {
            'email': business['EMAIL'], 'password': business['PASSWORD'], 'organisation_id': str(org),
        })
        proof = mobile.post(port, 'mfa/verify', {
            'mfa_token': login['mfa_token'], 'code': business.pop('SETUP_CODE'), 'recovery': True,
        })['access_token']
        staff.verify_business(db, port, proof, org)
        inputs.update({'BUSINESS_' + k: business[k] for k in ('EMAIL', 'PASSWORD', 'CODE')})
        inputs.update(ORGANISATION=str(org), IDENTITY_CASE=str(case))
        result = mobile.run_checkpoints(mobile.flutter_env(port, inputs), db, 'tool/local_linked_test.dart', [
            ('identity', lambda: approve(db, user, case)),
            ('authority', lambda: check_one_account(db, user, employee, org)),
        ])
        for step in re.findall(rb'PO_LINKED (login|identity|sync|personal|business|consent|replay|adopt|switch|refresh|logout|done)', result.stdout):
            print(f'Flutter linked journey reached {step.decode()}', flush=True)
        for status in re.findall(rb'PO_SYNC ([1-5][0-9]{2})', result.stdout):
            print(f'Owner signed identity sync HTTP {status.decode()}', flush=True)
        for state in re.findall(rb'PO_SYNC_CASE (SUBMITTED|VERIFIED|REJECTED|PROCESSING)', result.stdout):
            print(f'Owner signed identity projection {state.decode()}', flush=True)
        if result.returncode:
            for err in set(re.findall(rb'Problem\.([a-zA-Z]{1,28})', result.stdout)):
                if err in {b'denied', b'contract', b'revoked', b'expired', b'unavailable', b'limited', b'conflict',
                           b'linking', b'invalid', b'challenge', b'credentials'}:
                    print(f'Flutter observed {err.decode()}', flush=True)
            raise RuntimeError('Linked workspace Flutter test failed')


def project_conflicts(db):
    # Use the actual dry-run classifier over the three locally registered source
    # accounts. Fixture only: no approval, principal, grant or sealed import.
    review = Path(__file__).with_name('review.sql').read_text(encoding='utf-8')
    select = review.split('CREATE VIEW po_import.account_refs AS', 1)[1].split(';', 1)[0]
    totals = db.sql(fixture.TARGET, f"""
        WITH decisions AS ({select}), loaded AS (
            INSERT INTO property_operations.account_origins(origin,source_account_id,state)
            SELECT origin,source_account_id,state FROM decisions RETURNING state
        )
        SELECT count(*),count(*) FILTER(WHERE state='QUARANTINED'),
               count(*) FILTER(WHERE state='UNLINKED') FROM loaded;
    """)
    if totals != '3|2|1':
        raise RuntimeError('Expected exactly two matching and one independent source account')
    print('Applied review.sql account classification as disposable fixture input', flush=True)


def check_conflicts(db, user, collision, primary, *, after_rotation=False):
    totals = db.sql(fixture.TARGET, f"""
        SET search_path=property_operations,public;
        SELECT (SELECT count(*) FROM accounts), (SELECT count(*) FROM account_origins),
            (SELECT count(*) FROM account_origins WHERE state='QUARANTINED' AND account_id IS NULL
                AND ((origin='OWNER' AND source_account_id='{user}')
                  OR (origin='BUSINESS' AND source_account_id='{collision}'))),
            (SELECT count(*) FROM origin_link_decisions),
            (SELECT count(*) FROM origin_link_decisions WHERE origin='BUSINESS'
                AND source_account_id='{primary}' AND decision='SELF_ENROLLED'),
            (SELECT count(*) FROM workspaces), (SELECT count(*) FROM legal_parties),
            (SELECT count(*) FROM memberships), (SELECT count(*) FROM property_workspace_grants),
            (SELECT count(*) FROM sessions), (SELECT count(*) FROM origin_exchange_receipts),
            (SELECT count(*) FROM sessions WHERE source_origin='BUSINESS' AND source_account_id='{primary}'
                AND revoked_at IS NOT NULL AND revoke_reason='TOKEN_REUSE'),
            (SELECT count(*) FROM refresh_tokens),
            (SELECT count(*) FROM refresh_tokens a JOIN refresh_tokens b ON b.id=a.replaced_by
                AND b.session_id=a.session_id WHERE a.consumed_at IS NOT NULL);
    """)
    expected = '1|3|2|1|1|0|0|0|0|1|1|1|2|1' if after_rotation else '0|3|2|0|0|0|0|0|0|0|0|0|0|0'
    if totals != expected:
        raise RuntimeError(f'Unexpected conflict and token family counts {totals}')
    if after_rotation:
        consumed = db.sql(fixture.TARGET, f"""
            SELECT (SELECT count(*) FROM po_owner.mfa_recovery_codes
                        WHERE account_id='{user}' AND used_at IS NOT NULL),
                   count(*) FILTER(WHERE m.account_id='{collision}'),
                   count(*) FILTER(WHERE m.account_id='{primary}')
            FROM po_business.business_mfa_methods m
            JOIN po_business.business_mfa_recovery_codes c ON c.method_id=m.id
            WHERE m.status='ACTIVE' AND c.consumed_at IS NOT NULL;
        """)
        if consumed != '1|1|1':
            raise RuntimeError('Expected one consumed recovery code per source account')
        print('Verified one consumed recovery code on each of three source accounts', flush=True)
        print('Two unresolved aliases, one independent principal, zero grants and TOKEN_REUSE revocation', flush=True)
    else:
        print('Both conflicted exchanges left zero principals, sessions and grants', flush=True)


def run_conflict(runtime, mailbox):
    db = runtime['db']
    with mobile.mobile_gateway(runtime) as port:
        inputs = owner.setup_source(port, mailbox)
        user = UUID(db.sql(fixture.TARGET, "SELECT account_id FROM po_owner.owner_accounts WHERE status='ACTIVE';"))
        collision, org, duplicate = mobile.setup_source(
            port, organisation_name='Collision business', account_email=mailbox.recipient, pace=True)
        primary, independent_org, independent = mobile.setup_source(
            port, organisation_name='Independent business', pace=True)
        project_conflicts(db)
        for prefix, proof in (('BUSINESS_', duplicate), ('PRIMARY_', independent)):
            inputs.update({prefix + k: proof[k] for k in ('EMAIL', 'PASSWORD', 'CODE')})
        inputs.update(ORGANISATION=str(org), PRIMARY_ORGANISATION=str(independent_org), MODE='CONFLICT')
        result = mobile.run_checkpoints(mobile.flutter_env(port, inputs), db, 'tool/local_linked_test.dart', [
            ('conflict', lambda: check_conflicts(db, user, collision, primary)),
            ('revoked', lambda: check_conflicts(db, user, collision, primary, after_rotation=True)),
        ])
        for step in re.findall(rb'PO_CONFLICT (login|owner|business|primary|exchange|link|rotation|reuse|revoked|done)', result.stdout):
            print(f'Flutter conflict journey reached {step.decode()}', flush=True)
        if result.returncode:
            for err in set(re.findall(rb'Problem\.([a-zA-Z]{1,28})', result.stdout)):
                if err in {b'denied', b'contract', b'revoked', b'expired', b'unavailable', b'limited', b'conflict',
                           b'linking', b'invalid', b'challenge', b'credentials'}:
                    print(f'Flutter observed {err.decode()}', flush=True)
            raise RuntimeError('Conflict workspace Flutter test failed')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--pg-bin', type=Path)
    parser.add_argument('--nats-bin', type=Path)
    parser.add_argument('--conflict', action='store_true', help='Exercise unresolved aliases and refresh reuse')
    args = parser.parse_args()
    if not (mobile.MOBILE / '.dart_tool/package_config.json').is_file():
        parser.error('Resolve the mobile app dependencies offline first')
    mobile.binary('redis-server')
    mobile.binary('flutter')
    with owner.local_recipient(f'linked-{secrets.token_hex(12)}@fixture.invalid') as mailbox:
        def capture(db, paths, owner_public):
            return owner.notification(db, paths, owner_public, mailbox=mailbox)

        with fixture.running(pg_bin=args.pg_bin, nats_bin=args.nats_bin, owner_notification=capture,
                             linked_verification=None if args.conflict else staff.verification) as runtime:
            if args.conflict:
                run_conflict(runtime, mailbox)
                print('Flutter passed signed conflict quarantine and replay revocation.', flush=True)
                return
            run(runtime, mailbox)
    print('Flutter passed signed consent, one account, verified personal and Business adoption, '
          'scope selection, rotation and logout revocation.', flush=True)


if __name__ == '__main__':
    main()
