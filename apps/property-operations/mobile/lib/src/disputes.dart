part of 'owner_operations.dart';

class DisputesPanel extends StatefulWidget {
  const DisputesPanel({
    super.key,
    required this.api,
    required this.session,
    required this.workspace,

    required this.picking,
  });
  final SessionController session;
  final Gateway api;
  final Workspace workspace;

  final ValueChanged<bool> picking;
  @override
  State<DisputesPanel> createState() => _DisputesState();
}

class _DisputesState extends State<DisputesPanel> implements _DocumentHost {
  bool busy = false, loaded = false, checked = false, proof = false;
  final fields = <String, TextEditingController>{};

  String? error, note, last, key;

  VoidCallback? stop;
  @override
  Gateway get api => widget.api;
  @override
  ValueChanged<bool> get picking => widget.picking;
  @override
  ValueChanged<VoidCallback?> get cancel => (f) {
    if (mounted) {
      setState(() => stop = f);
    }
  };
  @override
  _RunLease get run => request;
  bool get active =>
      mounted &&
      widget.session.signedIn &&
      widget.session.current == widget.workspace;
  bool get disabled => busy || stop != null;
  @override
  void dispose() {
    stop?.call();
    scroll.dispose();
    for (final c in fields.values) {
      c.dispose();
    }
    super.dispose();
  }

  TextEditingController input(String name) =>
      fields.putIfAbsent(name, () => TextEditingController());
  String value(String name) => input(name).text.trim();
  Future<T?> request<T>(Future<T> Function(Session) action) async {
    if (!active || busy) {
      return null;
    }
    setState(() {
      busy = true;
      error = note = null;
    });
    try {
      await widget.session.waitUntilIdle();
      if (!active) {
        return null;
      }
      final result = await widget.session.canonicalRequest(action);
      if (!active) {
        return null;
      }
      if (result == null) {
        throw widget.session.problem ?? Problem.unavailable;
      }
      return result;
    } catch (e) {
      if (!active) {
        return null;
      }
      if (e == Problem.stepUp) {
        proof = true;
      }
      if (e == Problem.denied ||
          e == Problem.revoked ||
          e == Problem.conflict) {
        reset();
        selected = null;
        sites = [];
        rows = [];
        loaded = false;
      }
      error = e is Problem ? e.message : 'Check the case details and retry.';
      return null;
    } finally {
      if (active) {
        setState(() => busy = false);
      }
    }
  }

  Future<void> confirm(String method, String code, String? challenge) async {
    final ok = await request(
      (s) => api.confirmAccountProof(s, method, code, challenge: challenge),
    );
    if (ok == true && active) {
      setState(() {
        proof = false;
        note = 'Security confirmed. Check the details before submitting again.';
      });
    }
  }

  Widget button(String text, VoidCallback action) =>
      OutlinedButton(onPressed: disabled ? null : action, child: Text(text));
  Widget menu(
    String label,
    List<String> items,
    String current,
    ValueChanged<String> change,
  ) => DropdownButtonFormField<String>(
    decoration: InputDecoration(labelText: label),
    isExpanded: true,
    initialValue: current,
    items: [
      for (final v in items)
        DropdownMenuItem(value: v, child: Text(displayWords(v))),
    ],
    onChanged: disabled ? null : (v) => setState(() => change(v!)),
  );
  final scroll = ScrollController();
  String status = 'ALL', target = 'property', category = 'OTHER';
  List<OwnerRecord> sites = [];
  List<String> pages = [], files = [];
  List<OwnerDispute> rows = [];
  String? next, property, task;
  OwnerDispute? selected;
  static const labels = {
    'open': 'Open dispute',
    'reply': 'Add information',
    'withdraw': 'Withdraw dispute',
  };
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load();
    });
  }

  void reset([String? action]) {
    for (final c in fields.values) {
      c.clear();
    }
    files = [];
    sites = [];
    pages = [];
    property = next = null;
    task = action;
    target = 'property';
    category = 'OTHER';
    checked = proof = false;
    error = note = null;
    if (scroll.hasClients) {
      scroll.jumpTo(0);
    }
  }

  Future<void> load([String? id]) async {
    if (!active || disabled) return;
    setState(() {
      reset();
      selected = null;
      rows = [];
      loaded = false;
    });
    if (id == null) {
      final result = await request(
        (s) => api.disputes(
          s,
          widget.workspace,
          status: status == 'ALL' ? null : status,
        ),
      );
      if (active && result != null) {
        setState(() {
          rows = result;
          loaded = true;
        });
      }
    } else {
      final result = await request((s) => api.dispute(s, widget.workspace, id));
      if (active && result != null) {
        setState(() {
          selected = result;
          loaded = true;
        });
      }
    }
  }

  Future<void> properties([List<String> path = const []]) async {
    if (!active || disabled) return;
    setState(() {
      sites = [];
      property = next = null;
      pages = path;
    });
    final result = await request(
      (s) => api.ownerProperties(s, cursor: path.lastOrNull),
    );
    if (active && result != null) {
      setState(() {
        sites = result.items;
        next = result.cursor;
      });
    }
  }

  void begin(String? action) {
    setState(() => reset(action));
    if (action == 'open') properties();
  }

  Future<void> submit() async {
    if (!checked || task == null || disabled || proof || files.contains('')) {
      return;
    }
    final id = target == 'property'
        ? property
        : target == 'account'
        ? null
        : value('reference');
    final details = value('details'), outcome = value('outcome');
    final digest = jsonEncode([
      task,
      selected?.id,
      selected?.version,
      target,
      id,
      category,
      details,
      outcome,
      files,
    ]);
    if (last != digest) {
      last = digest;
      key = api.newIntent();
    }
    final result = await request(
      (s) => task == 'open'
          ? api.openDispute(
              s,
              widget.workspace,
              key!,
              type: target,
              target: id,
              category: category,
              summary: details,
              outcome: outcome,
              files: files,
            )
          : api.updateDispute(
              s,
              widget.workspace,
              selected!,
              key!,
              note: details,
              withdraw: task == 'withdraw',
              files: files,
            ),
    );
    if (active && result != null) {
      key = last = null;
      setState(() {
        reset();
        selected = result;
        note = 'Case recorded · ${displayWords(result.status)}';
      });
    }
  }

  Widget field(String name, String label, int max) => TextField(
    controller: input(name),
    enabled: !disabled,
    maxLength: max,
    maxLines: max > 500 ? 4 : 1,
    decoration: InputDecoration(labelText: label),
  );
  String date(String text) =>
      DateTime.parse(text).toLocal().toString().split('.').first;
  List<Widget> detail(OwnerDispute item) {
    final r = item.raw;
    return [
      button('All disputes', () => load()),
      Text(
        '${displayWords(r["category"])} · ${displayWords(item.status)}',
        style: Theme.of(context).textTheme.titleLarge,
      ),
      SelectableText('Case ${item.id} · ${date(r["created_at"])}'),
      SelectableText('${displayWords(r["target_type"])} · ${item.target}'),
      if (r['urgent']) const Text('Priority review'),
      Text(r['summary']),
      if (r['desired_outcome'] != null)
        Text('Requested outcome · ${r["desired_outcome"]}'),
      if (r['admin_case_ref'] != null)
        Text('Review reference · ${r["admin_case_ref"]}'),
      if (r['information_request'] != null)
        Text('Reviewer request · ${r["information_request"]}'),
      if (r['resolution_code'] != null)
        Text('Decision · ${displayWords(r["resolution_code"])}'),
      if (r['resolution_note'] != null) Text(r['resolution_note']),
      if (r['resolved_at'] != null) Text('Closed ${date(r["resolved_at"])}'),
      Text('Case evidence', style: Theme.of(context).textTheme.titleMedium),
      if (item.evidence.isEmpty) const Text('No evidence submitted.'),
      for (final v in item.evidence)
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(
            '${displayWords(v["submitted_by"])} · ${date(v["created_at"])}',
          ),
          subtitle: SelectableText(
            [
              if (v['note'] != null) v['note'],
              if (v['media_id'] != null) 'Private file · ${v["media_id"]}',
            ].join('\n'),
          ),
        ),
      if (activeCases.contains(item.status)) ...[
        FilledButton(
          onPressed: disabled ? null : () => begin('reply'),
          child: const Text('Add information'),
        ),
        button('Withdraw dispute', () => begin('withdraw')),
      ],
    ];
  }

  List<Widget> form(String action) => [
    Text(labels[action]!, style: Theme.of(context).textTheme.titleLarge),
    if (selected != null) Text('${selected!.id}\n${selected!.raw["summary"]}'),
    if (action == 'open') ...[
      menu('Related record', disputeTargets, target, (v) {
        target = v;
        property = null;
        input('reference').clear();
        if (v == 'property') {
          WidgetsBinding.instance.addPostFrameCallback((_) {
            if (active) properties();
          });
        }
      }),
      if (target == 'property') ...[
        if (sites.isEmpty && !busy)
          button('Reload properties', () => properties()),
        if (sites.isNotEmpty)
          DropdownButtonFormField<String>(
            decoration: const InputDecoration(labelText: 'Property'),
            isExpanded: true,
            initialValue: property,
            items: [
              for (final site in sites)
                DropdownMenuItem(
                  value: site.id,
                  child: Text(
                    '${site.title} · ${site.id.substring(28)}',
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
            ],
            onChanged: disabled ? null : (v) => setState(() => property = v),
          ),
        if (pages.isNotEmpty)
          button(
            'Previous properties',
            () => properties(pages.sublist(0, pages.length - 1)),
          ),
        if (next != null)
          button('Next properties', () => properties([...pages, next!])),
      ] else if (target == 'account')
        const Text('This concerns your personal owner account.')
      else
        field('reference', '${displayWords(target)} reference', 36),
      menu('Issue category', disputeCategories, category, (v) => category = v),
      field('outcome', 'Requested outcome (optional)', 1000),
    ],
    if (action == 'withdraw')
      const Text(
        'Withdrawing closes this dispute. Previously submitted evidence stays on file.',
      )
    else ...[
      field(
        'details',
        action == 'open' ? 'What happened?' : 'Additional information',
        action == 'open' ? 4000 : 2000,
      ),
      const Text(
        'Evidence stays in the case history. Leave out passcodes and unrelated personal details.',
      ),
      for (int i = 0; i < files.length; i++)
        KeyedSubtree(
          key: ValueKey('case-$i'),
          child: _AgreementFile(
            parent: this,
            kind: 'DISPUTE_EVIDENCE',
            label: 'Case document ${i + 1}',
            ready: (id) {
              if (active && i < files.length) {
                setState(() => files[i] = id ?? '');
              }
            },
          ),
        ),
      if (files.length < 20)
        button('Attach evidence', () => setState(() => files.add(''))),
      if (files.isNotEmpty)
        button(
          'Remove last document',
          () => setState(() => files.removeLast()),
        ),
    ],
    CheckboxListTile(
      value: checked,
      title: const Text('I confirm this case action'),
      onChanged: disabled ? null : (v) => setState(() => checked = v!),
    ),
    if (proof)
      SecurityProof(
        session: widget.session,
        api: api,
        busy: busy,
        confirm: confirm,
      ),
    FilledButton(
      onPressed: disabled || !checked || proof || files.contains('')
          ? null
          : submit,
      child: Text('Confirm ${labels[action]!.toLowerCase()}'),
    ),
    button('Cancel changes', () => begin(null)),
  ];
  @override
  Widget build(BuildContext context) {
    if (!active) return const SizedBox.shrink();
    final children = <Widget>[
      Text('Disputes', style: Theme.of(context).textTheme.headlineMedium),
      if (task != null)
        ...form(task!)
      else if (selected != null)
        ...detail(selected!)
      else ...[
        const Text(
          'Personal workspace · Track concerns, share evidence and check the review team’s decision.',
        ),
        menu('Case status', ['ALL', ...caseStates], status, (v) {
          status = v;
          WidgetsBinding.instance.addPostFrameCallback((_) {
            if (active) load();
          });
        }),
        FilledButton(
          onPressed: disabled ? null : () => begin('open'),
          child: const Text('New dispute'),
        ),
        if (!loaded && !busy) button('Reload disputes', () => load()),
        if (loaded && rows.isEmpty) const Text('No disputes match this view.'),
        for (final row in rows)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(
              '${displayWords(row.raw["category"])} · ${displayWords(row.status)}',
            ),
            subtitle: Text(
              '${row.raw["urgent"] ? "Priority review · " : ""}${displayWords(row.raw["target_type"])} · ${date(row.raw["created_at"])}',
            ),
            trailing: const Icon(Icons.chevron_right),
            onTap: disabled ? null : () => load(row.id),
          ),
      ],
      if (busy) const LinearProgressIndicator(),
      if (error != null || note != null)
        Semantics(liveRegion: true, child: Text(error ?? note!)),
    ];
    final list = ListView.separated(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      physics: const AlwaysScrollableScrollPhysics(),
      itemCount: children.length,
      itemBuilder: (_, i) => children[i],
      separatorBuilder: (_, _) => const SizedBox(height: 12),
    );
    return task == null
        ? RefreshIndicator(onRefresh: () => load(selected?.id), child: list)
        : list;
  }
}
