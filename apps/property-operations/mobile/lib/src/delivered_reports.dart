part of 'professional_services.dart';

class _DeliveredReports extends StatefulWidget {
  const _DeliveredReports({required this.area, required this.back});
  final ProfessionalServices area;
  final VoidCallback back;
  @override
  State<_DeliveredReports> createState() => _DeliveredReportsState();
}

enum _ReportAction { receipt, question, file }

class _DeliveredReportsState extends State<_DeliveredReports> {
  final text = TextEditingController();
  final scroll = ScrollController();
  ProfessionalServices get area => widget.area;
  OwnerPage<DeliveredRow>? page;
  DeliveredReport? report;
  DeliveredRow? target;
  String? notice, error, cursor, key, intent;
  bool busy = false, confirm = false;
  _ReportAction? action;
  Map<String, dynamic>? file;
  CancelToken? transfer;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  @override
  void dispose() {
    transfer?.cancel();
    scroll.dispose();
    text.dispose();
    super.dispose();
  }

  Future<T?> run<T>(
    Future<T> Function(Session) op, {
    bool write = false,
  }) async {
    await area.session.waitUntilIdle();
    if (!mounted) return null;
    return area.session.scopedRequest(area.workspace, op, write: write);
  }

  void reset() {
    text.clear();
    confirm = false;
    error = null;
    action = null;
    file = null;
    notice = null;
  }

  Future<void> load({DeliveredRow? row, String? after, String? message}) async {
    if (busy) return;
    if (scroll.hasClients) scroll.jumpTo(0);
    setState(() {
      busy = true;
      reset();
      notice = message;
      report = null;
      target = row;
      page = null;
      cursor = after;
    });
    if (row == null) {
      page = await run(
        (s) => area.api.deliveredReports(s, area.workspace, after),
      );
    } else {
      report = await run((s) => area.api.readDelivered(s, area.workspace, row));
    }
    if (mounted) {
      setState(() {
        busy = false;
        if (page == null && report == null) {
          error =
              'Report unavailable. Refresh the list to check the latest revision.';
        }
      });
    }
  }

  void start(_ReportAction mode, [Map<String, dynamic>? entry]) {
    setState(() {
      reset();
      file = entry;
      action = mode;
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && scroll.hasClients) {
        scroll.jumpTo(scroll.position.maxScrollExtent);
      }
    });
  }

  Future<void> submit() async {
    final row = report, mode = action;
    if (busy || row == null || mode == null) return;
    final note = text.text.trim();
    if (mode == _ReportAction.receipt && !confirm ||
        mode == _ReportAction.file && note.length < 3 ||
        mode == _ReportAction.question && note.length < 5) {
      setState(
        () => error = mode == _ReportAction.receipt
            ? 'Confirm this revision first.'
            : 'Provide more detail before continuing.',
      );
      return;
    }
    final ref = jsonEncode([
      row.id,
      row.digest,
      mode.name,
      note,
      file?['evidence_id'],
    ]);
    if (ref != key) {
      key = ref;
      intent = area.api.newRequestReference();
    }
    setState(() {
      busy = true;
      error = null;
    });
    if (mode == _ReportAction.file) {
      final f = file!;
      final token = CancelToken();
      transfer = token;
      final bytes = await run(
        (s) => area.api.reportAttachment(
          s,
          area.workspace,
          row,
          f['evidence_id'],
          note,
          intent!,
          token,
        ),
        write: true,
      );
      if (!mounted) return;
      transfer = null;
      if (bytes == null || token.isCancelled) {
        setState(() {
          error = token.isCancelled
              ? 'Download cancelled.'
              : 'File unavailable. Check access or request another copy.';
          busy = false;
        });
        return;
      }
      final ext = switch (f['mime_type']) {
        'application/pdf' => 'pdf',
        'image/jpeg' => 'jpg',
        'image/png' => 'png',
        _ => 'bin',
      };
      area.picking?.call(true);
      try {
        final uri = await FilePicker.saveFile(
          fileName: 'Ownesto-${f["evidence_id"]}.$ext',
          bytes: bytes,
          mimeType: f['mime_type'],
        );
        if (mounted) {
          setState(() {
            reset();
            notice = uri == null
                ? 'Save cancelled.'
                : 'File saved to your selected location.';
          });
        }
      } catch (_) {
        if (mounted) {
          setState(
            () => error = 'File could not be saved. Check device access.',
          );
        }
      } finally {
        area.picking?.call(false);
        if (mounted) setState(() => busy = false);
      }
      return;
    }
    final result = await run(
      (s) => area.api.respondDelivered(
        s,
        area.workspace,
        row,
        intent!,
        notes: mode == _ReportAction.receipt ? null : note,
      ),
      write: true,
    );
    if (!mounted) return;
    setState(() {
      busy = false;
      if (result == null) {
        error = 'No confirmation. Check the latest report before trying again.';
      }
    });
    if (result != null) {
      key = null;
      await load(
        row: row,
        after: cursor,
        message: mode == _ReportAction.receipt
            ? 'Receipt recorded.'
            : 'Question sent to the report author.',
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context).textTheme, r = report;
    return ListView(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      children: [
        TextButton(
          onPressed: busy
              ? null
              : target == null
              ? widget.back
              : () => load(after: cursor),
          child: Text(
            target == null ? 'Back to professionals' : 'All delivered reports',
          ),
        ),
        Text('Delivered reports', style: theme.headlineMedium),
        Text('${area.workspace.title} · Report access is recorded.'),
        if (notice != null) Semantics(liveRegion: true, child: Text(notice!)),
        if (busy) const LinearProgressIndicator(),
        if (page != null) ...[
          if (page!.rows.isEmpty)
            const Text('No reports delivered on this page.'),
          for (final entry in page!.rows)
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(entry.title),
              subtitle: Text(
                '${displayWords(entry.kind)} · Revision ${entry.revision} · ${displayWords(entry.state)}\nDelivered ${entry.delivered.toLocal()}',
              ),
              trailing: const Icon(Icons.chevron_right),
              onTap: busy ? null : () => load(row: entry, after: cursor),
            ),
          if (cursor != null)
            TextButton(
              onPressed: busy ? null : () => load(),
              child: const Text('First page'),
            ),
          if (page!.next != null)
            TextButton(
              onPressed: busy ? null : () => load(after: page!.next),
              child: const Text('Next page'),
            ),
        ],
        if (r != null) ...[
          const Divider(),
          Text(r.content['title'], style: theme.headlineSmall),
          Text(
            '${displayWords(r.content["kind"])} · Revision ${r.revision} · ${displayWords(r.state)}',
          ),
          Text(
            '${r.content["mandate"]["title"]} · ${r.content["mandate"]["property_label"]}',
          ),
          SelectableText('Mandate · ${r.mandate}\nReport · ${r.id}'),
          const SizedBox(height: 14),
          Text(
            r.current
                ? 'Current · Content and signatures checked'
                : 'This report is out of date or its integrity could not be confirmed. Ask the author before relying on it.',
            style: theme.titleMedium,
          ),
          if ((r.content['outcome'] ?? '') != '')
            Text(displayWords(r.content['outcome'])),
          if (r.content['blocking'] == true) const Text('Blocking finding'),
          if (r.content['valid_until'] != null)
            Text(
              'Valid through ${ClientMandate.date(r.content["valid_until"])}',
            ),
          const Text(
            'Signature checks do not establish ownership or legal equivalence.',
          ),
          const Divider(),
          Text('Summary', style: theme.titleLarge),
          if ((r.body['plain_summary'] ?? '') != '')
            Text(r.body['plain_summary']),
          Text(r.body['summary']),
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: const Text('Method and assumptions'),
            children: [
              Text(r.body['methodology']),
              for (final a in r.body['assumptions'] ?? []) Text(a),
            ],
          ),
          for (final f in r.findings) ...[
            Text(
              '${f["title"]} · ${displayWords(f["severity"])}',
              style: theme.titleMedium,
            ),
            Text(f['detail']),
            Text(f['recommendation'] ?? ''),
          ],
          Text('Conclusion', style: theme.titleMedium),
          Text(r.body['conclusion']),
          Text('Limits and permitted use', style: theme.titleMedium),
          Text(r.body['limitations']),
          Text(r.body['reliance']),
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: const Text('Signatures and report reference'),
            children: [
              for (final s in r.signatures)
                Text(
                  '${displayWords(s["discipline"])} · ${s["account_id"]} · ${s["created_at"]}',
                ),
              SelectableText('Manifest digest · ${r.digest}'),
            ],
          ),
          for (final f in r.files)
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(f['label']),
              subtitle: Text('${f["mime_type"]} · ${f["size_bytes"]} bytes'),
              trailing: const Icon(Icons.download_outlined),
              onTap: busy || !r.current || action != null
                  ? null
                  : () => start(_ReportAction.file, f),
            ),
          for (final q in r.reviews)
            ListTile(
              title: Text(q['notes']),
              subtitle: Text(
                '${displayWords(q["outcome"])} · ${q["created_at"]}',
              ),
            ),
          if (r.acknowledged != null)
            Text('Receipt confirmed · ${r.acknowledged!.toLocal()}'),
          if (action == null) ...[
            OutlinedButton(
              onPressed: () => start(_ReportAction.question),
              child: const Text('Ask for correction'),
            ),
            if (r.current && r.acknowledged == null)
              FilledButton(
                onPressed: () => start(_ReportAction.receipt),
                child: const Text('Acknowledge report'),
              ),
          ] else ...[
            if (action == _ReportAction.receipt)
              CheckboxListTile(
                value: confirm,
                onChanged: busy
                    ? null
                    : (v) => setState(() => confirm = v == true),
                title: Text(
                  'I received revision ${r.revision}. This confirms receipt only.',
                ),
              )
            else
              TextField(
                controller: text,
                enabled: !busy,
                maxLength: file == null ? 3000 : 100,
                maxLines: 3,
                decoration: InputDecoration(
                  labelText: file == null
                      ? 'Question or correction'
                      : 'Reason for opening ${file!["label"]}',
                ),
              ),
            if (transfer != null)
              TextButton(
                onPressed: () => transfer?.cancel(),
                child: const Text('Cancel download'),
              ),
            FilledButton(
              onPressed: busy || action == _ReportAction.receipt && !confirm
                  ? null
                  : submit,
              child: Text(
                file != null
                    ? 'Save private file'
                    : action == _ReportAction.receipt
                    ? 'Confirm receipt'
                    : 'Send question',
              ),
            ),
            TextButton(
              onPressed: busy ? null : () => setState(reset),
              child: const Text('Cancel'),
            ),
          ],
        ],
        if (error != null) ...[
          Semantics(liveRegion: true, child: Text(error!)),
          OutlinedButton(
            onPressed: busy ? null : () => load(after: cursor),
            child: const Text('Reload reports'),
          ),
        ],
      ],
    );
  }
}
