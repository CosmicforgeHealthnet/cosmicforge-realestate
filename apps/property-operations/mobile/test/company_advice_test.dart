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
}
