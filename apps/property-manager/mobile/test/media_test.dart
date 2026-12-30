import 'dart:convert';
import 'dart:typed_data';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:property_manager/gateway.dart';
import 'package:property_manager/media.dart';

void main() {
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));
  const id = '00000000-0000-4000-8000-000000000022';
  for (final mode in [
    'ready',
    'host',
    'header',
    'changed',
    'blocked',
    'unclean',
    'redirect',
    'logout',
  ]) {
    test('upload ticket and verified readback • $mode', () async {
      var writes = 0, completes = 0;
      late Gateway g;
      g = Gateway(
        transport: MockClient((req) async {
          http.Response response(Object obj) =>
              http.Response(jsonEncode({'data': obj}), 200);
          if (req.method == 'PUT') {
            writes++;
            expect(req.headers.containsKey('Authorization'), false);
            expect(req.headers.containsKey('Cookie'), false);
            expect(req.url.host, '127.0.0.1');
            expect(req.followRedirects, false);
            if (mode == 'logout') await g.clear();
            return http.Response('', mode == 'redirect' ? 307 : 200);
          }
          expect(req.headers['Authorization'], 'Bearer fixture');
          if (req.url.path.endsWith('/uploads')) {
            return response({
              'media': {'media_id': id},
              'upload': {
                'method': 'PUT',
                'url': mode == 'host'
                    ? 'https://untrusted.invalid/file'
                    : 'http://127.0.0.1:5000/file',
                'headers': {if (mode == 'header') 'Authorization': 'blocked'},
              },
            });
          }
          if (req.url.path.endsWith('/complete')) {
            completes++;
            return response({});
          }
          return response({
            'media_id': mode == 'changed' ? 'other' : id,
            'scan_status': mode == 'unclean' ? 'FAILED' : 'CLEAN',
            'status': mode == 'blocked' ? 'QUARANTINED' : 'READY',
          });
        }),
      );
      await g.remember({
        'access_token': 'fixture',
        'refresh_token': 'fixture',
        'access_token_expires_at': DateTime.now()
            .toUtc()
            .add(const Duration(minutes: 10))
            .toIso8601String(),
      });
      final result = uploadMedia(
        g,
        Uint8List.fromList([255, 216, 255, 1, 2]),
        intent(),
        null,
        (_) {},
      );
      if (mode == 'ready') {
        expect(await result, id);
      } else {
        await expectLater(result, throwsA(isA<GatewayError>()));
      }
      expect(writes, ['host', 'header'].contains(mode) ? 0 : 1);
      expect(
        completes,
        ['ready', 'changed', 'blocked', 'unclean'].contains(mode) ? 1 : 0,
      );
    });
  }
}
