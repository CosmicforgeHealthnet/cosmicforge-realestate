import 'dart:convert';
import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'sale_test.dart' show account, record, id;

void main() {
  test(
    'Only a configured notice enables new grants. Existing consent can be withdrawn independently',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      const root = '/api/v1/owner/privacy',
          purpose = 'PRODUCT_ANALYTICS',
          now = '2026-07-01T10:00:00Z';
      final stored = <String, dynamic>{
        'purpose': purpose,
        'policy_version': 'old-v1',
        'decision': 'GRANTED',
        'decided_at': now,
      };
      final entry = <String, dynamic>{
        'id': id,
        'request_type': 'ACCESS',
        'status': 'SUBMITTED',
        'created_at': now,
        'due_at': '2026-08-01T10:00:00Z',
        'retained_categories': <String>[],
        'version': 1,
      };
      final decisions = <String>[];
      server.listen((r) async {
        final path = r.uri.path, token = r.headers.value('Authorization');
        final body = await utf8.decoder.bind(r).join();
        Object? answer;
        if (path.endsWith('/origin-access')) {
          expect(token, 'Bearer test-account');
          answer = {'origin': 'OWNER', 'access_token': 'fixture'};
        } else {
          expect(token, 'Bearer fixture');
          if (path == '$root/consents') {
            if (r.method == 'GET') {
              answer = [stored];
            } else {
              final input = jsonDecode(body);
              decisions.add(input['decision']);
              expect(
                input['policy_version'],
                input['decision'] == 'WITHDRAWN' ? 'old-v1' : noticeVersion,
              );
              stored.addAll(Map<String, dynamic>.from(input));
              answer = stored;
            }
          }
          if (path == '$root/requests') {
            if (r.method == 'GET') {
              answer = [entry];
            } else {
              expect(jsonDecode(body), {
                'request_type': 'ACCESS',
                'details': 'Review records',
              });
              answer = entry;
            }
          }
          if (path == '$root/requests/$id' ||
              path == '$root/requests/$record') {
            answer = entry;
          }
          if (path == '$root/requests/$id/verify') {
            expect(jsonDecode(body), isEmpty);
            entry.addAll({
              'version': 2,
              'status': 'VERIFIED_REQUESTER',
              'verified_at': now,
            });
            answer = entry;
          }
          if (path == '/api/v1/owner/reports/$record') {
            answer = {
              'id': record,
              'report_type': 'PRIVACY_EXPORT',
              'status': 'PROCESSING',
              'created_at': now,
            };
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
      final old = (await client.privacyPreferences(account)).single;
      Future<PrivacyChoice> change(PrivacyChoice previous) => client
          .changePrivacy(account, purpose, previous, null, client.newIntent());
      final withdrawn = await change(old);
      await expectLater(change(old), throwsA(Problem.conflict));
      expect(decisions, ['WITHDRAWN']);
      if (noticeAvailable) {
        expect((await change(withdrawn)).decision, 'GRANTED');
        expect(decisions, ['WITHDRAWN', 'GRANTED']);
      } else {
        await expectLater(change(withdrawn), throwsA(Problem.invalid));
        expect(decisions, ['WITHDRAWN']);
      }
      await expectLater(
        client.openPrivacy(account, 'UNKNOWN', '', client.newIntent()),
        throwsA(Problem.invalid),
      );
      final opened = await client.openPrivacy(
        account,
        'ACCESS',
        'Review records',
        client.newIntent(),
      );
      expect((await client.privacyRequests(account)).single.id, opened.id);
      await expectLater(
        client.privacyRequest(account, record),
        throwsA(Problem.contract),
      );
      expect(
        (await client.verifyPrivacy(
          account,
          opened,
          client.newIntent(),
        )).version,
        2,
      );
      await expectLater(
        client.verifyPrivacy(account, opened, client.newIntent()),
        throwsA(Problem.conflict),
      );
      entry.addAll({'report_id': record, 'status': 'FULFILLED', 'version': 3});
      await expectLater(
        client.privacyReport(account, opened),
        throwsA(Problem.conflict),
      );
      final refreshed = await client.privacyRequest(account, id);
      expect(
        (await client.privacyReport(account, refreshed)).available,
        isFalse,
      );
    },
  );
}
