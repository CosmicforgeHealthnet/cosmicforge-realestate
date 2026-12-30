import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test(
    'previous identity requires consent and a requested method before attachment',
    () async {
      const id = '0193bc5e-f780-7000-8000-000000000001';
      final account = Session(
        accountId: id,
        id: '0193bc5e-f780-7000-8000-000000000002',
        accessToken: 'fixture-canonical',
        refreshToken: 'fixture-refresh',
        expiresAt: DateTime.now().add(const Duration(minutes: 10)),
      );
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      addTearDown(() => server.close(force: true));
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(api.close);
      var calls = 0;
      server.listen((r) async {
        calls++;
        expect(r.headers.value('Authorization'), 'Bearer fixture-canonical');
        expect(r.method, 'POST');
        final body = jsonDecode(await utf8.decoder.bind(r).join());
        final response = r.response;
        response.headers.contentType = ContentType.json;
        if (r.uri.path.endsWith('/identities/login')) {
          expect(body, {'email': 'previous@example.test'});
          response.statusCode = 202;
          response.write(
            jsonEncode({
              'data': {'channel': 'EMAIL', 'challenge_id': id},
            }),
          );
        } else {
          expect(
            r.uri.path,
            '/api/v1/property-operations/auth/identities/verify',
          );
          if (body['challenge_id'] == id) {
            expect(body, {
              'challenge_id': id,
              'code': '123456',
              'consent': true,
            });
            response.write(
              jsonEncode({
                'data': {
                  'status': 'MFA_REQUIRED',
                  'methods': ['EMAIL', 'RECOVERY_CODE'],
                  'mfa_token': 'fixture-company-code',
                },
              }),
            );
          } else {
            expect(body, {
              'code': '654321',
              'consent': true,
              'method': 'EMAIL',
              'mfa_token': 'fixture-company-code',
            });
            response.write(
              jsonEncode({
                'data': {'status': 'LINKED'},
              }),
            );
          }
        }
        await response.close();
      });
      final challenge = await api.startLink(account, 'previous@example.test');
      await expectLater(
        api.confirmLink(
          account,
          challenge: challenge,
          code: '123456',
          consent: false,
        ),
        throwsA(Problem.invalid),
      );
      final factor =
          await api.confirmLink(
                account,
                challenge: challenge,
                code: '123456',
                consent: true,
              )
              as CompanyFactor;
      await expectLater(
        api.confirmLink(
          account,
          factor: factor,
          method: 'TOTP',
          code: '654321',
          consent: true,
        ),
        throwsA(Problem.invalid),
      );
      expect(
        await api.confirmLink(
          account,
          factor: factor,
          method: 'EMAIL',
          code: '654321',
          consent: true,
        ),
        isA<IdentityLinked>(),
      );
      expect(calls, 3);
    },
  );
}
