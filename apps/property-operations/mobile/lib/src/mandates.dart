part of 'professional_services.dart';

class _Mandates extends StatefulWidget {
  const _Mandates({required this.area, required this.back});
  final ProfessionalServices area;
  final VoidCallback back;
  @override
  State<_Mandates> createState() => _MandatesState();
}

class _MandatesState extends State<_Mandates> {
  Workspace get workspace => widget.area.workspace;
  Gateway get api => widget.area.api;
  OwnerPage<ClientMandate>? page;
  ClientMandate? selected;
  MandateSection? register;
  bool feedback = false, handover = false, room = false, billing = false;
  Map<String, dynamic>? proposal;
  String? cursor, id, error, notice, hash, intent;
  String reason = '';
  bool busy = false, review = false, consent = false;
  bool? accept;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  Future<T?> send<T>(
    Future<T> Function(Session) action, {
    bool write = false,
  }) async {
    final session = widget.area.session;
    await session.waitUntilIdle();
    if (!mounted) return null;
    return session.scopedRequest(workspace, action, write: write);
  }

  Future<void> load({String? entry, String? message}) async {
    if (busy) return;
    setState(() {
      busy = true;
      id = entry;
      review = false;
      error = null;
      notice = message;
      selected = null;
      page = null;
    });
    if (entry == null) {
      page = await send((s) => api.mandates(s, workspace, cursor));
    } else {
      selected = await send((s) => api.readMandate(s, workspace, entry));
    }
    if (mounted) {
      setState(() {
        busy = false;
        if (selected == null && page == null) {
          error = 'Could not read the latest mandate information.';
        }
      });
    }
  }

  void start([Map<String, dynamic>? item, bool? answer]) {
    setState(() {
      proposal = item;
      accept = answer;
      review = true;
      consent = false;
      notice = null;
      error = null;
      reason = '';
    });
  }

  Future<void> confirm() async {
    if (!consent || busy || selected == null) return;
    final m = selected!;
    if (proposal == null && reason.trim().length < 5) {
      setState(() => error = 'Give a reason with at least five characters.');
      return;
    }
    final key = jsonEncode([
      m.id,
      m.version,
      proposal?['id'],
      proposal?['digest'],
      accept,
      reason,
    ]);
    if (hash != key) {
      hash = key;
      intent = api.newRequestReference();
    }
    setState(() {
      busy = true;
      error = null;
    });
    final result = await send(
      (s) => api.decideMandate(
        s,
        workspace,
        m,
        intent!,
        reason: reason,
        change: proposal,
        accept: accept,
      ),
      write: true,
    );
    if (!mounted) return;
    setState(() {
      busy = false;
    });
    if (result == true) {
      hash = null;
      await load(
        entry: m.id,
        message: proposal == null
            ? 'Mandate terminated.'
            : accept == true
            ? 'Change accepted.'
            : 'Change declined.',
      );
    } else {
      setState(
        () => error =
            'Decision unconfirmed. Refresh the mandate before trying again.',
      );
    }
  }

  List<Widget> change(ClientMandate m, Map<String, dynamic> c) {
    final cap = c['kind'] == 'EXPENSE_CAP';
    final int delta = c['amount_minor'];
    return [
      Text(
        '${displayWords(c["kind"])} · ${displayWords(c["state"])}',
        style: Theme.of(context).textTheme.titleMedium,
      ),
      Text(c['description']),
      if (c['ends_on'] != null)
        Text('New end date · ${ClientMandate.date(c["ends_on"])}'),
      if (delta > 0) ...[
        Text(
          '${cap ? "Expense limit" : "Fee"} increase · ${formatAmount(m.currency, delta)}',
        ),
        if (c['state'] == 'PROPOSED')
          Text(
            'Proposed total · ${formatAmount(m.currency, delta + (cap ? m.cap : m.fee))}',
          ),
      ],
    ];
  }

  List<Widget> detail(ClientMandate m) {
    final v = m.raw;
    return [
      Text(m.title, style: Theme.of(context).textTheme.headlineSmall),
      Text(
        '${displayWords(v["service"])} · ${v["jurisdiction"]} · ${displayWords(m.state)}',
      ),
      if (v['property_ref'] != null)
        SelectableText(
          'Property · ${v["property_label"] ?? ""} · ${v["property_ref"]}',
        ),
      SelectableText('Mandate · ${m.id}'),
      const Divider(),
      GuideSpot(
        'mandate-terms',
        Text(
          'Agreed fee · ${formatAmount(m.currency, m.fee)}',
          style: Theme.of(context).textTheme.titleMedium,
        ),
      ),
      if (v['source_fee'] == true)
        const Text('Set by the original appointment'),
      Text('Expense limit · ${formatAmount(m.currency, m.cap)}'),
      for (final name in [
        'starts_on',
        'ends_on',
        'client_accepted_at',
        'provider_accepted_at',
      ])
        if (v[name] != null)
          Text(
            '${displayWords(name.toUpperCase())} · ${ClientMandate.date(v[name])}',
          ),
      if ((v['client_accepted_by'] ?? '') != '')
        Text('Accepted by · ${v["client_accepted_by"]}'),
      if ((v['end_reason'] ?? '') != '')
        Text('Reason for ending · ${v["end_reason"]}'),
      const Divider(),
      if (review) ...[
        if (proposal case final item?) ...[
          Text(
            accept == true ? 'Accept change' : 'Decline change',
            style: Theme.of(context).textTheme.titleLarge,
          ),
          ...change(m, item),
          const Text('This decision does not authorise a payment.'),
        ] else ...[
          Text('End mandate', style: Theme.of(context).textTheme.titleLarge),
          const Text(
            'This ends the appointment. Existing obligations may remain.',
          ),
          TextFormField(
            maxLength: 500,
            maxLines: 3,
            decoration: const InputDecoration(labelText: 'Reason for ending'),
            onChanged: (v) => reason = v,
          ),
        ],
        CheckboxListTile(
          value: consent,
          onChanged: (v) => setState(() => consent = v ?? false),
          title: Text(
            'I reviewed this decision for ${workspace.title} and have authority to proceed.',
          ),
        ),
        if (error != null) Semantics(liveRegion: true, child: Text(error!)),
        FilledButton(
          onPressed: consent && !busy ? confirm : null,
          child: Text(
            proposal == null
                ? 'Confirm termination'
                : 'Confirm change decision',
          ),
        ),
        TextButton(
          onPressed: () => setState(() {
            review = false;
            error = null;
          }),
          child: const Text('Cancel'),
        ),
      ] else ...[
        Wrap(
          spacing: 8,
          children: [
            for (final name in MandateSection.values)
              OutlinedButton(
                onPressed: () => setState(() => register = name),
                child: Text(name.title),
              ),
            OutlinedButton(
              onPressed: () => setState(() => billing = true),
              child: const Text('Invoices'),
            ),
            OutlinedButton(
              onPressed: () => setState(() => room = true),
              child: const Text('Documents'),
            ),
            if (m.raw['provider_accepted_at'] != null)
              OutlinedButton(
                onPressed: () => setState(() => feedback = true),
                child: const Text('Service feedback'),
              ),
            if (m.ended)
              OutlinedButton(
                onPressed: () => setState(() => handover = true),
                child: const Text('Hand over files'),
              ),
          ],
        ),
        Text(
          'Professional team',
          style: Theme.of(context).textTheme.titleMedium,
        ),
        if (m.team.isEmpty) const Text('No members returned.'),
        for (final t in m.team)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(
              '${displayWords(t["discipline"])} · ${displayWords(t["role"])} · ${t["active"] ? "Active" : "Ended"}',
            ),
            subtitle: Text(t['account_id']),
          ),
        const Divider(),
        Text(
          'Proposed changes',
          style: Theme.of(context).textTheme.titleMedium,
        ),
        if (m.changes.isEmpty) const Text('No changes returned.'),
        for (final c in m.changes) ...[
          ...change(m, c),
          if (m.canAnswer(c)) ...[
            OutlinedButton(
              onPressed: () => start(c, true),
              child: const Text('Accept change'),
            ),
            OutlinedButton(
              onPressed: () => start(c, false),
              child: const Text('Decline change'),
            ),
          ],
          const Divider(),
        ],
        if (m.changes.length == 100 || m.team.length == 100)
          const Text(
            'The service returns up to 100 team members and 100 changes.',
          ),
        OutlinedButton(
          onPressed: () => load(entry: id),
          child: const Text('Refresh mandate'),
        ),
        if (m.canEnd)
          TextButton(
            onPressed: () => start(),
            child: const Text('End mandate'),
          ),
      ],
    ];
  }

  @override
  Widget build(BuildContext context) => feedback && selected != null
      ? _ServiceFeedback(
          area: widget.area,
          from: selected!,
          back: () {
            feedback = false;
            load(entry: id);
          },
        )
      : handover && selected != null
      ? _FileHandover(widget.area, selected!, () {
          handover = false;
          load(entry: id);
        })
      : room && selected != null
      ? _RoomDocuments(widget.area, selected!, () {
          room = false;
          load(entry: id);
        })
      : billing && selected != null
      ? _Invoices(widget.area, selected!, () {
          billing = false;
          load(entry: id);
        })
      : register != null && selected != null
      ? _Register(widget.area, selected!, register!, () {
          register = null;
          load(entry: id);
        })
      : ListView(
          key: ValueKey([cursor, id, review].join('/')),
          padding: const EdgeInsets.all(20),
          children: [
            TextButton(
              onPressed: busy
                  ? null
                  : id == null
                  ? widget.back
                  : () => load(),
              child: Text(
                id == null ? 'Back to professionals' : 'All mandates',
              ),
            ),
            Text(
              'Professional mandates',
              style: Theme.of(context).textTheme.displaySmall,
            ),
            Text(workspace.title),
            SizedBox(
              height: 8,
              child: busy ? const LinearProgressIndicator() : null,
            ),
            Semantics(liveRegion: true, child: Text(notice ?? '')),
            if (!review && error != null) ...[
              Text(error!),
              OutlinedButton(
                onPressed: () => load(entry: id),
                child: const Text('Reload mandates'),
              ),
            ],
            if (page case final result?) ...[
              if (result.rows.isEmpty)
                Semantics(
                  container: true,
                  liveRegion: true,
                  child: const Text('No mandates on this page.'),
                ),
              for (final row in result.rows)
                Builder(
                  builder: (context) {
                    final tile = ListTile(
                      contentPadding: EdgeInsets.zero,
                      title: Text(row.title),
                      subtitle: Text(
                        '${displayWords(row.state)} · ${formatAmount(row.currency, row.fee)}',
                      ),
                      trailing: const Icon(Icons.chevron_right),
                      onTap: () => load(entry: row.id),
                    );
                    return result.rows.first == row
                        ? GuideSpot('mandate-item', tile)
                        : tile;
                  },
                ),
              if (cursor != null)
                TextButton(
                  onPressed: () {
                    cursor = null;
                    load();
                  },
                  child: const Text('First page'),
                ),
              if (result.next != null)
                OutlinedButton(
                  onPressed: () {
                    cursor = result.next;
                    load();
                  },
                  child: const Text('Next page'),
                ),
            ],
            if (selected case final m?)
              IgnorePointer(
                ignoring: busy,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: detail(m),
                ),
              ),
          ],
        );
}
