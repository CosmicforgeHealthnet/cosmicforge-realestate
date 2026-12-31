import 'dart:convert';
import 'package:flutter/foundation.dart';
import 'gateway.dart';
import 'photo_store.dart';
import 'media.dart';
import 'generated.dart';

/// Only records explicitly downloaded by the assigned user can be edited.
/// Keep reference and form data in the OS secure store. Never store file bytes here.
class FieldQueue extends ChangeNotifier {
  final Gateway gateway;
  final int _session;
  final String actor;
  final DateTime Function() clock;
  final VisitPhotos photos;
  String progress = '';
  FieldQueue(
    this.gateway,
    this.actor, {
    DateTime Function()? now,
    this.photos = const VisitPhotos(),
  }) : _session = gateway.sessionGeneration,
       clock = now ?? DateTime.now;
  String get storageKey => '${gateway.storageKey}.field.$actor';
  Json records = {};
  bool busy = false;
  String? error;
  bool _closed = false;
  bool get active =>
      !_closed &&
      !gateway.expired.value &&
      _session == gateway.sessionGeneration;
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
      progress = '';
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
      // Do not guess which workspace an older sealed download belongs to.
      for (final id in records.keys.toList()) {
        final entry = records[id] as Json;
        if (entry.containsKey('workspace')) continue;
        try {
          final current = await gateway.sdk.p076(
            path: P076Path({'task_id': id}),
          );
          if (!active) return;
          if (current.id != id || current.assignee_id != actor) continue;
          await persist({
            ...records,
            id: {...entry, 'workspace': current.firm_id},
          });
        } catch (_) {
          error = 'Connect to recheck access to older visits.';
        }
      }
    }
  });
  Iterable<MapEntry<String, dynamic>> visible(String? firm) =>
      records.entries.where(
        (e) => e.value.containsKey('workspace') && e.value['workspace'] == firm,
      );
  Future<void> download(P076Result t, {String? firm}) => run(() async {
    if (t.firm_id != firm) {
      error = 'Open this visit from its assigned workspace.';
      return;
    }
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
        'workspace': firm,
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
                  o['op'] != 'TASK_EVIDENCE' &&
                  (o['op'] != op ||
                      o['payload']['item_key'] == answer['item_key']),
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

  String binding(String task, String op) => jsonEncode([storageKey, task, op]);
  Future<void> addPhoto(String id, Uint8List data, DateTime captured) =>
      run(() async {
        final entry = records[id] as Json;
        final task = P076Result(entry['task']);
        final ops = List<Json>.from(entry['queue']);
        if (!usable(entry) ||
            task.id != id ||
            !['IN_PROGRESS', 'REWORK'].contains(task.state) ||
            ops.any(
              (op) =>
                  !['TASK_EVIDENCE', 'INSPECTION_RESPONSE'].contains(op['op']),
            ) ||
            ops.length >= 100 ||
            ops.where((op) => op['op'] == 'TASK_EVIDENCE').length >= 10) {
          throw const GatewayError(409, 'INVALID_STATE');
        }
        if (data.length > limit ||
            !fileType(data).startsWith('image/') ||
            captured.isAfter(clock().add(const Duration(minutes: 5)))) {
          throw const GatewayError(422, 'INVALID_PHOTO');
        }
        final key = intent();
        final secret = await photos.save(key, binding(id, key), data);
        final at = captured.toUtc().toIso8601String();
        ops.add({
          'task_id': id,
          'op': 'TASK_EVIDENCE',
          'client_op_id': key,
          'expected_version': task.version,
          'recorded_at': at,
          'payload': {'kind': 'PHOTO', 'captured_at': at},
          'sealed': secret,
        });
        try {
          if (!active) {
            await photos.erase(key);
            return;
          }
          await persist({
            ...records,
            id: {...entry, 'queue': ops, 'status': 'Awaiting upload'},
          });
        } catch (_) {
          await photos.erase(key);
          rethrow;
        }
      });
  Future<void> discard(String id) => run(() async {
    final entry = records[id] as Json;
    final ops = List<Json>.from(entry['queue']);
    await persist({...records}..remove(id));
    if (records.containsKey(id)) return;
    for (final o in ops) {
      if (o.containsKey('sealed')) {
        await photos.erase(o['client_op_id']);
      }
    }
  });
  void updateProgress(String message) {
    progress = message;
    if (active) notifyListeners();
  }

  Future<void> sync({String? firm}) => run(() async {
    for (final id in visible(firm).map((e) => e.key).toList()) {
      if (!active) return;
      var entry = records[id] as Json;
      if (['Requires reconciliation', 'Rejected'].contains(entry['status'])) {
        continue;
      }
      final ops = List<Json>.from(entry['queue']);
      while (ops.isNotEmpty && active) {
        var op = ops.first;
        final key = op['client_op_id'] as String;
        if (op['sealed'] != null) {
          // Do not upload if the visit has been revoked or reassigned.
          P076Result? live;
          try {
            live = await gateway.sdk.p076(path: P076Path({'task_id': id}));
          } on GatewayError catch (e) {
            // Access was denied for this visit. A temporary outage must
            // leave the queue retryable, and a 401 ends the entire session.
            if (e.status != 403 && e.status != 404) rethrow;
          }
          if (live == null ||
              live.id != id ||
              live.firm_id != firm ||
              live.assignee_id != actor ||
              live.version != op['expected_version'] ||
              !['IN_PROGRESS', 'REWORK'].contains(live.state)) {
            await persist({
              ...records,
              id: {
                ...entry,
                'status': 'Requires reconciliation',
                'reason': live == null
                    ? 'ASSIGNMENT_UNAVAILABLE'
                    : 'ASSIGNMENT_CHANGED_BEFORE_UPLOAD',
              },
            });
            break;
          }
          if (!active) return;
          final bytes = await photos.read(key, binding(id, key), op['sealed']);
          if (!active) return;
          final media = await uploadMedia(
            gateway,
            bytes,
            key,
            null,
            updateProgress,
            uploaded: op['uploaded'],
            finished: op['finished'] == true,
            checkpoint: (media, finished) async {
              if (!active) throw const GatewayError(401, 'SIGNED_OUT');
              // Retain the Media ID and stage in secure storage only.
              // Never persist a signed PUT URL or replay a finished upload.
              op = {...op, 'uploaded': media, 'finished': finished};
              ops[0] = op;
              entry = {
                ...entry,
                'queue': [...ops],
              };
              await persist({...records, id: entry});
            },
          );
          if (!active) return;
          op =
              {
                  ...op,
                  'payload': {...op['payload'] as Json, 'media_id': media},
                }
                ..remove('sealed')
                ..remove('uploaded')
                ..remove('finished');
          ops[0] = op;
          entry = {
            ...entry,
            'queue': [...ops],
          };
          await persist({...records, id: entry});
          if (!active) return;
          await photos.erase(key);
        }
        updateProgress('Submitting saved work…');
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
        final applied = receipt.outcome == 'APPLIED';
        if (applied) {
          ops.removeAt(0);
        }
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
