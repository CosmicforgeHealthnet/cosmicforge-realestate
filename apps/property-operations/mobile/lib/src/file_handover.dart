part of 'professional_services.dart';

enum _HandoverStep { target, files, reports, review }

class _FileHandover extends StatefulWidget {
  const _FileHandover(this.area, this.from, this.back);
  final ProfessionalServices area;
  final ClientMandate from;
  final VoidCallback back;
  @override
  State<_FileHandover> createState() => _FileHandoverState();
}

class _FileHandoverState extends State<_FileHandover> {
  final reason = TextEditingController(), scroll = ScrollController();
  final documents = <String, RoomDocument>{},
      reports = <String, DeliveredRow>{};
  List<RoomDocument> options = [];
  List<DeliveredRow> delivered = [];
  List<ClientMandate> active = [];
  ClientMandate? successor;
  String? error, cursor, next, receipt, intent, key;
  bool busy = false, confirmed = false, loaded = false;
  _HandoverStep step = _HandoverStep.target;
  ClientMandate get from => widget.from;
  ProfessionalServices get area => widget.area;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) go(_HandoverStep.target);
    });
  }

  @override
  void dispose() {
    reason.dispose();
    scroll.dispose();
    super.dispose();
  }

  Future<void> go(_HandoverStep phase, {String? after}) async {
    if (busy) return;
    if (scroll.hasClients) scroll.jumpTo(0);
    setState(() {
      busy = true;
      step = phase;
      cursor = after;
      next = null;
      error = null;
      confirmed = false;
      loaded = false;
      if (phase == _HandoverStep.target) successor = null;
    });
    final api = area.api, ws = area.workspace, session = area.session;
    await session.waitUntilIdle();
    if (!mounted) return;
    switch (phase) {
      case _HandoverStep.target:
        final page = await session.scopedRequest(
          ws,
          (s) => api.mandates(s, ws, after),
        );
        loaded = page != null;
        active = page?.rows.where((m) => m.receives(from)).toList() ?? [];
        next = page?.next;
      case _HandoverStep.files:
        final rows = await session.scopedRequest(
          ws,
          (s) => api.sharedDocuments(s, ws, from.id),
        );
        loaded = rows != null;
        options =
            rows?.where((v) => HandoverSelection.eligible(v, from)).toList() ??
            [];
      case _HandoverStep.reports:
        final page = await session.scopedRequest(
          ws,
          (s) => api.deliveredReports(s, ws, after),
        );
        loaded = page != null;
        delivered =
            page?.rows.where((v) => v.mandate == from.id).toList() ?? [];
        next = page?.next;
      case _HandoverStep.review:
        loaded = true;
    }
    if (mounted) {
      setState(() {
        busy = false;
        if (!loaded) {
          error = 'Records unavailable. Check your connection and try again.';
        }
      });
    }
  }

  Future<void> submit() async {
    if (busy ||
        !confirmed ||
        receipt != null ||
        successor == null ||
        step != _HandoverStep.review) {
      return;
    }
    final text = reason.text.trim();
    if (text.length < 5) {
      setState(() => error = 'Give a reason with at least five characters.');
      return;
    }
    final selection = HandoverSelection(
      from,
      successor!,
      documents.values.toList(),
      reports.values.toList(),
    );
    final fingerprint = jsonEncode([
      from.id,
      from.version,
      successor!.id,
      successor!.version,
      selection.fileIds,
      selection.reportIds,
      text,
    ]);
    if (key != fingerprint) {
      key = fingerprint;
      intent = area.api.newRequestReference();
    }
    setState(() {
      busy = true;
      error = null;
    });
    await area.session.waitUntilIdle();
    if (!mounted) return;
    final result = await area.session.scopedRequest(
      area.workspace,
      (s) =>
          area.api.handoverFiles(s, area.workspace, selection, text, intent!),
      write: true,
    );
    if (mounted) {
      setState(() {
        receipt = result;
        busy = false;
        if (result == null) {
          error =
              'Handover unconfirmed. Verify the current mandate, document revisions and access.';
        }
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context).textTheme, to = successor;
    return ListView(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      children: [
        TextButton(
          onPressed: busy ? null : widget.back,
          child: const Text('Back to mandate'),
        ),
        Text('File handover', style: theme.headlineMedium),
        Text(
          '${area.workspace.title} · From ${displayWords(from.state)} mandate',
        ),
        Text(from.title, style: theme.titleLarge),
        Text('${from.raw["property_label"]} · ${from.id}'),
        if (to != null) ...[
          const Divider(),
          Text('To ${to.title}', style: theme.titleLarge),
          Text(
            '${displayWords(to.raw["service"])} · ${to.raw["property_label"]}',
          ),
          Text('Receiving mandate · ${to.id}'),
          Text('Lead professional · ${to.raw["lead_id"]}'),
        ],
        const Divider(),
        if (busy) const LinearProgressIndicator(),
        if (error != null)
          Semantics(
            liveRegion: true,
            child: Text(
              error!,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            ),
          ),
        if (receipt != null)
          Semantics(
            liveRegion: true,
            child: SelectableText(
              'Handover recorded · $receipt · ${documents.length} documents and ${reports.length} reports.',
            ),
          )
        else if (!busy && !loaded)
          OutlinedButton(
            onPressed: () => go(step, after: cursor),
            child: const Text('Retry'),
          )
        else if (loaded) ...[
          if (step == _HandoverStep.target) ...[
            Text(
              '1 · Choose the receiving appointment',
              style: theme.titleLarge,
            ),
            const Text(
              'Only active mandates in this workspace are eligible. Check the property and lead before sharing.',
            ),
            if (active.isEmpty)
              const Text('No active appointments on this page.'),
            for (final m in active)
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(m.title),
                subtitle: Text(
                  '${m.raw["property_label"]} · ${m.id}\nLead · ${m.raw["lead_id"]}',
                ),
                trailing: const Icon(Icons.chevron_right),
                onTap: () {
                  successor = m;
                  go(_HandoverStep.files);
                },
              ),
          ],
          if (step == _HandoverStep.files) ...[
            Text(
              '2 · Choose provided or accepted documents',
              style: theme.titleLarge,
            ),
            if (options.isEmpty) const Text('No eligible documents returned.'),
            for (final d in options)
              CheckboxListTile(
                value: documents.containsKey(d.id),
                title: Text(d.label),
                subtitle: Text('Revision ${d.revision} · ${d.id}'),
                onChanged: (v) => setState(() {
                  if (v == true) {
                    documents[d.id] = d;
                  } else {
                    documents.remove(d.id);
                  }
                }),
              ),
            Text('${documents.length} of 200 selected'),
            FilledButton(
              onPressed: documents.length > 200
                  ? null
                  : () => go(_HandoverStep.reports),
              child: const Text('Choose reports'),
            ),
            TextButton(
              onPressed: () => go(_HandoverStep.target),
              child: const Text('Change recipient'),
            ),
          ],
          if (step == _HandoverStep.reports) ...[
            Text(
              '3 · Choose reports delivered under this mandate',
              style: theme.titleLarge,
            ),
            if (delivered.isEmpty)
              const Text('No matching reports on this page.'),
            for (final r in delivered)
              CheckboxListTile(
                value: reports.containsKey(r.id),
                title: Text(r.title),
                subtitle: Text(
                  'Revision ${r.revision} · ${displayWords(r.state)} · ${r.id}',
                ),
                onChanged: (v) => setState(() {
                  if (v == true) {
                    reports[r.id] = r;
                  } else {
                    reports.remove(r.id);
                  }
                }),
              ),
            Text('${reports.length} of 100 selected'),
            FilledButton(
              onPressed:
                  reports.length > 100 || reports.isEmpty && documents.isEmpty
                  ? null
                  : () => go(_HandoverStep.review),
              child: const Text('Review handover'),
            ),
            TextButton(
              onPressed: () => go(_HandoverStep.files),
              child: const Text('Change documents'),
            ),
          ],
          if (cursor != null)
            TextButton(
              onPressed: () => go(step),
              child: const Text('First page'),
            ),
          if (next != null)
            TextButton(
              onPressed: () => go(step, after: next),
              child: const Text('Next page'),
            ),
          if (step == _HandoverStep.review) ...[
            Text('4 · Confirm each item', style: theme.titleLarge),
            for (final f in documents.values)
              Text('${f.label} · Revision ${f.revision} · ${f.id}'),
            for (final r in reports.values)
              Text(
                '${r.title} · Revision ${r.revision} · ${displayWords(r.state)} · ${r.id}',
              ),
            const Text(
              'The successor will receive copies. Both professionals are notified. This action cannot be undone here.',
            ),
            TextField(
              controller: reason,
              maxLength: 1000,
              enabled: !busy,
              maxLines: 3,
              decoration: const InputDecoration(
                labelText: 'Reason for handover',
              ),
            ),
            CheckboxListTile(
              value: confirmed,
              onChanged: busy
                  ? null
                  : (v) => setState(() => confirmed = v == true),
              title: const Text(
                'I checked the receiving appointment and can share these records.',
              ),
            ),
            FilledButton(
              onPressed: busy || !confirmed ? null : submit,
              child: const Text('Confirm file handover'),
            ),
            TextButton(
              onPressed: busy ? null : () => go(_HandoverStep.reports),
              child: const Text('Change selection'),
            ),
          ],
        ],
      ],
    );
  }
}
