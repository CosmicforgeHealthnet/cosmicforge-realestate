import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/canonical_models.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test(
    'Only passwordless account actions are available from the app gateway',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final paths = <String>[];
      server.listen((r) async {
        paths.add(r.uri.path);
        final data = jsonDecode(await utf8.decoder.bind(r).join()) as Map;
        expect(data.containsKey('password'), isFalse);
        r.response.headers.contentType = ContentType.json;
        r.response.write(
          jsonEncode({
            'data': {'received': true},
          }),
        );
        await r.response.close();
      });
      expect(client, isNot(isA<HistoricalEntryApi>()));
      expect(client, isNot(isA<BusinessStaffApi>()));
      expect(client, isNot(isA<EnrollmentApi>()));
      for (final action in AccountAction.values) {
        await expectLater(
          client.canonicalAuth(action, {
            'email': 'owner@example.test',
            'password': 'invalid field',
          }),
          throwsA(Problem.invalid),
        );
      }
      await expectLater(
        client.canonicalAuth(AccountAction.login, {
          'email': 'owner@example.test',
          'phone': '+2348000000000',
        }),
        throwsA(Problem.invalid),
      );
      expect(paths, isEmpty);
      await client.canonicalAuth(AccountAction.login, {
        'email': 'owner@example.test',
      });
      await client.canonicalAuth(AccountAction.login, {
        'phone': '+2348000000000',
      });
      await client.canonicalAuth(AccountAction.register, {
        'email': 'owner@example.test',
        'display_name': 'Owner',
        'phone': '+2348000000000',
      });
      expect(paths, [
        '/api/v1/property-operations/auth/login',
        '/api/v1/property-operations/auth/login',
        '/api/v1/property-operations/auth/register',
      ]);
    },
  );
  test(
    'Canonical login rejects credentials on invalid gateway origins',
    () async {
      for (final value in [
        '',
        'http://example.invalid',
        'https://user@example.invalid',
        'https://example.invalid/api',
        'https://example.invalid?value=1',
      ]) {
        final client = Gateway(value);
        addTearDown(client.close);
        await expectLater(
          client.canonicalAuth(AccountAction.login, {
            'email': 'owner@example.test',
          }),
          throwsA(Problem.configuration),
        );
      }
    },
  );
}
