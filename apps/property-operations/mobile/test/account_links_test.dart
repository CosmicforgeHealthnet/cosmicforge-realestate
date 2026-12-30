import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const id = '0193bc5e-f780-7000-8000-000000000001',
      other = '0193bc5e-f780-7000-8000-000000000002';
  final proposal = <String, dynamic>{
    'id': id,
    'product': 'marketplace',
    'version': 3,
    'state': 'PENDING',
    'direction': 'INCOMING',
    'ownesto_id': 'AB2DE3GH45',
    'purpose': 'Match my accounts',
    'scopes': ['profile.basic'],
    'consent_hash': 'a' * 64,
    'created_at': '2026-07-14T09:00:00Z',
    'expires_at': DateTime.now()
        .toUtc()
        .add(const Duration(minutes: 10))
        .toIso8601String(),
  };
  test(
    'a pending ID cannot start sharing and unknown applications do not gain rights',
    () {
      final pending = {
        'product': 'property-operations',
        'can_link': false,
        'status': 'PENDING',
        'ownesto_id': '',
      };
      expect(OwnestoIdentity(pending).enabled, isFalse);
      expect(
        () => OwnestoIdentity({...pending, 'can_link': true}),
        throwsA(Problem.contract),
      );
      expect(rightsFor('marketplace'), contains('acquisitions.read'));
      expect(rightsFor('artisan'), isNot(contains('acquisitions.read')));
      expect(rightsFor('artisan'), contains('engagements.read'));
      expect(
        rightsFor('property-manager'),
        isNot(contains('engagements.read')),
      );
      expect(
        () =>
            LinkedItem(LinkPage.requests, {...proposal, 'product': 'unknown'}),
        throwsA(Problem.contract),
      );
    },
  );
  test(
    'incoming, outgoing, expired and invalid consent requests have distinct actions',
    () {
      LinkedItem read(Map<String, dynamic> changes) =>
          LinkedItem(LinkPage.requests, {...proposal, ...changes});
      expect(read({}).actions, ['approve', 'reject', 'report']);
      expect(read({'direction': 'OUTGOING'}).actions, ['cancel']);
      expect(read({'expires_at': '2000-01-01T10:00:00Z'}).actions, isEmpty);
      expect(() => read({'consent_hash': 'bad'}), throwsA(Problem.contract));
      expect(
        () => read({
          'scopes': ['property.write'],
        }),
        throwsA(Problem.contract),
      );
    },
  );
  test(
    'approval sends exactly the displayed consent hash and revision to the canonical account',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      final session = Session(
        id: id,
        accountId: other,
        accessToken: 'fixture-canonical',
        refreshToken: 'fixture-refresh',
        expiresAt: DateTime.now().add(const Duration(minutes: 10)),
      );
      int requests = 0;
      server.listen((r) async {
        requests++;
        expect(
          r.uri.path,
          '/api/v1/property-operations/link-requests/$id/approve',
        );
        expect(r.headers.value('Authorization'), 'Bearer fixture-canonical');
        expect(r.headers.value('Idempotency-Key'), other);
        expect(jsonDecode(await utf8.decoder.bind(r).join()), {
          'version': 3,
          'consent_hash': proposal['consent_hash'],
        });
        r.response.headers.contentType = ContentType.json;
        r.response.write(
          jsonEncode({
            'data': {
              'link': {
                'id': other,
                'version': 1,
                'product': 'marketplace',
                'state': 'ACTIVE',
                'sharing': 'OPEN',
                'scopes': ['profile.basic'],
                'ownesto_id': 'AB2DE3GH45',
                'approved_at': '2026-07-14T09:02:00Z',
              },
            },
          }),
        );
        await r.response.close();
      });
      final item = LinkedItem(LinkPage.requests, proposal);
      await expectLater(
        api.decideLink(session, item, 'cancel', other),
        throwsA(Problem.invalid),
      );
      final link = await api.decideLink(session, item, 'approve', other);
      expect(link.actions, ['revoke', 'flag']);
      expect(requests, 1);
    },
  );
}
