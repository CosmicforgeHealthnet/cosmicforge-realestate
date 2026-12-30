part of 'owner_operations.dart';

class PropertyClaims extends StatefulWidget {
  const PropertyClaims({
    super.key,
    required this.workspace,
    required this.session,
    required this.api,
    required this.picking,
  });
  final Workspace workspace;
  final SessionController session;
  final Gateway api;
  final ValueChanged<bool> picking;
  @override
  State<PropertyClaims> createState() => _ClaimState();
}

class _ClaimState extends State<PropertyClaims> implements _DocumentHost {
  ClaimView tab = ClaimView.mine;
  ClaimResults? list;
  ClaimRow? detail;
  bool busy = false;
  String? notice;
  VoidCallback? abort;
  final attempts = <String, String>{};
  @override
  Gateway get api => widget.api;
  @override
  ValueChanged<bool> get picking => widget.picking;
  @override
  ValueChanged<VoidCallback?> get cancel => (f) {
    if (mounted) setState(() => abort = f);
  };
  @override
  _RunLease get run => request;
  Workspace get workspace => widget.workspace;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load(tab);
    });
  }

  @override
  void dispose() {
    abort?.call();
    super.dispose();
  }

  Future<T?> request<T>(Future<T> Function(Session) action) async {
    final scope = widget.session.scope;
    if (busy ||
        !mounted ||
        scope == null ||
        scope.workspaceId != workspace.id) {
      return null;
    }
    setState(() => busy = true);
    await widget.session.waitUntilIdle();
    if (!mounted || scope != widget.session.scope) return null;
    final result = await widget.session.canonicalRequest(action);
    if (!mounted) return null;
    setState(() => busy = false);
    return widget.session.scope == scope ? result : null;
  }

  Future<void> load(ClaimView section) async {
    if (busy) return;
    setState(() {
      notice = null;
      detail = null;
      list = null;
      tab = section;
    });
    final result = await request((s) => api.claimRows(s, workspace, section));
    if (mounted) setState(() => list = result);
  }

  Future<void> open(ClaimRow row) async {
    final result = await request((s) => api.claimDetail(s, workspace, row.id));
    if (result != null && mounted) {
      setState(() {
        detail = result;
        notice = null;
      });
    }
  }

  Future<void> submit(
    ClaimRow row,
    ClaimAction action,
    String statement,
    List<String> files,
  ) async {
    final title = action.title;
    if (!await _confirmLease(
          context,
          title,
          '${workspace.title} · ${row.title}\n${row.buyer}\n$statement\n${files.length} document(s)\nThis action records your decision. It does not grant ownership or reverse a transfer automatically.',
        ) ||
        !mounted) {
      return;
    }
    final key = jsonEncode([
      row.id,
      row.version,
      action.name,
      statement,
      files,
    ]);
    final result = await request(
      (s) => api.claimStep(
        s,
        workspace,
        row,
        action,
        statement,
        files,
        attempts[key] ??= api.newIntent(),
      ),
    );
    if (!mounted || result == null) return;
    setState(() {
      attempts.clear();
      if (result is ClaimRow) {
        tab = ClaimView.mine;
        detail = result;
        list = null;
        notice = 'Claim updated · ${displayWords(result.state)}';
      } else if (result is List<ClaimRow>) {
        list = (rows: result, waiting: null);
        notice = 'Objection recorded. Review the current sale record.';
      }
    });
  }

  Widget entry(ClaimRow row, {bool expanded = false}) => Card(
    key: ValueKey('${row.id}/${row.version}/$expanded'),
    child: Padding(
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(row.title, style: Theme.of(context).textTheme.titleLarge),
          if (row.place.isNotEmpty) Text(row.place),
          if (row.state.isNotEmpty) Text(displayWords(row.state)),
          Text(
            '${row.view == ClaimView.shared ? "Closed" : "Updated"} · ${DateTime.tryParse(row.when)?.toLocal() ?? row.when}',
          ),
          if (row.share != null)
            Text('${row.buyer} · ${row.share! / 100}% share'),
          if (row.sale != null)
            SelectableText('Sale · ${row.sale}\nProperty · ${row.property}'),
          if (row.unit.isNotEmpty) SelectableText('Unit · ${row.unit}'),
          if (row.view == ClaimView.mine && !expanded)
            OutlinedButton(
              onPressed: () => open(row),
              child: const Text('Review claim'),
            )
          else ...[
            if (row.registration.isNotEmpty) Text(row.registration),
            for (final pair in row.facts.entries)
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(displayWords(pair.key)),
                subtitle: Text(
                  pair.value.isEmpty ? 'Unavailable' : displayWords(pair.value),
                ),
              ),
            if (row.missing.isNotEmpty)
              Text('Required · ${row.missing.map(displayWords).join(", ")}'),
            if (row.notice.isNotEmpty) Text(row.notice),
            if (row.contested) const Text('This claim is contested.'),
            if (row.reason.isNotEmpty) Text(row.reason),
            if (row.property.isNotEmpty && row.sale == null)
              SelectableText('Source property · ${row.property}'),
            if (row.statement.isNotEmpty) Text(row.statement),
            if (row.expires.isNotEmpty && row.actions.isNotEmpty)
              Text('Expiry · ${row.expires}'),
            for (final action in row.actions)
              _ClaimForm(
                key: ValueKey(action),
                host: this,
                row: row,
                action: action,
              ),
            if (expanded)
              Text(
                'Claim history',
                style: Theme.of(context).textTheme.titleMedium,
              ),
            if (expanded && row.history.isEmpty)
              const Text('No changes recorded.'),
            for (final event in row.history)
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(
                  '${displayWords(event.action)} · ${displayWords(event.to)}',
                ),
                subtitle: Text('${event.at}\n${event.summary}'),
              ),
          ],
        ],
      ),
    ),
  );
  @override
  Widget build(BuildContext context) => RefreshIndicator(
    onRefresh: () async {
      if (busy) return;
      if (detail case final row?) {
        await open(row);
      } else {
        await load(tab);
      }
    },
    child: ListView(
      padding: const EdgeInsets.all(18),
      children: [
        Text(
          'Property claims',
          style: Theme.of(context).textTheme.headlineSmall,
        ),
        Text(
          '${workspace.title} · A claim starts a review. It does not prove title or grant access.',
        ),
        if (busy) const LinearProgressIndicator(),
        if (abort != null)
          TextButton(onPressed: abort, child: const Text('Cancel upload')),
        if (notice != null) Semantics(liveRegion: true, child: Text(notice!)),
        IgnorePointer(
          ignoring: busy,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Wrap(
                spacing: 8,
                children: [
                  for (final v in ClaimView.values)
                    ChoiceChip(
                      label: Text(
                        [
                          'My claims',
                          'Shared purchases',
                          'Sold properties',
                        ][v.index],
                      ),
                      selected: v == tab && detail == null,
                      onSelected: (_) => load(v),
                    ),
                ],
              ),
              if (detail case final row?) ...[
                TextButton(
                  onPressed: () => load(ClaimView.mine),
                  child: const Text('Back to claims'),
                ),
                entry(row, expanded: true),
              ] else if (list case final result?) ...[
                if (result.rows.isEmpty)
                  Text(switch (tab) {
                    ClaimView.shared =>
                      'No eligible purchases here. Link Marketplace in Settings and allow purchase sharing in Marketplace. Company purchases require a matching registration number.',
                    ClaimView.mine =>
                      'No claims here. Check Shared purchases to get started.',
                    ClaimView.sales => 'No claims returned for your sales.',
                  }),
                if ((result.waiting ?? 0) > 0)
                  Text(
                    '${result.waiting} awaiting confirmation or sharing in Marketplace.',
                  ),
                for (final row in result.rows) entry(row),
                if (tab != ClaimView.shared)
                  const Text('The service returns up to 100 recent records.'),
              ] else if (!busy)
                OutlinedButton(
                  onPressed: () => load(tab),
                  child: const Text('Reload records'),
                ),
            ],
          ),
        ),
      ],
    ),
  );
}

class _ClaimForm extends StatefulWidget {
  const _ClaimForm({
    super.key,
    required this.host,
    required this.row,
    required this.action,
  });
  final _ClaimState host;
  final ClaimRow row;
  final ClaimAction action;
  @override
  State<_ClaimForm> createState() => _ClaimFormState();
}

class _ClaimFormState extends State<_ClaimForm> {
  late String statement = widget.action == ClaimAction.correct
      ? widget.row.statement
      : '';
  late final List<String> files = widget.action == ClaimAction.correct
      ? [...widget.row.evidence]
      : [];
  String? error;
  bool pending = false;
  int slot = 0;
  void send() {
    if (widget.action.explain &&
        (statement.trim().length < 10 ||
            utf8.encode(statement).length > 2000)) {
      setState(
        () => error =
            'Use at least 10 characters and no more than 2,000 UTF-8 bytes.',
      );
      return;
    }
    widget.host.submit(
      widget.row,
      widget.action,
      statement.trim(),
      List.of(files),
    );
  }

  @override
  Widget build(BuildContext context) => widget.action.explain
      ? ExpansionTile(
          maintainState: true,
          title: Text(widget.action.title),
          children: [
            if (widget.action == ClaimAction.correct)
              const Text(
                'This replaces the previous statement and evidence list.',
              ),
            TextFormField(
              initialValue: statement,
              maxLength: 2000,
              minLines: 2,
              maxLines: 6,
              decoration: const InputDecoration(labelText: 'Statement'),
              onChanged: (v) => statement = v,
            ),
            for (final id in files)
              ListTile(
                title: Text(id),
                trailing: IconButton(
                  tooltip: 'Remove evidence',
                  onPressed: () => setState(() => files.remove(id)),
                  icon: const Icon(Icons.remove_circle_outline),
                ),
              ),
            if (files.length < 20)
              KeyedSubtree(
                key: ValueKey(slot),
                child: _AgreementFile(
                  parent: widget.host,
                  label: 'Attach evidence',
                  ready: (v) {
                    if (!mounted) return;
                    setState(() {
                      pending = v == null;
                      if (v != null) {
                        if (!files.contains(v)) files.add(v);
                        slot++;
                      }
                    });
                  },
                ),
              ),
            if (pending)
              TextButton(
                onPressed: () => setState(() {
                  pending = false;
                  slot++;
                }),
                child: const Text('Discard attachment'),
              ),
            if (error != null) Text(error!),
            FilledButton(
              onPressed: pending ? null : send,
              child: Text(widget.action.title),
            ),
          ],
        )
      : OutlinedButton(onPressed: send, child: Text(widget.action.title));
}
