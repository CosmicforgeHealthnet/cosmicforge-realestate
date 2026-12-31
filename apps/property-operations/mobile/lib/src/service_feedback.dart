part of 'professional_services.dart';

class _ServiceFeedback extends StatefulWidget {
  const _ServiceFeedback({required this.area, required this.back, this.from});
  final ProfessionalServices area;
  final VoidCallback back;
  final ClientMandate? from;
  @override
  State<_ServiceFeedback> createState() => _FeedbackState();
}

class _FeedbackState extends State<_ServiceFeedback> {
  final scroll = ScrollController(),
      statement = TextEditingController(),
      wanted = TextEditingController();
  final scores = <String, int>{}, files = <String>{};
  final form = GlobalKey<FormState>();
  ProfessionalServices get area => widget.area;
  QualityAction? mode;
  OwnerPage<ClientComplaint>? page;
  ClientComplaint? selected;
  List<RoomDocument>? documents;
  bool busy = false, confirmed = false, publish = false;
  String? error, cursor, notice, hash, intent, category;
  @override
  void initState() {
    super.initState();
    if (widget.from == null) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) load();
      });
    }
  }

  @override
  void dispose() {
    scroll.dispose();
    statement.dispose();
    wanted.dispose();
    super.dispose();
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  Future<void> load({String? after}) async {
    if (busy) return;
    top();
    final ws = area.workspace;
    setState(() {
      busy = true;
      cursor = after;
      page = null;
      error = null;
      documents = null;
      files.clear();
    });
    await area.session.waitUntilIdle();
    if (!mounted) return;
    if (widget.from == null) {
      page = await area.session.scopedRequest(
        ws,
        (s) => area.api.complaints(s, ws, after),
      );
    } else {
      documents = await area.session.scopedRequest(
        ws,
        (s) => area.api.sharedDocuments(s, ws, widget.from!.id),
      );
    }
    if (mounted) {
      setState(() {
        busy = false;
        if (page == null && documents == null) {
          error = 'Could not load records. Check your connection and retry.';
        }
      });
    }
  }

  void choose([QualityAction? action, ClientComplaint? row]) {
    if (busy) return;
    top();
    setState(() {
      mode = action;
      selected = row;
      files.clear();
      scores.clear();
      statement.clear();
      wanted.clear();
      error = notice = category = null;
      confirmed = publish = false;
    });
    if (action == QualityAction.complain) load();
  }

  Future<void> send() async {
    final action = mode;
    if (busy ||
        action == null ||
        !confirmed ||
        form.currentState?.validate() != true) {
      return;
    }
    final ws = area.workspace;
    final key = jsonEncode([
      ws.id,
      action.name,
      widget.from?.id,
      selected?.id,
      selected?.version,
      statement.text,
      wanted.text,
      category,
      scores,
      publish,
      files.toList(),
    ]);
    if (hash != key) {
      hash = key;
      intent = area.api.newRequestReference();
    }
    setState(() {
      busy = true;
      error = null;
    });
    await area.session.waitUntilIdle();
    if (!mounted) return;
    final result = await area.session.scopedRequest(
      ws,
      (s) => area.api.qualityDecision(
        s,
        ws,
        action,
        intent!,
        selected: selected,
        cursor: cursor,
        from: widget.from,
        text: statement.text,
        category: category ?? '',
        wanted: wanted.text,
        scores: Map.of(scores),
        publish: publish,
        files: files.toList(),
      ),
      write: true,
    );
    if (!mounted) return;
    busy = false;
    if (result == null) {
      setState(
        () => error =
            'Action unconfirmed. Verify the current record and your access before retrying.',
      );
      return;
    }
    hash = null;
    choose();
    setState(() => notice = result.message);
    if (widget.from == null) await load();
  }

  Widget field(String label, TextEditingController value, int min, int max) =>
      TextFormField(
        controller: value,
        decoration: InputDecoration(labelText: label),
        minLines: 1,
        maxLines: 5,
        maxLength: max,
        validator: (s) => (s ?? '').trim().length < min
            ? 'Enter at least $min characters.'
            : null,
      );
  Widget options(String label, List<String> items, ValueChanged<String> save) =>
      DropdownButtonFormField<String>(
        decoration: InputDecoration(labelText: label),
        isExpanded: true,
        items: [
          for (final k in items)
            DropdownMenuItem(value: k, child: Text(displayWords(k))),
        ],
        validator: (v) => v == null ? 'Choose an option.' : null,
        onChanged: (v) {
          if (v != null) save(v);
        },
      );
  Widget record(ClientComplaint c, {bool actions = true}) => Card(
    child: Padding(
      padding: const EdgeInsets.all(16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        spacing: 8,
        children: [
          Text(
            '${displayWords(c.raw["kind"])} · ${displayWords(c.state)}',
            style: Theme.of(context).textTheme.titleMedium,
          ),
          SelectableText('Complaint · ${c.id}\nMandate · ${c.mandate}'),
          Text(c.raw['statement']),
          Text('Requested · ${c.raw["wanted"]}'),
          for (final id in c.raw['evidence_ids'] ?? [])
            SelectableText('Evidence · $id'),
          if (c.state == 'OPEN') Text('Response due ${c.deadline}'),
          for (final name in ['response', 'proposal', 'resolution'])
            if (c.raw[name] != '')
              Text('${displayWords(name)} · ${c.raw[name]}'),
          if (actions)
            for (final action in c.choices)
              OutlinedButton(
                onPressed: busy ? null : () => choose(action, c),
                child: Text(action.label),
              ),
        ],
      ),
    ),
  );
  Widget editor(QualityAction a) => Form(
    key: form,
    child: AbsorbPointer(
      absorbing: busy,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        spacing: 12,
        children: [
          Text(a.label, style: Theme.of(context).textTheme.titleLarge),
          if (selected != null) record(selected!, actions: false),
          if (a == QualityAction.review) ...[
            const Text(
              'Scores from 1 (poor) to 5 (excellent) can be published. Submitting again replaces the existing review.',
            ),
            for (final k in ClientComplaint.ratings)
              options(displayWords(k), [
                '1',
                '2',
                '3',
                '4',
                '5',
              ], (s) => scores[k] = int.parse(s)),
            field('Comment (optional)', statement, 0, 2000),
            CheckboxListTile(
              value: publish,
              title: const Text(
                'Allow public display of this comment when permitted. Confidential work stays private.',
              ),
              onChanged: (v) => setState(() => publish = v == true),
            ),
          ],
          if (a == QualityAction.withdrawReview)
            const Text('This removes the published review of this mandate.'),
          if (a == QualityAction.complain) ...[
            const Text(
              'Opening a complaint preserves the mandate records for investigation. The professional will be notified.',
            ),
            options(
              'Complaint category',
              ClientComplaint.categories,
              (v) => category = v,
            ),
            field('What happened?', statement, 20, 5000),
            field('Requested resolution', wanted, 5, 1000),
            const Text('Supporting documents (optional, up to 30)'),
            if (documents == null && !busy)
              OutlinedButton(
                onPressed: () => load(),
                child: const Text('Retry documents'),
              ),
            for (final f in documents ?? <RoomDocument>[])
              if (f.canOpen)
                CheckboxListTile(
                  value: files.contains(f.id),
                  title: Text('${f.label} · Revision ${f.revision}'),
                  onChanged: files.length >= 30 && !files.contains(f.id)
                      ? null
                      : (v) => setState(() {
                          if (v == true) {
                            files.add(f.id);
                          } else {
                            files.remove(f.id);
                          }
                        }),
                ),
          ],
          if (a.objection) ...[
            Text(
              a == QualityAction.appeal
                  ? 'You can appeal a dismissal once.'
                  : 'Use this only for a review hidden by a decision.',
            ),
            options('Grounds', ClientComplaint.grounds, (v) => category = v),
            field('Supporting statement', statement, 20, 3000),
          ],
          if (a == QualityAction.accept)
            const Text(
              'Accepting closes this complaint on the stated terms. It does not authorise a payment.',
            ),
          if (a == QualityAction.withdraw || a == QualityAction.escalate)
            field('Decision note (optional)', statement, 0, 2000),
          CheckboxListTile(
            value: confirmed,
            title: Text('I reviewed this action for ${area.workspace.title}.'),
            onChanged: (v) => setState(() => confirmed = v == true),
          ),
          if (error != null)
            Semantics(
              liveRegion: true,
              child: Text(
                error!,
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              ),
            ),
          FilledButton(
            onPressed: confirmed && !busy ? send : null,
            child: Text('Confirm ${a.label.toLowerCase()}'),
          ),
          TextButton(
            onPressed: busy ? null : () => choose(),
            child: const Text('Cancel'),
          ),
        ],
      ),
    ),
  );
  @override
  Widget build(BuildContext context) {
    final m = widget.from;
    return ListView(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      children: [
        TextButton(
          onPressed: busy ? null : widget.back,
          child: Text(m == null ? 'Back to professionals' : 'Back to mandate'),
        ),
        Text(
          m == null ? 'My complaints' : 'Service feedback',
          style: Theme.of(context).textTheme.headlineMedium,
        ),
        Text(area.workspace.title),
        if (m != null) Text('${m.title} · ${m.id}'),
        const Divider(),
        if (busy) const LinearProgressIndicator(),
        if (notice != null)
          Semantics(liveRegion: true, child: SelectableText(notice!)),
        if (mode != null)
          editor(mode!)
        else if (m != null) ...[
          for (final a in [
            if (m.ended) ...[
              QualityAction.review,
              QualityAction.withdrawReview,
              QualityAction.object,
            ],
            QualityAction.complain,
          ])
            OutlinedButton(onPressed: () => choose(a), child: Text(a.label)),
        ] else ...[
          if (error != null) Semantics(liveRegion: true, child: Text(error!)),
          OutlinedButton(
            onPressed: busy ? null : () => load(after: cursor),
            child: const Text('Refresh complaints'),
          ),
          if (page?.rows.isEmpty == true)
            const Text('No complaints on this page.'),
          for (final row in page?.rows ?? <ClientComplaint>[]) record(row),
          if (cursor != null)
            TextButton(
              onPressed: busy ? null : () => load(),
              child: const Text('First page'),
            ),
          if (page?.next != null)
            OutlinedButton(
              onPressed: busy ? null : () => load(after: page!.next),
              child: const Text('Next page'),
            ),
        ],
      ],
    );
  }
}
