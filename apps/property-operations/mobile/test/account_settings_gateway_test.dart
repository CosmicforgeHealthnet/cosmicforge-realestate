import 'dart:convert';
import 'dart:io';

import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test(
    'account contact and notifications use the correct bearer and read back saved preferences',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final paths = <String>[];
      var enabled = true;
      Map<String, dynamic>? quiet;
      server.listen((request) async {
        final path = request.uri.path;
        paths.add('${request.method} $path');
        final content = await utf8.decoder.bind(request).join();
        final body = content.isEmpty
            ? <String, dynamic>{}
            : jsonDecode(content) as Map<String, dynamic>;
        final authorization = request.headers.value(
          HttpHeaders.authorizationHeader,
        );
        final canonical = path.startsWith('/api/v1/property-operations/');
        expect(
          authorization,
          canonical ? 'Bearer canonical-fixture' : 'Bearer owner-fixture',
        );
        request.response.headers.contentType = ContentType.json;
        if (path.endsWith('/auth/phone/confirm')) {
          expect(body, {
            'challenge_id': '0193bc5e-f780-7000-8000-000000000003',
            'code': '123456',
          });
          request.response.statusCode = HttpStatus.noContent;
        } else {
          if (path == '/api/v1/notifications/preferences' &&
              request.method == 'PUT') {
            final preferences = body['preferences'] as List;
            enabled = preferences.first['enabled'] as bool;
            quiet = body['quiet_hours'] as Map<String, dynamic>?;
          }
          final data = switch (path) {
            '/api/v1/property-operations/auth/origin-access' => {
              'access_token': 'owner-fixture',
            },
            '/api/v1/owner/me' => {
              'display_name': 'Test Owner',
              'phone_verified': true,
            },
            '/api/v1/property-operations/auth/phone/start' => {
              'challenge_id': '0193bc5e-f780-7000-8000-000000000003',
              'channel': 'SMS',
            },
            '/api/v1/notifications/preferences' => {
              'preferences': [
                {
                  'category': 'ACTIVITY',
                  'channel': 'EMAIL',
                  'enabled': enabled,
                },
              ],
              'quiet_hours': quiet,
            },
            _ => throw StateError('Unexpected fixture request'),
          };
          request.response.write(jsonEncode({'data': data}));
        }
        await request.response.close();
      });
      final session = Session(
        accountId: '0193bc5e-f780-7000-8000-000000000001',
        id: '0193bc5e-f780-7000-8000-000000000002',
        accessToken: 'canonical-fixture',
        refreshToken: 'fixture-refresh',
        expiresAt: DateTime.now().toUtc().add(const Duration(minutes: 5)),
      );
      final profile = await client.ownerContactInformation(session);
      expect(profile['display_name'], 'Test Owner');
      final code = await client.startContactChange(
        session,
        ContactKind.phone,
        '+2348030000008',
      );
      final confirmed = await client.confirmContactChange(
        session,
        ContactKind.phone,
        code['challenge_id'] as String,
        '123456',
      );
      expect(confirmed, isTrue);
      final result = await client.saveNotificationPreferences(session, [
        {'category': 'ACTIVITY', 'channel': 'EMAIL', 'enabled': false},
      ], null);
      expect((result['preferences'] as List).first['enabled'], isFalse);
      const window = {
        'start': '22:00',
        'end': '06:30',
        'timezone': 'Africa/Lagos',
      };
      final updated = await client.saveNotificationPreferences(session, [
        {'category': 'ACTIVITY', 'channel': 'EMAIL', 'enabled': true},
      ], window);
      expect(updated['quiet_hours'], window);
      final cleared = await client.saveNotificationPreferences(session, [
        {'category': 'ACTIVITY', 'channel': 'EMAIL', 'enabled': true},
      ], null);
      expect(cleared['quiet_hours'], isNull);
      expect(paths.sublist(paths.length - 2), [
        'PUT /api/v1/notifications/preferences',
        'GET /api/v1/notifications/preferences',
      ]);
    },
  );

  test('company creation sends the explicit idempotency key', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    final client = Gateway('http://127.0.0.1:${server.port}');
    addTearDown(client.close);
    addTearDown(() => server.close(force: true));
    final intent = client.newIntent();
    server.listen((request) async {
      final content = await utf8.decoder.bind(request).join();
      expect(request.method, 'POST');
      expect(request.uri.path, '/api/v1/property-operations/companies');
      expect(request.headers.value('idempotency-key'), intent);
      expect(jsonDecode(content), {'name': 'Test Company'});
      request.response.statusCode = HttpStatus.created;
      request.response.headers.contentType = ContentType.json;
      request.response.write(
        jsonEncode({
          'data': {
            'organisation_id': '0193bc5e-f780-7000-8000-000000000003',
            'organisation_state': 'DRAFT',
          },
        }),
      );
      await request.response.close();
    });
    final session = Session(
      accountId: '0193bc5e-f780-7000-8000-000000000001',
      id: '0193bc5e-f780-7000-8000-000000000002',
      accessToken: 'canonical-fixture',
      refreshToken: 'fixture-refresh',
      expiresAt: DateTime.now().toUtc().add(const Duration(minutes: 5)),
    );
    await client.createCanonicalCompany(session, 'Test Company', intent);
  });
}
