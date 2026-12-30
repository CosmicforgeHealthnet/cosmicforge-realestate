import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test(
    'Only a current account registration can be removed and 204 is required',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(api.close);
      addTearDown(() => server.close(force: true));
      final session = Session(
        accountId: '0193bc5e-f780-7000-8000-000000000001',
        id: '0193bc5e-f780-7000-8000-000000000002',
        accessToken: 'account',
        refreshToken: 'refresh',
        expiresAt: DateTime.now().add(const Duration(minutes: 10)),
      );
      const endpoint = '0193bc5e-f780-7000-8000-000000000003';
      const base = '/api/v1/notifications/push-endpoints';
      var lastSeen = '2026-03-16T08:30:00Z';
      var deletions = 0;
      server.listen((req) async {
        final auth = req.headers.value(HttpHeaders.authorizationHeader);
        final raw = await utf8.decoder.bind(req).join();
        req.response.headers.contentType = ContentType.json;
        if (req.uri.path.endsWith('auth/origin-access')) {
          expect(auth, 'Bearer account');
          expect(jsonDecode(raw), {'origin': 'OWNER'});
          req.response.write(
            jsonEncode({
              'data': {'access_token': 'owner'},
            }),
          );
        } else {
          expect(auth, 'Bearer owner');
          if (req.method == 'GET') {
            expect(req.uri.path, base);
            req.response.write(
              jsonEncode({
                'data': [
                  if (deletions < 2)
                    {
                      'endpoint_id': endpoint,
                      'platform': 'IOS',
                      'status': 'ACTIVE',
                      'provider': 'FCM',
                      'last_seen_at': lastSeen,
                      'created_at': '2026-03-16T08:00:00Z',
                    },
                ],
              }),
            );
          } else {
            expect(req.uri.path, '$base/$endpoint');
            expect(req.method, 'DELETE');
            deletions++;
            if (deletions == 1) {
              req.response.write(jsonEncode({'data': {}}));
            } else {
              req.response.statusCode = 204;
            }
          }
        }
        await req.response.close();
      });
      final initial = (await api.pushDevices(session)).single;
      expect(initial.label, 'iPhone or iPad · 000003');
      lastSeen = '2026-03-16T09:30:00Z';
      await expectLater(
        api.revokeDevice(session, initial),
        throwsA(Problem.conflict),
      );
      expect(deletions, 0);
      final checked = (await api.pushDevices(session)).single;
      await expectLater(
        api.revokeDevice(session, checked),
        throwsA(Problem.contract),
      );
      expect(await api.revokeDevice(session, checked), isTrue);
      expect(await api.pushDevices(session), isEmpty);
      expect(deletions, 2);
    },
  );
}
