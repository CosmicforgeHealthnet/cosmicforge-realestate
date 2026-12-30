import 'dart:convert';
import 'package:flutter/foundation.dart';
import 'gateway.dart';
import 'generated.dart';

/// Only records explicitly downloaded by the assigned user can be edited.
/// Keep reference and form data in the OS secure store. Never store file bytes here.
class FieldQueue extends ChangeNotifier {
  final Gateway gateway;
  final String actor;
  final DateTime Function() clock;
  FieldQueue(this.gateway, this.actor, {DateTime Function()? now})
    : clock = now ?? DateTime.now;
  String get storageKey => '${gateway.storageKey}.field.$actor';
  Json records = {};
  bool busy = false;
  String? error;
  bool _closed = false;
  bool get active => !_closed && !gateway.expired.value;
  @override
  void dispose() {
    _closed = true;
    super.dispose();
  }

  Future<void> run(Future<void> Function() work) async {
    if (busy || !active) return;
    busy = true;
    error = null;
    notifyListeners();
    try {
      await work();
    } catch (e) {
      error = e is GatewayError
          ? e.toString()
          : 'Could not confirm changes. Check the connection and sync again.';
    } finally {
      busy = false;
      if (active) notifyListeners();
    }
  }

  Future<void> persist(Json next) async {
    if (!active) return;
    await gateway.storage.write(key: storageKey, value: jsonEncode(next));
    if (active) records = next;
  }

  Future<void> restore() => run(() async {
    final raw = await gateway.storage.read(key: storageKey);
    if (raw != null && active) {
      records = jsonDecode(raw) as Json;
    }
  });
  Future<void> download(P076Result t) => run(() async {
    if (t.assignee_id != actor ||
        !['ASSIGNED', 'REWORK', 'IN_PROGRESS'].contains(t.state)) {
      throw const GatewayError(403, 'UNAVAILABLE');
    }
    if ((records[t.id]?['queue'] as List?)?.isNotEmpty == true) {
      error = 'Sync pending changes first.';
      return;
    }
    if (records.length >= 20 && !records.containsKey(t.id)) {
      error = 'Remove a saved task before adding another.';
      return;
    }
    final snapshot = <String, dynamic>{
      for (final k in [
        'id',
        'title',
        'description',
        'version',
        'state',
        'assignee_id',
        'kind',
        'inspection',
      ])
        k: t.data[k],
    };
    await persist({
      ...records,
      t.id: {
        'task': snapshot,
        'queue': [],
        'status': 'Saved locally',
        'until': clock()
            .toUtc()
            .add(const Duration(hours: 12))
            .toIso8601String(),
      },
    });
  });
  bool usable(Json entry) =>
      entry['task']['assignee_id'] == actor &&
      DateTime.parse(entry['until']).isAfter(clock()) &&
      ![
        'Requires reconciliation',
        'Rejected',
        'Confirmed',
      ].contains(entry['status']);
  Future<void> remove(String id) => run(() async {
    if ((records[id]['queue'] as List).isNotEmpty) {
      error = 'Pending work cannot be removed before sync.';
      return;
    }
    await persist({...records}..remove(id));
  });
  Future<void> enqueue(String id, String op, {Json? answer}) => run(() async {
    final entry = records[id] as Json;
    final task = P076Result(entry['task']);
    final ops = List<Json>.from(entry['queue']);
    if (!usable(entry) || task.id != id || ops.length >= 100) {
      error = 'Refresh this assignment online before continuing.';
      return;
    }
    switch (op) {
      case 'TASK_START':
        if (!['ASSIGNED', 'REWORK'].contains(task.state) || ops.isNotEmpty) {
          throw const GatewayError(409, 'INVALID_STATE');
        }
      case 'TASK_SUBMIT':
        if (task.state != 'IN_PROGRESS' ||
            ops.isNotEmpty ||
            task.kind == 'INSPECTION' && task.inspection?.finished_at == null) {
          throw const GatewayError(409, 'INVALID_STATE');
        }
      case 'INSPECTION_RESPONSE':
        final inspection = task.inspection;
        if (task.state != 'IN_PROGRESS' ||
            inspection == null ||
            inspection.finished_at != null ||
            answer == null ||
            !inspection.items.any((i) => i.key == answer['item_key']) ||
            ops.any(
              (o) =>
                  o['op'] != op ||
                  o['payload']['item_key'] == answer['item_key'],
            )) {
          throw const GatewayError(409, 'INVALID_STATE');
        }
        if (![
              'PASS',
              'FAIL',
              'OBSERVATION',
              'NOT_APPLICABLE',
            ].contains(answer['result']) ||
            answer['result'] == 'FAIL' &&
                ![
                  'LOW',
                  'MEDIUM',
                  'HIGH',
                  'CRITICAL',
                ].contains(answer['severity'])) {
          throw const GatewayError(400, 'INVALID_RESULT');
        }
      default:
        throw const GatewayError(403, 'ONLINE_ONLY');
    }
    ops.add({
      'task_id': id,
      'op': op,
      'client_op_id': intent(),
      'expected_version': task.version,
      'recorded_at': clock().toUtc().toIso8601String(),
      if (op == 'INSPECTION_RESPONSE')
        'payload': {
          for (final k in [
            'item_key',
            'note',
            'result',
            'severity',
            'value',
            'evidence_media',
          ])
            if (answer![k] != null) k: answer[k],
        },
    });
    await persist({
      ...records,
      id: {...entry, 'queue': ops, 'status': 'Awaiting upload'},
    });
  });
  Future<void> sync() => run(() async {
    for (final id in records.keys.toList()) {
      if (!active) return;
      var entry = records[id] as Json;
      if (['Requires reconciliation', 'Rejected'].contains(entry['status'])) {
        continue;
      }
      final ops = List<Json>.from(entry['queue']);
      while (ops.isNotEmpty && active) {
        final op = ops.first;
        final response = await gateway.sdk.p147(
          key: op['client_op_id'],
          body: P147Body({
            'operations': [op],
          }),
        );
        final receipt = response.receipts.single;
        if (receipt.client_op_id != op['client_op_id'] ||
            ![
              'APPLIED',
              'REJECTED',
              'RECONCILIATION_REQUIRED',
            ].contains(receipt.outcome)) {
          throw const GatewayError(502, 'UNCONFIRMED');
        }
        ops.removeAt(0);
        final applied = receipt.outcome == 'APPLIED';
        entry = {
          ...entry,
          'queue': [...ops],
          'status': applied
              ? (ops.isEmpty ? 'Confirmed' : 'Awaiting upload')
              : receipt.outcome == 'REJECTED'
              ? 'Rejected'
              : 'Requires reconciliation',
          'reference': receipt.reconciliation_id ?? receipt.client_op_id,
          'reason': receipt.reason_code,
        };
        await persist({...records, id: entry});
        if (!applied) break;
      }
    }
  });
}
