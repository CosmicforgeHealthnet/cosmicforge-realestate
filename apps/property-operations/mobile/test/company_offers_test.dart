import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';
import 'support/fake_api.dart';

void main() {
  test(
    'Company offers bind the granted node, reject stale prices and keep publication independent',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() async {
        client.close();
        await server.close(force: true);
      });
      final s = FakeApi().session(business);
      InboxAccess auth({bool deny = false}) => InboxAccess(
        workspace(business),
        MemberAuthority(business, personal, {
          'account_id': account,
          'role_name': 'Publisher',
          'status': 'ACTIVE',
          'grants': [
            for (final capability in [
              'content:read',
              'content:write',
              'publication:approve',
            ])
              {
                'capability': capability,
                'scope_id': office,
                'scope_kind': 'PROPERTY',
                'effective_at': '2025-01-01T00:00:00Z',
                'inherit': false,
                'deny': deny,
                'require_mfa': true,
              },
          ],
        }),
      );
      final site = OfferSite('PROPERTY', office, home, 'Place');
      expect(
        () => OfferSite('PARCEL', office, home, 'Place'),
        throwsA(Problem.invalid),
      );
      final row = <String, dynamic>{
        'id': sessionId,
        'organisation_id': personal,
        'scope_id': office,
        'scope_kind': 'PROPERTY',
        'property_id': office,
        'kind': 'SALE',
        'state': 'IN_REVIEW',
        'title': 'Design villa',
        'version': 2,
        'amount_minor': 3000099,
        'currency': 'NGN',
        'attributes': {
          'terms': {'frequency': 'ONE_TIME'},
          'media': [business],
        },
        'created_at': '2026-03-01T10:00:00Z',
        'last_actor_id': account,
      };
      var requests = 0;
      var header = home;
      server.listen((req) async {
        final res = req.response;
        res.headers.contentType = ContentType.json;
        res.headers.add('X-Canonical-Property-ID', header);
        expect(req.headers.value('Authorization'), 'Bearer ${s.accessToken}');
        void answer(Object body) {
          res.write(jsonEncode({'data': body}));
        }

        if (req.method == 'GET') {
          if (req.uri.path == site.path) {
            expect(req.uri.queryParameters['scope_id'], home);
            answer({
              'items': [row],
              'limit': 20,
              'offset': 0,
            });
          } else {
            expect(req.uri.path, '${site.path}/$sessionId');
            answer({'record': row, 'history': []});
          }
        } else {
          requests++;
          expect(req.uri.path, '${site.path}/$sessionId/transitions');
          expect(req.headers.value('idempotency-key'), isNotEmpty);
          final body = jsonDecode(await utf8.decoder.bind(req).join());
          expect(body['action'], 'PUBLISH');
          expect(body['version'], 2);
          answer({...row, 'version': 3, 'state': 'PUBLISHED'});
        }
        await res.close();
      });
      final current = (await client.offerPage(
        s,
        auth(),
        site,
        0,
        'IN_REVIEW',
      )).single;
      expect(current.moves, isNot(contains('PUBLISH')));
      expect(current.separated, true);
      Future<CompanyOffer> publish({
        bool deny = false,
        bool confirmed = true,
      }) => client.writeOffer(
        s,
        auth(deny: deny),
        site,
        confirmed: confirmed,
        original: current,
        action: 'PUBLISH',
        intent: client.newRequestReference(),
        reason: 'Review complete',
      );
      await expectLater(publish(), throwsA(Problem.denied));
      row['last_actor_id'] = business;
      await expectLater(publish(deny: true), throwsA(Problem.denied));
      await expectLater(publish(confirmed: false), throwsA(Problem.invalid));
      row['amount_minor'] = 3000100;
      await expectLater(publish(), throwsA(Problem.conflict));
      row['amount_minor'] = 3000099;
      header = office;
      await expectLater(publish(), throwsA(Problem.contract));
      header = home;
      row['organisation_id'] = office;
      await expectLater(publish(), throwsA(Problem.contract));
      row['organisation_id'] = personal;
      expect(requests, 0);
      expect((await publish()).state, 'PUBLISHED');
      expect(requests, 1);
    },
  );
}
