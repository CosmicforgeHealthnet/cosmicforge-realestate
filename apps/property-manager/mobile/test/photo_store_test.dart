import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:property_manager/gateway.dart';
import 'package:property_manager/photo_store.dart';
import 'package:property_manager/generated.dart';
import 'package:property_manager/field_queue.dart';

void main() {
  late Directory temp;
  late VisitPhotos photos;
  final jpeg = Uint8List.fromList([
    255,
    216,
    255,
    ...utf8.encode('private offline visit photo'),
  ]);
  setUp(() async {
    FlutterSecureStorage.setMockInitialValues({});
    temp = await Directory.systemTemp.createTemp('pm-camera-test');
    photos = VisitPhotos(root: temp);
  });
  tearDown(() async {
    await temp.delete(recursive: true);
  });
  test('photo ciphertext is bound to the actor, visit and operation', () async {
    final id = intent(),
        secret = await photos.save(id, 'account-a / visit-a', jpeg);
    final path = File('${temp.path}/visit-evidence/$id.bin');
    final bytes = await path.readAsBytes();
    expect(bytes, hasLength(jpeg.length + 28));
    expect(latin1.decode(bytes), isNot(contains('private offline')));
    expect(await photos.read(id, 'account-a / visit-a', secret), jpeg);
    await expectLater(
      photos.read(id, 'account-b / visit-a', secret),
      throwsA(anything),
    );
    bytes[16] ^= 1;
    await path.writeAsBytes(bytes);
    await expectLater(
      photos.read(id, 'account-a / visit-a', secret),
      throwsA(anything),
    );
  });
  const task = '01900000-0000-7000-a000-000000000033';
  const media = '01900000-0000-7000-a000-000000000022';
  const info = {
    'id': task,
    'assignee_id': 'me',
    'state': 'IN_PROGRESS',
    'version': 7,
    'kind': 'GENERAL',
  };
  for (final stale in [true, false]) {
    test(
      stale
          ? 'reassigned visit stops before transmitting photo'
          : 'lost receipt resumes attachment without uploading the photo twice',
      () async {
        int uploads = 0, writes = 0;
        final keys = <String>{};
        final g = Gateway(
          transport: MockClient((req) async {
            http.Response response(Json d) =>
                http.Response(jsonEncode({'data': d}), 200);
            if (req.url.path.endsWith(task)) {
              return response({...info, if (stale) 'assignee_id': 'other'});
            }
            if (req.url.path.endsWith('/uploads')) {
              return response({
                'media': {'media_id': media},
                'upload': {
                  'method': 'PUT',
                  'url': 'http://127.0.0.1:5000/file',
                  'headers': {},
                },
              });
            }
            if (req.method == 'PUT') {
              uploads++;
              expect(req.bodyBytes, jpeg);
              return http.Response('', 200);
            }
            if (req.url.path.endsWith('/complete')) return response({});
            if (req.url.path.endsWith(media)) {
              return response({
                'media_id': media,
                'status': 'READY',
                'scan_status': 'CLEAN',
              });
            }
            expect(req.url.path.endsWith('offline-sync'), true);
            final op = jsonDecode(req.body)['operations'].single;
            expect(op.containsKey('sealed'), false);
            expect(op['payload']['media_id'], media);
            expect(op['payload']['captured_at'], op['recorded_at']);
            keys.add(op['client_op_id']);
            writes++;
            if (writes == 1) throw http.ClientException('Lost reply');
            return response({
              'receipts': [
                {'outcome': 'APPLIED', 'client_op_id': op['client_op_id']},
              ],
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
        final a = FieldQueue(g, 'me', photos: photos);
        await a.download(const P076Result(info));
        await a.addPhoto(task, jpeg, DateTime.now());
        expect(a.error, isNull);
        expect(a.records[task]['queue'], hasLength(1));
        final b = FieldQueue(g, 'me', photos: photos);
        await b.restore();
        await b.sync();
        final c = FieldQueue(g, 'me', photos: photos);
        await c.restore();
        await c.sync();
        expect(c.error, isNull);
        expect(uploads, stale ? 0 : 1);
        expect(writes, stale ? 0 : 2);
        expect(keys.length, stale ? 0 : 1);
        expect(
          c.records[task]['status'],
          stale ? 'Requires reconciliation' : 'Confirmed',
        );
        if (stale) await c.discard(task);
        expect(temp.listSync(recursive: true).whereType<File>(), isEmpty);
      },
    );
  }
}
