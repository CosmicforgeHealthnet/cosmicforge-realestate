import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test(
    'recovery sends no bearer, requires a valid proof and follows review status',
    () async {
      const id = '0193bc5e-f780-7000-8000-000000000001';
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      var sent = 0;
      final token = 't' * 43;
      server.listen((r) async {
        sent++;
        expect(r.headers.value('Authorization'), isNull);
        final body = jsonDecode(await utf8.decoder.bind(r).join());
        final res = r.response;
        res.headers.contentType = ContentType.json;
        void success(int code, Map<String, dynamic> data) {
          res.statusCode = code;
          res.write(jsonEncode({'data': data}));
        }

        switch (r.uri.path.split('/').last) {
          case 'identity-recovery':
            expect(body, {
              'account': {'phone': '+2348000000000'},
              'contact': {'email': 'new@example.test'},
            });
            success(202, {'challenge_id': id});
          case 'verify':
            success(200, {
              'recovery_token': token,
              'evidence_required': ['IDENTITY_DOCUMENT', 'PHOTO_WITH_DOCUMENT'],
            });
          case 'submit':
            res.statusCode = 409;
            res.write(
              jsonEncode({
                'error': {'code': 'EVIDENCE_NOT_READY'},
              }),
            );
          case 'status':
            expect(body, {'recovery_token': token});
            success(200, {
              'status': 'APPROVED',
              'ready_at': '2035-10-10T12:15:00Z',
            });
          case 'cancel':
            expect(body, {'cancel_code': 'fixture-notice'});
            res.statusCode = 204;
          default:
            fail('Unexpected recovery operation');
        }
        await res.close();
      });
      final challenge = await api.recoverContact(
        '+2348000000000',
        'new@example.test',
      );
      final proof = await api.proveContact(challenge, '123456');
      expect(proof.evidence, hasLength(2));
      await expectLater(
        api.recoveryStatus(proof.token, submitName: 'Fixture'),
        throwsA(Problem.scanning),
      );
      final state = await api.recoveryStatus(proof.token);
      expect(state.status, 'APPROVED');
      expect(state.ready!.toUtc().hour, 12);
      await expectLater(
        api.stopRecovery(token: token, notice: 'fixture-notice'),
        throwsA(Problem.invalid),
      );
      await api.stopRecovery(notice: 'fixture-notice');
      expect(sent, 5);
    },
  );
}
