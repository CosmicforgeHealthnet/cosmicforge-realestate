import 'dart:convert';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:property_manager/field_queue.dart';
import 'package:property_manager/gateway.dart';
import 'package:property_manager/generated.dart';

void main() {
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));
  const task = P076Result({
    'assignee_id': 'user1',
    'id': 'task123',
    'version': 2,
    'title': 'Roof visit',
    'description': 'North wing',
    'state': 'ASSIGNED',
    'kind': 'INSPECTION',
  });
  test(
    'company downloads are unavailable in personal and unrelated workspaces',
    () async {
      final q = FieldQueue(Gateway(), 'user1');
      final visit = P076Result({...task.data, 'firm_id': 'company'});
      await q.download(visit);
      expect(q.records, isEmpty);
      await q.download(visit, firm: 'company');
      expect(q.visible('company').single.key, task.id);
      expect(q.visible(null), isEmpty);
      expect(q.visible('elsewhere'), isEmpty);
      await q.enqueue(task.id, 'TASK_START');
      await q.sync(firm: 'elsewhere');
      expect(q.error, isNull);
      expect(q.records[task.id]['queue'], hasLength(1));
      final restored = FieldQueue(q.gateway, 'user1');
      await restored.restore();
      expect(restored.visible(null), isEmpty);
      expect(restored.visible('company').single.key, task.id);
    },
  );
  test(
    'an old queue cannot submit with a later login on the same gateway',
    () async {
      int calls = 0;
      final g = Gateway(
        transport: MockClient((_) async {
          calls++;
          return http.Response('{}', 403);
        }),
      );
      Future<void> signIn(String id) => g.remember({
        'access_token': id,
        'refresh_token': id,
        'access_token_expires_at': DateTime.now()
            .toUtc()
            .add(const Duration(minutes: 10))
            .toIso8601String(),
      });
      await signIn('first');
      final q = FieldQueue(g, 'user1');
      await q.download(task);
      await q.enqueue(task.id, 'TASK_START');
      await g.clear();
      await signIn('second');
      await q.sync();
      expect(calls, 0);
      expect(q.active, isFalse);
      final second = FieldQueue(g, 'user2');
      await second.restore();
      expect(second.records, isEmpty);
      await g.clear();
      await signIn('first');
      final first = FieldQueue(g, 'user1');
      await first.restore();
      expect(first.records[task.id]['queue'], hasLength(1));
    },
  );
  test(
    'separates users and refuses online-only work or expired downloads',
    () async {
      var now = DateTime.utc(2026, 1, 1);
      final g = Gateway();
      final q = FieldQueue(g, 'user1', now: () => now);
      await q.download(task);
      await q.enqueue(task.id, 'APPROVE_PAYMENT');
      expect(q.records[task.id]['queue'], isEmpty);
      final other = FieldQueue(g, 'user2');
      await other.restore();
      await other.download(task);
      expect(other.records, isEmpty);
      now = now.add(const Duration(hours: 13));
      await q.enqueue(task.id, 'TASK_START');
      expect(q.records[task.id]['queue'], isEmpty);
    },
  );
  test(
    'lost response retries the saved operation once and stops on reconciliation',
    () async {
      final keys = <String>[];
      final g = Gateway(
        transport: MockClient((req) async {
          final op = jsonDecode(req.body)['operations'].single;
          keys.add(op['client_op_id']);
          expect(req.headers['Idempotency-Key'], keys.first);
          if (keys.length == 1) throw http.ClientException('Lost reply');
          return http.Response(
            jsonEncode({
              'data': {
                'receipts': [
                  {
                    'outcome': 'RECONCILIATION_REQUIRED',
                    'client_op_id': keys.first,
                    'reason_code': 'VERSION_STALE',
                    'reconciliation_id': 'case123',
                  },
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
      final q = FieldQueue(g, 'user1');
      await q.download(task);
      await q.enqueue(task.id, 'TASK_START');
      await q.enqueue(task.id, 'TASK_START');
      expect(q.records[task.id]['queue'], hasLength(1));
      await q.sync();
      expect(q.error, isNotNull);
      final restored = FieldQueue(g, 'user1');
      await restored.restore();
      await restored.sync();
      await restored.sync();
      expect(keys, hasLength(2));
      expect(keys.first, keys.last);
      expect(restored.records[task.id]['status'], 'Requires reconciliation');
      expect(restored.records[task.id]['reference'], 'case123');
      expect(restored.records[task.id]['queue'], hasLength(1));
    },
  );
}
