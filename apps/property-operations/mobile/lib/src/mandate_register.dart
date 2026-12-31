part of 'professional_services.dart';

class _Register extends StatefulWidget {
  const _Register(this.area, this.m, this.section, this.back);
  final ProfessionalServices area;
  final ClientMandate m;
  final MandateSection section;
  final VoidCallback back;
  @override
  State<_Register> createState() => _RegisterState();
}

class _RegisterState extends State<_Register> {
  final message = TextEditingController();
  final pages = <String>[];
  bool busy = false, consent = false;
  String? error, notice, last, intent;
  MandateAction? action;
  MandateItem? chosen;
  OwnerPage<MandateItem>? result;
  ClientMandate get m => widget.m;
  MandateSection get section => widget.section;
  Workspace get ws => widget.area.workspace;
  Gateway get api => widget.area.api;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        load();
      }
    });
  }

  @override
  void dispose() {
    message.dispose();
    super.dispose();
  }

  Future<T?> send<T>(
    Future<T> Function(Session) request, {
    bool write = false,
  }) async {
    final session = widget.area.session;
    await session.waitUntilIdle();
    if (!mounted) {
      return null;
    }
    return session.scopedRequest(ws, request, write: write);
  }

  Future<void> load() async {
    if (busy) {
      return;
    }
    setState(() {
      busy = true;
      result = null;
      error = null;
    });
    final page = await send(
      (s) => api.mandateRegister(s, ws, m, section, pages.lastOrNull),
    );
    if (!mounted) {
      return;
    }
    setState(() {
      result = page;
      busy = false;
      if (page == null) {
        error = 'Could not read the latest records.';
      }
    });
  }

  void select([MandateAction? a, MandateItem? row]) {
    message.clear();
    setState(() {
      chosen = row;
      action = a;
      consent = false;
      notice = null;
      error = null;
    });
  }

  Future<void> submit() async {
    final a = action;
    if (a == null || busy) {
      return;
    }
    if ((a.decision || a == MandateAction.read) && !consent) {
      return;
    }
    final text = message.text.trim();
    if (a == MandateAction.ask && text.length < 5 ||
        a == MandateAction.reply && text.isEmpty) {
      setState(
        () => error = a == MandateAction.ask
            ? 'Enter at least five characters.'
            : 'Enter your answer.',
      );
      return;
    }
    final key = jsonEncode([
      m.id,
      a.name,
      chosen?.id,
      chosen?.version,
      chosen?.raw['digest'],
      text,
    ]);
    if (key != last) {
      last = key;
      intent = api.newRequestReference();
    }
    setState(() {
      busy = true;
      error = null;
    });
    final record = await send(
      (s) => api.respondOnMandate(
        s,
        ws,
        m,
        section,
        a,
        intent!,
        text,
        row: chosen,
        cursor: pages.lastOrNull,
      ),
      write: true,
    );
    if (!mounted) {
      return;
    }
    setState(() => busy = false);
    if (record == null) {
      setState(
        () => error =
            'No confirmation received. Check current records before retrying.',
      );
      return;
    }
    select();
    last = null;
    intent = null;
    if (a == MandateAction.ask) {
      pages.clear();
    }
    notice = switch (a) {
      MandateAction.ask => 'Question sent.',
      MandateAction.reply => 'Answer sent.',
      MandateAction.read => 'Warning marked as read.',
      MandateAction.approve => 'Work approved. No payment authorised.',
      MandateAction.decline => 'Work declined.',
    };
    await load();
  }

  Widget detail(dynamic value, String code, [String key = '']) {
    if (value is Map<String, dynamic>) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          for (final e in value.entries) ...[
            Text(
              displayWords(e.key.replaceFirst(RegExp(r'_minor$'), '')),
              style: Theme.of(context).textTheme.labelMedium,
            ),
            Padding(
              padding: const EdgeInsetsDirectional.only(start: 10, bottom: 8),
              child: detail(e.value, code, e.key),
            ),
          ],
        ],
      );
    }
    if (value is List) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (value.isEmpty) const Text('None'),
          for (final x in value) detail(x, code),
        ],
      );
    }
    if (key.endsWith('_minor') && value is int && code.isNotEmpty) {
      return Text(formatAmount(code, value));
    }
    return Text(
      value == null || value == ''
          ? 'Not supplied'
          : value == true
          ? 'Yes'
          : value == false
          ? 'No'
          : value.toString(),
    );
  }

  Widget summary(MandateItem row) {
    final v = row.raw;
    final theme = Theme.of(context).textTheme;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              '${displayWords(row.state)} · Version ${row.version}',
              style: theme.labelLarge,
            ),
            const SizedBox(height: 8),
            if (section == MandateSection.questions) ...[
              Text(
                v['side'] == 'PROVIDER' ? 'Professional' : 'Client',
                style: theme.labelMedium,
              ),
              Text(v['question'], style: theme.titleMedium),
              if (v['item_id'] != null)
                SelectableText('Evidence · ${v["item_id"]}'),
              if (v['answer']?.isNotEmpty == true)
                Text('Answer · ${v["answer"]}'),
            ] else if (section == MandateSection.escalations) ...[
              Text(v['title'], style: theme.titleMedium),
              Text(v['advice']),
              SelectableText('Case · ${v["case_id"]}'),
              if (v['resolution']?.isNotEmpty == true)
                Text('Resolution · ${v["resolution"]}'),
            ] else ...[
              Text(v['title'], style: theme.titleMedium),
              Text(displayWords(v["subject_type"])),
              if (v['currency'] != '')
                Text(
                  formatAmount(v['currency'], v['amount_minor']),
                  style: theme.titleMedium,
                ),
              detail(v['detail'], v['currency']),

              if (v['reason']?.isNotEmpty == true)
                Text('Decision reason · ${v["reason"]}'),
            ],
            ExpansionTile(
              tilePadding: EdgeInsets.zero,
              title: const Text('Record references'),
              expandedCrossAxisAlignment: CrossAxisAlignment.start,
              children: [
                SelectableText('Record · ${row.id}', style: theme.bodySmall),
                if (section == MandateSection.approvals) ...[
                  SelectableText(
                    'Subject · ${v["subject_id"]}',
                    style: theme.bodySmall,
                  ),
                  SelectableText(
                    'Terms · ${v["digest"]}',
                    style: theme.bodySmall,
                  ),
                ],
              ],
            ),
            for (final field in [
              'answered_at',
              'acknowledged_at',
              'decided_at',
              'resolved_at',
            ])
              if (v[field] != null)
                Text(
                  '${displayWords(field)} · ${ClientMandate.date(v[field])}',
                ),
            if (action == null)
              for (final a in row.available(m))
                OutlinedButton(
                  onPressed: busy ? null : () => select(a, row),
                  child: Text(a.label),
                ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => ListView(
    key: ValueKey([action, pages.lastOrNull].join('/')),
    padding: const EdgeInsets.all(20),
    children: [
      TextButton(
        onPressed: busy ? null : widget.back,
        child: const Text('Back to mandate'),
      ),
      Text(section.title, style: Theme.of(context).textTheme.headlineSmall),
      Text(m.title, style: Theme.of(context).textTheme.titleMedium),
      Text('${ws.title} · ${displayWords(m.state)}'),
      SelectableText(m.id),
      if (section == MandateSection.approvals)
        const Text(
          'Check the exact work, version and cost. This decision does not authorise payment.',
        ),
      if (section == MandateSection.escalations)
        const Text(
          'Marking a warning as read leaves resolution with the professional.',
        ),
      SizedBox(height: 8, child: busy ? const LinearProgressIndicator() : null),
      Semantics(container: true, liveRegion: true, child: Text(notice ?? '')),
      if (action case final a?) ...[
        if (chosen case final row?) summary(row),
        if (a != MandateAction.read)
          TextField(
            controller: message,
            enabled: !busy,
            minLines: 2,
            maxLines: 6,
            maxLength: a.decision
                ? 1000
                : a == MandateAction.ask
                ? 3000
                : 5000,
            decoration: InputDecoration(
              labelText: a.decision
                  ? 'Decision reason (optional)'
                  : a == MandateAction.ask
                  ? 'Your question'
                  : 'Your answer',
            ),
          ),
        if (a.decision || a == MandateAction.read)
          CheckboxListTile(
            value: consent,
            onChanged: busy
                ? null
                : (v) => setState(() => consent = v ?? false),
            title: Text(
              a.decision
                  ? 'I reviewed these terms and have authority to decide for ${ws.title}.'
                  : 'I read this safety warning.',
            ),
          ),
        Semantics(container: true, liveRegion: true, child: Text(error ?? '')),
        FilledButton(
          onPressed:
              busy || ((a.decision || a == MandateAction.read) && !consent)
              ? null
              : submit,
          child: Text(a.confirm),
        ),
        TextButton(
          onPressed: busy ? null : () => select(),
          child: const Text('Cancel'),
        ),
      ] else ...[
        Semantics(container: true, liveRegion: true, child: Text(error ?? '')),
        if (section == MandateSection.questions && result != null)
          FilledButton(
            onPressed: busy ? null : () => select(MandateAction.ask),
            child: const Text('Ask a question'),
          ),
        OutlinedButton(
          onPressed: busy ? null : load,
          child: const Text('Refresh records'),
        ),
        if (result case final page?) ...[
          if (page.rows.isEmpty)
            Semantics(
              container: true,
              liveRegion: true,
              child: Text('No ${section.title.toLowerCase()} on this page.'),
            ),
          for (final row in page.rows) summary(row),
          if (pages.isNotEmpty)
            TextButton(
              onPressed: () {
                pages.removeLast();
                load();
              },
              child: const Text('Previous page'),
            ),
          if (page.next != null && !pages.contains(page.next))
            OutlinedButton(
              onPressed: () {
                pages.add(page.next!);
                load();
              },
              child: const Text('Next page'),
            ),
        ],
      ],
    ],
  );
}
