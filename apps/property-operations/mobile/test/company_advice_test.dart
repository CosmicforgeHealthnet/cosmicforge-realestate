import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';
import 'support/fake_api.dart';

void main() {
  test(
    'Company advice checks recipient, grant scope, distinct reviewer, parent and outcome',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() async {
        client.close();
        await server.close(force: true);
      });
      final s = FakeApi().session(business), w = workspace(business);
      InboxAccess access({bool write = true, bool expired = false}) =>
          InboxAccess(
            w,
            MemberAuthority(business, personal, {
              'account_id': account,
              'role_name': 'Design team',
              'status': 'ACTIVE',
              'grants': [
                for (final cap in [
                  'professional:read',
                  if (write) 'professional:write',
                  'sales:read',
                  'sales:write',
                  'data_room:grant',
                ])
                  {
                    'capability': cap,
                    'scope_id': office,
                    'scope_kind': 'PROPERTY',
                    'deny': false,
                    'inherit': false,
                    'require_mfa': false,
                    'effective_at': '2025-01-01T00:00:00Z',
                    if (expired) 'expires_at': '2026-01-01T00:00:00Z',
                  },
              ],
            }),
          );
      final p = InboxProperty(office, 'Example', home);
      expect(
        () => CompanyWork(access(expired: true), p, 'data_room'),
        throwsA(Problem.denied),
      );
      expect(
        () => CompanyWork(
          access(),
          InboxProperty(home, 'Other', office),
          'professional_appointment',
        ),
        throwsA(Problem.denied),
      );
      expect(
        () => CompanyWork(access(), p, 'professional_finding'),
        throwsA(Problem.denied),
      );
      final work = CompanyWork(
        access(),
        p,
        'professional_finding',
        parent: sessionId,
      );
      final read = CompanyWork(
        access(write: false),
        p,
        'professional_finding',
        parent: sessionId,
      );
      bool wrong = false, stale = false, own = true, parent = false;
      int posted = 0;
      server.listen((req) async {
        final res = req.response;
        res.headers.contentType = ContentType.json;
        res.headers.add('X-Canonical-Property-ID', wrong ? office : home);
        expect(req.headers.value('Authorization'), 'Bearer ${s.accessToken}');
        final finding = {
          'id': personal,
          'scope_id': office,
          'property_id': office,
          'scope_kind': 'PROPERTY',
          'parent_id': parent ? business : sessionId,
          'version': stale ? 2 : 1,
          'kind': 'DEFECT',
          'state': 'RECORDED',
          'title': 'Design check',
          'last_actor_id': own ? account : business,
          'created_at': '2026-03-01T10:00:00Z',
        };
        void reply(Object v) {
          res.write(jsonEncode({'data': v}));
        }

        if (req.method == 'GET') {
          if (req.uri.path == work.path) {
            expect(req.uri.queryParameters['scope_id'], home);
            reply({
              'items': [finding],
              'offset': 0,
              'limit': 20,
            });
          } else {
            expect(req.uri.path, '${work.path}/$personal');
            reply({'record': finding, 'history': []});
          }
        } else {
          posted++;
          expect(req.headers.value('idempotency-key'), isNotEmpty);
          expect(req.uri.path, '${work.path}/$personal/transitions');
          final body = jsonDecode(await utf8.decoder.bind(req).join());
          expect(body['action'], 'ACCEPT');
          expect(body['version'], 1);
          reply({...finding, 'version': 2, 'state': 'ACCEPTED'});
        }
        await res.close();
      });
      final item = (await client.caseList(s, work, 0, null)).single;
      expect(item.separated, true);
      expect(item.actions, isNot(contains('ACCEPT')));
      Future<CompanyRecord> act(CompanyWork scope) => client.changeCase(
        s,
        scope,
        original: item,
        intent: client.newRequestReference(),
        action: 'ACCEPT',
        reason: 'Checked evidence',
        evidence: [],
      );
      await expectLater(act(work), throwsA(Problem.conflict));
      await expectLater(act(read), throwsA(Problem.denied));
      own = false;
      wrong = true;
      await expectLater(
        client.caseRead(s, work, personal),
        throwsA(Problem.contract),
      );
      wrong = false;
      parent = true;
      await expectLater(
        client.caseRead(s, work, personal),
        throwsA(Problem.contract),
      );
      parent = false;
      stale = true;
      await expectLater(act(work), throwsA(Problem.conflict));
      stale = false;
      expect(posted, 0);
      expect((await act(work)).state, 'ACCEPTED');
      expect(posted, 1);
    },
  );
  test(
    'Approval rechecks the room, policy revision, canonical property and digest without granting access',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() async {
        client.close();
        await server.close(force: true);
      });
      final s = FakeApi().session(business);
      final access = InboxAccess(
        workspace(business),
        MemberAuthority(business, personal, {
          'account_id': account,
          'role_name': 'Reviewer',
          'status': 'ACTIVE',
          'grants': [
            for (final capability in [
              'approvals:create',
              'professional:read',
              'data_room:grant',
            ])
              {
                'capability': capability,
                'scope_id': office,
                'scope_kind': 'PROPERTY',
                'effective_at': '2025-01-01T00:00:00Z',
                'inherit': false,
                'deny': false,
                'require_mfa': true,
              },
          ],
        }),
      );
      final work = CompanyWork(
        access,
        InboxProperty(office, 'Example', home),
        'data_room_grant',
        parent: sessionId,
      );
      var revision = 1, requests = 0;
      var locked = false, wrong = false;
      final tomorrow = DateTime.now().toUtc().add(const Duration(days: 2));
      final ends = DateTime.utc(tomorrow.year, tomorrow.month, tomorrow.day, 9);
      server.listen((req) async {
        final res = req.response;
        res.headers.contentType = ContentType.json;
        res.headers.add('X-Canonical-Property-ID', home);
        expect(req.headers.value('Authorization'), 'Bearer ${s.accessToken}');
        final path = req.uri.path;
        if (req.method == 'GET') {
          final visit = path.endsWith('/professional-appointments/$sessionId');
          if (!visit) expect(path, endsWith('/data-rooms/$personal'));
          res.write(
            jsonEncode({
              'data': {
                'record': {
                  'id': visit ? sessionId : personal,
                  'scope_id': office,
                  'property_id': office,
                  'scope_kind': 'PROPERTY',
                  'version': 1,
                  'kind': visit ? 'VALUER' : 'SALE',
                  'state': visit
                      ? 'ACCEPTED'
                      : locked
                      ? 'LOCKED'
                      : 'OPEN',
                  'title': visit ? 'Valuation' : 'Plans',
                  'created_at': '2026-03-01T10:00:00Z',
                },
                'history': [],
              },
            }),
          );
        } else {
          final create = path.endsWith('/approvals');
          if (!create) expect(path, endsWith('/approval-policies/evaluate'));
          final body = jsonDecode(await utf8.decoder.bind(req).join());
          expect(body['scope_id'], home);
          expect(body['operation'], {
            'domain': 'data_room_grant',
            'action': 'CREATE',
            'scope_id': office,
            'parent_id': sessionId,
            'subject_id': personal,
            'kind': 'VIEW_ONLY',
            'ends_at': ends.toIso8601String().replaceFirst('.000Z', 'Z'),
          });
          final data = {
            'policy': {
              'organisation_id': personal,
              'id': sessionId,
              'version': revision,
              'risk': 'HIGH',
              'action': 'PROFESSIONAL_DATA_ROOM_GRANT',
              'separation_of_duties': true,
              'distinct_across_levels': true,
              'levels': [
                {
                  'count': 1,
                  'capability': 'approvals:decide',
                  'require_mfa': true,
                },
              ],
            },
            'scope': {
              'organisation_id': personal,
              'kind': 'PROPERTY',
              'id': wrong ? home : office,
            },
          };
          if (create) {
            requests++;
            res.statusCode = 201;
          }
          res.write(
            jsonEncode({
              'data': {
                'operation_digest': 'a' * 64,
                if (create) ...{
                  'version': 1,
                  'approval': {
                    ...data,
                    'requester_id': account,
                    'state': 'PENDING',
                    'deadline': ends.toIso8601String(),
                    'id': business,
                  },
                } else ...{
                  ...data,
                  'required': true,
                },
              },
            }),
          );
        }
        await res.close();
      });
      final key = client.newRequestReference();
      Future<CompanyApprovalTerms> ask([
        CompanyApprovalTerms? previous,
      ]) async => (await client.roomApproval(
        s,
        work,
        roomId: personal,
        kind: 'VIEW_ONLY',
        ends: ends,
        reason: 'Review valuation',
        key: key,
        preview: previous,
      )).terms;
      final check = await ask();
      expect(check.request, isNull);
      revision = 2;
      await expectLater(ask(check), throwsA(Problem.conflict));
      revision = 1;
      locked = true;
      await expectLater(ask(check), throwsA(Problem.conflict));
      locked = false;
      wrong = true;
      await expectLater(ask(check), throwsA(Problem.contract));
      wrong = false;
      expect(requests, 0);
      expect((await ask(check)).request, business);
      expect(requests, 1);
    },
  );
}
