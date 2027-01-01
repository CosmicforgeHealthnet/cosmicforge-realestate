import 'dart:convert';
import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'sale_test.dart' show account, record, id, property, personal;

import 'package:cosmicforge_property_operations/src/owner_grants.dart';

void main() {
  test('Role ceilings exclude owner-only powers', () {
    expect(managerRoles.length, 5);
    expect(serviceRoles['LONG_LET_MANAGEMENT'], 'FULL_MANAGEMENT');
    expect(initialGrants['FULL_MANAGEMENT'], contains('listing.publish'));
    expect(
      initialGrants['SHORTLET_OPERATIONS'],
      isNot(contains('pricing.manage')),
    );
    for (final permissions in initialGrants.values) {
      expect(permissions, isNot(contains('access.revoke')));
    }
    for (final grants in managerRoles.values) {
      expect(grants, everyElement(isIn(delegable)));
      expect(grants, isNot(contains('ownership.manage')));
      expect(grants, isNot(contains('payout.manage')));
    }
    expect(managerRoles['INSPECTION_ONLY'], isNot(contains('pricing.manage')));
  });
  test(
    'Mandate authority stays inside the proposal and pending decisions are versioned',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      const root = '/api/v1/owner/manager-',
          now = '2026-07-01T10:00:00Z',
          end = '2027-07-01T10:00:00Z';
      const base = {
        'manager_ref_id': id,
        'manager_display_name': 'Test manager',
        'manager_domain': 'property-manager',
        'role_type': 'INSPECTION_ONLY',
        'property_id': property,
        'capabilities': ['property.view'],
        'fee_type': 'NONE',
        'expires_in_days': 14,
      };
      final offer = <String, dynamic>{
        ...base,
        'id': record,
        'status': 'SUBMITTED',
        'created_at': now,
        'expires_at': end,
      };
      const limits = {
        'capabilities': ['property.view'],
        'spend_limit_minor': 1000,
        'emergency_limit_minor': 0,
        'emergency_rule': 'OWNER_APPROVAL',
        'report_schedule': 'MONTHLY',
      };
      const term = {
        ...limits,
        'currency': 'NGN',
        'starts_at': now,
        'ends_at': end,
      };
      final row = <String, dynamic>{
        ...base,
        ...term,
        'id': id,
        'proposal_id': record,
        'permissions': {...term, 'version_no': 1, 'created_at': now},
        'permission_history': [],
        'version': 1,
        'status': 'PROPOSED',
        'allowed_next_statuses': ['ACCEPTED', 'TERMINATED'],
      };
      final approval = <String, dynamic>{
        'assignment_id': id,
        'id': record,
        'property_id': property,
        'manager_ref_id': id,
        'action': 'REPAIR',
        'digest': 'test',
        'version': 1,
        'state': 'PENDING',
        'expires_at': end,
        'created_at': now,
        'summary': 'Repair request',
        'payload': {'name': 'door'},
      };
      var writes = 0;
      server.listen((r) async {
        final path = r.uri.path, token = r.headers.value('Authorization');
        final body = await utf8.decoder.bind(r).join();
        Object? answer;

        if (path.endsWith('/switch')) {
          expect(token, 'Bearer test-account');
          answer = {
            'session_id': record,
            'access_token': 'scope',
            'access_token_expires_at': DateTime.now()
                .toUtc()
                .add(const Duration(minutes: 10))
                .toIso8601String(),
            'workspace': {
              'id': id,
              'kind': 'INDIVIDUAL',
              'name': 'Personal',
              'role': 'OWNER',
              'membership_version': 1,
            },
          };
        } else if (path.endsWith('/origin-access')) {
          expect(token, 'Bearer test-account');
          answer = {'origin': 'OWNER', 'access_token': 'fixture'};
        } else {
          expect(token, 'Bearer fixture');
          if (r.method != 'GET') {
            writes++;
            expect(r.headers.value("Idempotency-Key"), isNotEmpty);
          }
          final suffix = path.substring(root.length);
          if (suffix == 'proposals') {
            answer = r.method == 'GET' ? [offer] : offer;
          }
          if (suffix == 'proposals/$record/withdraw') {
            answer = {...offer, 'status': 'WITHDRAWN'};
          }
          if (suffix == 'assignments') {
            answer = r.method == 'GET' ? [row] : row;
          }
          if (suffix == 'approval-requests') {
            expect(r.uri.queryParameters['property_id'], property);
            answer = [approval];
          }
          if (suffix == 'approval-requests/$record/decision') {
            expect(jsonDecode(body)['version'], 1);
            answer = {
              ...approval,
              'state': jsonDecode(body)['decision'] == 'APPROVE'
                  ? 'APPROVED'
                  : 'REJECTED',
              'version': 2,
            };
          }
          if (suffix == 'assignments/$id') {
            if (r.method == 'PATCH') {
              expect(r.headers.value("If-Match"), isNotEmpty);
              row['version']++;
            }
            answer = row;
          }
          if (suffix == 'assignments/$id/activity') {
            answer = [];
          }
          if (suffix == 'assignments/$id/suspend') {
            row.addAll({
              'version': 4,
              'status': 'SUSPENDED',
              'allowed_next_statuses': ['ACTIVE', 'REVOKED'],
            });
            answer = row;
          }
          if (suffix == 'assignments/$id/resume') {
            row.addAll({
              'version': 5,
              'status': 'ACTIVE',
              'allowed_next_statuses': ['SUSPENDED', 'REVOKED'],
            });
            answer = row;
          }
          if (suffix == 'assignments/$id/revoke') {
            row.addAll({
              'version': 6,
              'status': 'REVOKED',
              'allowed_next_statuses': [],
            });
            answer = row;
          }
        }
        expect(answer, isNotNull);
        r.response.headers.contentType = ContentType.json;
        r.response.write(
          jsonEncode({
            'data': answer,
            'page': {'has_more': false},
          }),
        );
        await r.response.close();
      });
      Future<InboxRow> send(
        ManagerOperation op,
        InboxRow data, [
        InboxRow? before,
      ]) => client.manageAssignment(
        account,
        personal,
        op,
        data,
        client.newIntent(),
        row: before,
      );
      await expectLater(
        send(ManagerOperation.propose, {...base, 'capabilities': []}),
        throwsA(Problem.invalid),
      );
      await expectLater(
        send(ManagerOperation.propose, {
          ...base,
          'capabilities': ['pricing.manage'],
        }),
        throwsA(Problem.invalid),
      );
      final proposal = await send(ManagerOperation.propose, base);
      expect(
        (await send(ManagerOperation.withdraw, {}, proposal))['status'],
        'WITHDRAWN',
      );
      final second = await send(ManagerOperation.propose, base);
      await expectLater(
        send(ManagerOperation.assign, {
          ...term,
          'capabilities': ['assets.manage'],
        }, second),
        throwsA(Problem.invalid),
      );
      final initial = await send(ManagerOperation.assign, term, second);
      expect(
        (await client.managerPage(account, personal)).items.single['id'],
        id,
      );
      expect(
        (await client.managerPage(account, personal, assignment: id)).items,
        isEmpty,
      );
      await expectLater(
        send(ManagerOperation.edit, {
          ...limits,
          'emergency_limit_minor': 2000,
        }, initial),
        throwsA(Problem.invalid),
      );
      expect(writes, 4);
      await send(ManagerOperation.edit, limits, initial);
      await expectLater(
        send(ManagerOperation.edit, limits, initial),
        throwsA(Problem.conflict),
      );
      row.addAll({
        'status': 'ACTIVE',
        'version': 3,
        'allowed_next_statuses': ['SUSPENDED', 'REVOKED'],
      });
      final active = await client.managerAssignment(account, personal, id);
      const reason = {'reason_code': 'OWNER_REQUEST'};
      final paused = await send(ManagerOperation.suspend, reason, active);
      final resumed = await send(ManagerOperation.resume, reason, paused);
      await expectLater(
        send(ManagerOperation.approve, {}, {...approval, 'digest': 'stale'}),
        throwsA(Problem.conflict),
      );
      expect(
        (await send(ManagerOperation.reject, {}, approval))['state'],
        'REJECTED',
      );
      final revoked = await send(ManagerOperation.revoke, reason, resumed);
      await expectLater(
        send(ManagerOperation.resume, reason, revoked),
        throwsA(Problem.conflict),
      );
      expect(writes, 9);
    },
  );
}
