import 'package:flutter/material.dart';
import 'gateway.dart';
import 'generated.dart';
import 'field_queue.dart';

class FieldDownloads extends StatelessWidget {
  final FieldQueue queue;
  final VoidCallback reload;
  const FieldDownloads(this.queue, this.reload, {super.key});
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
                    await queue.sync();
                    if (context.mounted) reload();
                  },
            icon: const Icon(Icons.sync),
          ),
        ),
        if (queue.busy) const LinearProgressIndicator(),
        if (queue.error != null) Text(queue.error!),
        for (final pair in queue.records.entries)
          visit(context, pair.key, pair.value),
        const Divider(),
      ],
    ),
  );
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
            const Text('Review the conflict in Inbox before continuing.')
          else if (entry['status'] == 'Confirmed')
            const Text('Refresh the live task before continuing.')
          else
            const Text('Refresh the assignment online.'),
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
                    'evidence_media': previous?.evidence_media ?? [],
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
          FilledButton(
            onPressed: busy
                ? null
                : () => perform('open', (key) async {
                    await sdk.p081(
                      key: key,
                      path: P081Path(path),
                      body: const P081Body({'location_consented': false}),
                    );
                  }),
            child: const Text('Open checklist without location'),
          )
        else if (check.finished_at == null) ...[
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
          if (check.items.every(
            (i) =>
                !i.required || check.responses.any((r) => r.item_key == i.key),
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
