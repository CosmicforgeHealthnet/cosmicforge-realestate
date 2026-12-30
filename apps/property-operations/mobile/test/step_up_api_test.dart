import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test(
    'Account step-up binds the channel, proof and canonical session',
    () async {
      const id = '0193bc5e-f780-7000-8000-000000000001';
      Session session({bool scoped = false}) => Session(
        accountId: id,
        id: id,
        accessToken: 'test-session',
        refreshToken: 'test-refresh',
        expiresAt: DateTime.utc(2035),
        workspaceId: scoped ? id : null,
        membershipVersion: scoped ? 1 : null,
      );
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(api.close);
      addTearDown(() => server.close(force: true));
      final log = <Map<String, dynamic>>[];
      String? override;
      server.listen((request) async {
        expect(request.method, 'POST');
        expect(request.headers.value('Authorization'), 'Bearer test-session');
        final body =
            jsonDecode(await utf8.decoder.bind(request).join())
                as Map<String, dynamic>;
        log.add(body);
        final challenge = request.uri.path.endsWith('/challenge');
        expect(
          request.uri.path,
          '/api/v1/property-operations/auth/step-up${challenge ? "/challenge" : ""}',
        );
        request.response.headers.contentType = ContentType.json;
        if (override == 'denied') {
          request.response.statusCode = 422;
          request.response.write(
            jsonEncode({
              'error': {'code': 'STEP_UP_METHOD_UNAVAILABLE'},
            }),
          );
        } else {
          request.response.statusCode = challenge ? 202 : 200;
          request.response.write(
            jsonEncode({
              'data': challenge
                  ? {
                      'challenge_id': id,
                      'channel': override ?? body['method'],
                      'expires_at': DateTime.now()
                          .toUtc()
                          .add(const Duration(minutes: 4))
                          .toIso8601String(),
                      'destination_hint': 'masked',
                    }
                  : {'verified': body['code'] != '111111'},
            }),
          );
        }
        await request.response.close();
      });
      final s = session();
      for (final method in ['EMAIL', 'SMS']) {
        final ticket = await api.requestAccountCode(s, method);
        expect(log.last, {'method': method});
        expect(ticket.hint, 'masked');
        expect(
          await api.confirmAccountProof(
            s,
            method,
            '123456',
            challenge: ticket.id,
          ),
          isTrue,
        );
        expect(log.last, {
          'method': method,
          'code': '123456',
          'challenge_id': id,
        });
      }
      expect(await api.confirmAccountProof(s, 'TOTP', '111111'), isFalse);
      expect(log.last, {'method': 'TOTP', 'code': '111111'});
      expect(
        await api.confirmAccountProof(s, 'RECOVERY_CODE', 'fixture'),
        isTrue,
      );
      expect(log.last, {'method': 'RECOVERY_CODE', 'code': 'fixture'});
      override = 'EMAIL';
      await expectLater(
        api.requestAccountCode(s, 'SMS'),
        throwsA(Problem.contract),
      );
      override = 'denied';
      await expectLater(
        api.requestAccountCode(s, 'EMAIL'),
        throwsA(Problem.methodUnavailable),
      );
      final count = log.length;
      for (final denied in <Future<dynamic> Function()>[
        () => api.requestAccountCode(s, 'TOTP'),
        () => api.requestAccountCode(session(scoped: true), 'SMS'),
        () => api.confirmAccountProof(
          session(scoped: true),
          'EMAIL',
          '123456',
          challenge: id,
        ),
        () => api.confirmAccountProof(s, 'EMAIL', '123456'),
        () => api.confirmAccountProof(s, 'SMS', '123456', challenge: 'bad'),
        () => api.confirmAccountProof(s, 'SMS', '12345', challenge: id),
        () => api.confirmAccountProof(s, 'TOTP', '123456', challenge: id),
      ]) {
        await expectLater(denied(), throwsA(Problem.invalid));
      }
      expect(log.length, count);
    },
  );
}
