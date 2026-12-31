import 'package:flutter/material.dart';
import 'gateway.dart';
import 'inspection_location.dart';
import 'generated.dart';
import 'field_queue.dart';
import 'media.dart';

class FieldDownloads extends StatelessWidget {
  final FieldQueue queue;
  final VoidCallback reload;
  final String? firm;
  const FieldDownloads(this.queue, this.reload, {this.firm, super.key});
  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: queue,
    builder: (context, _) => Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: const Text('Saved visits'),
          subtitle: const Text('Available for 12 hours on this device.'),
          trailing: IconButton(
            tooltip: 'Sync saved work',
            onPressed: queue.busy
                ? null
                : () async {
                    await queue.sync(firm: firm);
                    if (context.mounted) reload();
                  },
            icon: const Icon(Icons.sync),
          ),
        ),
        if (queue.busy) const LinearProgressIndicator(),
        if (queue.progress.isNotEmpty) Text(queue.progress),
        if (queue.error != null) Text(queue.error!),
        for (final pair in queue.visible(firm))
          visit(context, pair.key, pair.value),
        const Divider(),
      ],
    ),
  );
  Future<void> capture(BuildContext context, String id) async {
    if (queue.busy || !queue.active || queue.gateway.picking) return;
    queue.gateway.picking = true;
    try {
      final bytes = await chooseProof(true);
      final at = queue.clock();
      if (bytes == null || !context.mounted || !queue.active) return;
      final ok = await showDialog<bool>(
        context: context,
        builder: (c) => AlertDialog(
          title: const Text('Save photo for sync?'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Image.memory(bytes, height: 200),
                const Text(
                  'Encrypted on this device. When you sync or resume, we will check the assignment before uploading.',
                ),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(c, false),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(c, true),
              child: const Text('Save for sync'),
            ),
          ],
        ),
      );
      if (ok == true && context.mounted && queue.active) {
        await queue.addPhoto(id, bytes, at);
      }
    } catch (_) {
      if (context.mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(
            content: Text(
              'Could not save this photo. Check camera permission and storage.',
            ),
          ),
        );
      }
    } finally {
      queue.gateway.picking = false;
    }
  }

  Widget visit(BuildContext context, String id, Json entry) {
    final t = P076Result(entry['task']);
    final valid = queue.usable(entry);
    final ops = List<Json>.from(entry['queue']);
    final check = t.inspection;
    return Card(
      child: ExpansionTile(
        title: Text(valid ? t.title : 'Visit · ${id.substring(id.length - 6)}'),
        subtitle: Text('${entry['status']} · ${ops.length} pending'),
        childrenPadding: const EdgeInsets.all(14),
        children: [
          if (entry['reference'] != null)
            SelectableText('Receipt · ${entry["reference"]}'),
          if (entry['reason'] != null)
            Text(
              (entry['reason'] as String).toLowerCase().replaceAll('_', ' '),
            ),
          if (valid) ...[
            Text(t.description),
            if (['IN_PROGRESS', 'REWORK'].contains(t.state) &&
                !ops.any(
                  (o) => o['op'] == 'TASK_SUBMIT' || o['op'] == 'TASK_START',
                ))
              OutlinedButton.icon(
                onPressed: queue.busy ? null : () => capture(context, id),
                icon: const Icon(Icons.camera_alt_outlined),
                label: const Text('Capture offline photo'),
              ),
            for (final o in ops)
              if (o['op'] == 'TASK_EVIDENCE')
                ListTile(
                  title: const Text('Visit photo'),
                  subtitle: Text(
                    o['sealed'] == null
                        ? 'Uploaded · awaiting receipt'
                        : 'Encrypted · awaiting upload',
                  ),
                ),
            if (['ASSIGNED', 'REWORK'].contains(t.state) && ops.isEmpty)
              FilledButton(
                onPressed: queue.busy
                    ? null
                    : () => queue.enqueue(id, 'TASK_START'),
                child: const Text('Save start for sync'),
              ),
            if (t.state == 'IN_PROGRESS' &&
                check != null &&
                check.finished_at == null)
              for (final item in check.items)
                if (!ops.any((op) => op['payload']?['item_key'] == item.key))
                  Observation(
                    item,
                    check,
                    (v) => queue.enqueue(id, 'INSPECTION_RESPONSE', answer: v),
                    key: ValueKey(item.key),
                  )
                else
                  ListTile(
                    title: Text(item.label),
                    subtitle: const Text('Awaiting upload'),
                  ),
            if (t.state == 'IN_PROGRESS' &&
                ops.isEmpty &&
                (t.kind != 'INSPECTION' || check?.finished_at != null))
              FilledButton(
                onPressed: queue.busy
                    ? null
                    : () => queue.enqueue(id, 'TASK_SUBMIT'),
                child: const Text('Queue for review'),
              ),
          ] else if (entry['status'] == 'Requires reconciliation')
            Text(
              [
                    'ASSIGNMENT_UNAVAILABLE',
                    'ASSIGNMENT_CHANGED_BEFORE_UPLOAD',
                  ].contains(entry['reason'])
                  ? 'Photo held on this device. Check assignment access with your supervisor.'
                  : 'Review the conflict in Inbox before continuing.',
            )
          else if (entry['status'] == 'Confirmed')
            const Text('Refresh the live task before continuing.')
          else
            const Text('Refresh the assignment online.'),
          if (ops.isNotEmpty)
            TextButton(
              onPressed: queue.busy
                  ? null
                  : () async {
                      final ok = await showDialog<bool>(
                        context: context,
                        builder: (c) => AlertDialog(
                          title: const Text('Discard local changes?'),
                          content: const Text(
                            'Unsynced answers and photos will be lost. This cannot cancel work already received by the server.',
                          ),
                          actions: [
                            TextButton(
                              onPressed: () => Navigator.pop(c, false),
                              child: const Text('Keep'),
                            ),
                            FilledButton(
                              onPressed: () => Navigator.pop(c, true),
                              child: const Text('Discard'),
                            ),
                          ],
                        ),
                      );
                      if (ok == true && queue.active) {
                        await queue.discard(id);
                      }
                    },
              child: const Text('Discard pending work'),
            ),
          if (ops.isEmpty)
            TextButton(
              onPressed: queue.busy ? null : () => queue.remove(id),
              child: const Text('Remove download'),
            ),
        ],
      ),
    );
  }
}

class Observation extends StatefulWidget {
  final P076ResultInspectionItemsItem item;
  final P076ResultInspection check;
  final Future<void> Function(Json) save;
  const Observation(this.item, this.check, this.save, {super.key});
  @override
  State<Observation> createState() => _ObservationState();
}

class _ObservationState extends State<Observation> {
  String? result;
  String severity = 'NONE';
  final note = TextEditingController(), value = TextEditingController();
  bool busy = false;
  String? error;
  late final previous = widget.check.responses
      .where((r) => r.item_key == widget.item.key)
      .firstOrNull;
  @override
  void initState() {
    super.initState();
    result = previous?.result;
    severity = previous?.severity ?? 'NONE';
    note.text = previous?.note ?? '';
    value.text = previous?.value ?? '';
  }

  @override
  void dispose() {
    note.dispose();
    value.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: Text(widget.item.label),
    subtitle: Text(
      previous?.result ?? (widget.item.required ? 'Required' : 'Optional'),
    ),
    children: [
      DropdownButtonFormField<String>(
        decoration: const InputDecoration(labelText: 'Outcome'),
        initialValue: result,
        items: choices(['PASS', 'FAIL', 'OBSERVATION', 'NOT_APPLICABLE']),
        onChanged: (v) => setState(() => result = v),
      ),
      DropdownButtonFormField<String>(
        decoration: const InputDecoration(labelText: 'Severity'),
        initialValue: severity,
        items: choices(['NONE', 'LOW', 'MEDIUM', 'HIGH', 'CRITICAL']),
        onChanged: (v) => setState(() => severity = v ?? 'NONE'),
      ),
      TextField(
        controller: value,
        maxLength: 200,
        decoration: const InputDecoration(labelText: 'Observation or reading'),
      ),
      TextField(
        controller: note,
        maxLength: 1000,
        decoration: const InputDecoration(labelText: 'Notes'),
      ),
      if (error != null) Text(error!),
      FilledButton(
        onPressed:
            busy || result == null || result == 'FAIL' && severity == 'NONE'
            ? null
            : () async {
                setState(() {
                  busy = true;
                  error = null;
                });
                try {
                  await widget.save({
                    'item_key': widget.item.key,
                    'result': result,
                    'severity': severity,
                    'note': note.text,
                    'value': value.text,
                  });
                } catch (e) {
                  if (mounted) {
                    setState(
                      () => error = e is GatewayError
                          ? e.toString()
                          : 'Could not confirm submission.',
                    );
                  }
                } finally {
                  if (mounted) setState(() => busy = false);
                }
              },
        child: const Text('Save observation'),
      ),
    ],
  );
  List<DropdownMenuItem<String>> choices(List<String> terms) => terms
      .map(
        (e) => DropdownMenuItem(value: e, child: Text(e.replaceAll('_', ' '))),
      )
      .toList();
}

class LiveInspection extends StatefulWidget {
  final ManagerClient sdk;
  final P076Result task;
  const LiveInspection(this.sdk, this.task, {super.key});
  @override
  State<LiveInspection> createState() => _LiveInspectionState();
}

class _LiveInspectionState extends State<LiveInspection> {
  bool busy = false;
  String? error;
  final keys = <String, String>{};
  Future<void> perform(
    String step,
    Future<void> Function(String) submit,
  ) async {
    if (busy) return;
    setState(() {
      busy = true;
      error = null;
    });
    try {
      await submit(keys.putIfAbsent(step, intent));
      if (mounted) Navigator.pop(context);
    } catch (e) {
      if (mounted) {
        setState(
          () => error = e is GatewayError
              ? e.toString()
              : 'Unable to confirm. Refresh the task.',
        );
      }
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final t = widget.task, check = t.inspection, sdk = widget.sdk;
    final path = {'task_id': t.id};
    return Column(
      children: [
        if (busy) const LinearProgressIndicator(),
        if (error != null) Text(error!),
        if (check == null)
          InspectionConsent(
            key: ValueKey(t.id),
            busy: busy,
            start: (request, body) => perform(request, (key) async {
              await sdk.p081(key: key, path: P081Path(path), body: body);
            }),
          )
        else if (check.finished_at == null ||
            (t.history?.any((h) => h.to_state == 'REWORK') ?? false)) ...[
          if (t.state == 'REWORK')
            const Text(
              'Review the requested changes in task history. Finish the inspection again if you change an observation.',
            ),
          for (final item in check.items)
            Observation(
              item,
              check,
              (v) => perform(item.key, (key) async {
                await sdk.p083(
                  key: key,
                  path: P083Path(path),
                  body: P083Body(v),
                );
              }),
              key: ValueKey(item.key),
            ),
          if (check.finished_at == null &&
              check.items.every(
                (i) =>
                    !i.required ||
                    check.responses.any((r) => r.item_key == i.key),
              ))
            FilledButton(
              onPressed: busy
                  ? null
                  : () => perform('finish', (key) async {
                      await sdk.p082(key: key, path: P082Path(path));
                    }),
              child: const Text('Finish inspection'),
            ),
        ] else
          const Text('Inspection finished'),
      ],
    );
  }
}
