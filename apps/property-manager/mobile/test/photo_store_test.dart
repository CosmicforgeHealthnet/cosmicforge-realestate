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
  for (final failure in [403, 404, 503]) {
    test(
      'preflight $failure protects the photo and isolates permanent denial',
      () async {
        final other = '01900000-0000-7000-a000-000000000034';
        int checked = 0, writes = 0;
        final g = Gateway(
          transport: MockClient((req) async {
            if (req.url.path.endsWith(task)) {
              checked++;
              return http.Response('{"error":{"code":"PRECHECK"}}', failure);
            }
            expect(req.url.path.endsWith('offline-sync'), isTrue);
            final op = jsonDecode(req.body)['operations'].single;
            expect(op['task_id'], other);
            writes++;
            return http.Response(
              jsonEncode({
                'data': {
                  'receipts': [
                    {'outcome': 'APPLIED', 'client_op_id': op['client_op_id']},
                  ],
                },
              }),
              200,
            );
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
        final q = FieldQueue(g, 'me', photos: photos);
        await q.download(const P076Result(info));
        await q.addPhoto(task, jpeg, DateTime.now());
        await q.download(
          P076Result({...info, 'id': other, 'state': 'ASSIGNED'}),
        );
        await q.enqueue(other, 'TASK_START');
        await q.sync();
        final restored = FieldQueue(g, 'me', photos: photos);
        await restored.restore();
        await restored.sync();
        final denied = failure != 503;
        expect(checked, denied ? 1 : 2);
        expect(writes, denied ? 1 : 0);
        expect(
          restored.records[task]['status'],
          denied ? 'Requires reconciliation' : 'Awaiting upload',
        );
        expect(restored.records[task]['queue'].single['sealed'], isNotNull);
        if (denied) {
          expect(restored.usable(restored.records[task]), isFalse);
          expect(restored.records[other]['status'], 'Confirmed');
        }
        await restored.discard(task);
        expect(temp.listSync(recursive: true).whereType<File>(), isEmpty);
      },
    );
  }
  for (final stop in ['stale', 'receipt', 'scan', 'finish']) {
    final stale = stop == 'stale';
    test(
      stale
          ? 'reassigned visit stops before transmitting photo'
          : 'lost $stop resumes attachment without uploading the photo twice',
      () async {
        int uploads = 0, writes = 0, scans = 0, finishes = 0, tickets = 0;
        final keys = <String>{};
        final g = Gateway(
          transport: MockClient((req) async {
            http.Response response(Json d) =>
                http.Response(jsonEncode({'data': d}), 200);
            if (req.url.path.endsWith(task)) {
              return response({...info, if (stale) 'assignee_id': 'other'});
            }
            if (req.url.path.endsWith('/uploads')) {
              tickets++;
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
            if (req.url.path.endsWith('/complete')) {
              finishes++;
              if (stop == 'finish' && finishes == 1) {
                throw http.ClientException('Lost completion');
              }
              return response({});
            }
            if (req.url.path.endsWith(media)) {
              scans++;
              if (stop == 'scan' && scans == 1) {
                throw http.ClientException('Lost status');
              }
              return response({
                'media_id': media,
                'status': 'READY',
                'scan_status': 'CLEAN',
              });
            }
            expect(req.url.path.endsWith('offline-sync'), true);
            final op = jsonDecode(req.body)['operations'].single;
            expect(op.containsKey('sealed'), false);
            expect(op.containsKey('uploaded'), false);
            expect(op.containsKey('finished'), false);
            expect(op['payload']['media_id'], media);
            expect(op['payload']['captured_at'], op['recorded_at']);
            keys.add(op['client_op_id']);
            writes++;
            if (stop == 'receipt' && writes == 1) {
              throw http.ClientException('Lost reply');
            }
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
        expect(tickets, stale ? 0 : 1);
        expect(
          finishes,
          stale
              ? 0
              : stop == 'finish'
              ? 2
              : 1,
        );
        expect(
          scans,
          stale
              ? 0
              : stop == 'scan'
              ? 2
              : 1,
        );
        expect(
          writes,
          stale
              ? 0
              : stop == 'receipt'
              ? 2
              : 1,
        );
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
