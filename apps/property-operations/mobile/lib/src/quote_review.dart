part of 'professional_services.dart';

class _QuoteReview extends StatefulWidget {
  const _QuoteReview({
    required this.item,
    required this.area,
    required this.back,
  });
  final QuoteRequest item;
  final ProfessionalServices area;
  final VoidCallback back;
  @override
  State<_QuoteReview> createState() => _ReviewState();
}

class _ReviewState extends State<_QuoteReview> {
  Gateway get api => widget.area.api;
  Workspace get workspace => widget.area.workspace;
  ProposalReview? detail;
  ConflictNotice? disclosure;
  bool busy = false;
  ProposalAction? action;
  IssuedProposal? selected;
  String? notice, last, token;
  final fields = <String, String>{};
  final form = GlobalKey<FormState>();
  bool consent = false;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  Future<T?> send<T>(
    Future<T> Function(Session) request, {
    bool write = false,
  }) async {
    final session = widget.area.session;
    await session.waitUntilIdle();
    if (!mounted) return null;
    return session.scopedRequest(workspace, request, write: write);
  }

  Future<void> load({String? message}) async {
    if (!mounted || busy) return;
    setState(() {
      busy = true;
      notice = message;
      disclosure = null;
      detail = null;
    });
    final id = widget.item.id;
    final record = await send((s) => api.reviewRequest(s, workspace, id));
    if (!mounted) return;
    final check = record?.raw['conflict'] == null
        ? null
        : await send((s) => api.readDisclosure(s, workspace, id));
    if (mounted) {
      setState(() {
        detail = record;
        disclosure = check;
        busy = false;
      });
    }
  }

  void edit(ProposalAction? next, [IssuedProposal? quote]) {
    setState(() {
      fields.clear();
      consent = false;
      notice = null;
      action = next;
      selected = quote;
    });
  }

  Future<void> submit() async {
    if (busy || !form.currentState!.validate()) return;
    final a = action!;
    final body = {...fields};
    if (a == ProposalAction.withdraw || a == ProposalAction.decline) {
      body.putIfAbsent('reason', () => '');
    }
    final key = jsonEncode([
      widget.item.id,
      a.name,
      selected?.id,
      selected?.digest,
      disclosure?.digest,
      body,
    ]);
    if (last != key) {
      last = key;
      token = api.newRequestReference();
    }
    setState(() {
      busy = true;
      notice = null;
    });
    final id = await send(
      (s) => api.replyToRequest(
        s,
        workspace,
        detail!,
        a,
        body,
        token!,
        quote: selected,
        notice: disclosure,
      ),
      write: true,
    );
    if (!mounted) return;
    setState(() {
      busy = false;
    });
    if (id == null) {
      setState(
        () => notice =
            'No confirmation received. Check the latest request before changing this decision.',
      );
      return;
    }
    edit(null);
    last = null;
    await load(
      message: a == ProposalAction.accept
          ? 'Mandate $id awaits the professional’s acceptance. Payment remains separate.'
          : a == ProposalAction.clarify
          ? 'Clarification sent.'
          : 'Decision recorded.',
    );
  }

  Widget field(
    String name,
    String label,
    int max, {
    bool optional = false,
    bool multi = false,
  }) => TextFormField(
    key: ValueKey(name),
    decoration: InputDecoration(labelText: label),
    maxLength: max,
    maxLines: multi ? 4 : 1,
    onChanged: (v) => fields[name] = v.trim(),
    validator: (v) => !optional && (v ?? '').trim().length < 2
        ? 'Enter at least two characters.'
        : null,
  );
  Widget command(ProposalAction a, [IssuedProposal? q]) =>
      OutlinedButton(onPressed: () => edit(a, q), child: Text(a.label));
  String stamp(String raw) {
    final d = DateTime.parse(raw).toLocal();
    return '${MaterialLocalizations.of(context).formatMediumDate(d)} · ${TimeOfDay.fromDateTime(d).format(context)}';
  }

  List<Widget> terms(IssuedProposal q) {
    final v = q.raw;
    String cash(int n) => formatAmount(q.currency, n);
    return [
      Text(
        'Revision ${v["revision"]} · ${displayWords(q.state)} · ${cash(q.amount)}',
        style: Theme.of(context).textTheme.titleMedium,
      ),
      Text(
        '${displayWords(v["basis"])} · Valid until ${stamp(v["valid_until"])}',
      ),
      Text(
        '${v["starts_on"]?.substring(0, 10) ?? "Start to be agreed"} to ${v["ends_on"].substring(0, 10)}',
      ),
      for (final line in q.lines)
        Padding(
          padding: const EdgeInsets.symmetric(vertical: 6),
          child: Text(
            [
              line['code'],
              displayWords(line['component']),
              line['description'],
              cash(line['amount_minor']),
              if ((line['hours'] ?? '') != '')
                '${line["hours"]} hours at ${cash(line["rate_minor"])}',
              if ((line['due_on'] ?? '') != '') 'Due ${line["due_on"]}',
            ].join(' · '),
          ),
        ),
      Text('Deliverables · ${q.deliverables.join(" · ")}'),
      Text(
        'Expenses · ${v["expense_policy"]} · Cap ${cash(v["expense_cap_minor"])}',
      ),
      Text(
        'Cancellation · ${v["cancellation_terms"]} · No-show fee ${cash(v["no_show_fee_minor"])}',
      ),
      for (final key in ['assumptions', 'reliance', 'exclusions'])
        if (v[key] != '')
          Text('${displayWords(key.toUpperCase())} · ${v[key]}'),
    ];
  }

  List<Widget> declaration(ConflictNotice d) => [
    Text(
      displayWords(d.outcome),
      style: Theme.of(context).textTheme.titleMedium,
    ),
    Text(d.statement),
    for (final p in d.parties)
      Text('${p["name"]} · ${displayWords(p["relationship"])}'),
    for (final i in d.interests)
      Text('${displayWords(i["code"])} · ${i["detail"]}'),
    for (final f in d.findings)
      Text(
        '${displayWords(f["code"])} · ${f["detail"]} · ${f["waivable"] ? "Consent possible" : "Cannot be waived"}',
      ),
    if (d.raw['waived_at'] != null)
      Text(
        'Consent recorded ${stamp(d.raw["waived_at"])} · ${d.raw["waived_by"]}',
      ),
  ];
  Widget editor(ProposalAction a) => Form(
    key: form,
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(a.label, style: Theme.of(context).textTheme.titleLarge),
        if (selected case final q?) ...terms(q),
        if (a == ProposalAction.clarify)
          field('body', 'Message', 3000, multi: true),
        if (a == ProposalAction.withdraw || a == ProposalAction.decline) ...[
          const Text('This closes the request and its open quotes.'),
          field('reason', 'Reason (optional)', 500, optional: true),
        ],
        if (a == ProposalAction.waive) ...[
          ...declaration(disclosure!),
          const Text(
            'You consent to proceeding despite the disclosed interests.',
          ),
        ],
        if (a == ProposalAction.accept) ...[
          const Text(
            'Acceptance creates a mandate awaiting the professional’s agreement. No payment is authorised.',
          ),
          field('capacity', 'Signing capacity', 150),
          field(
            'authority_reference',
            'Authority reference (optional)',
            200,
            optional: true,
          ),
        ],
        if (a == ProposalAction.accept || a == ProposalAction.waive)
          field('name', 'Full name', 150),
        if (a != ProposalAction.clarify)
          CheckboxListTile(
            value: consent,
            title: Text(
              'I reviewed this decision for ${workspace.title} and have authority to proceed.',
            ),
            onChanged: (v) => setState(() => consent = v ?? false),
          ),
        FilledButton(
          onPressed: !busy && (consent || a == ProposalAction.clarify)
              ? submit
              : null,
          child: Text('Confirm ${a.label.toLowerCase()}'),
        ),
        TextButton(onPressed: () => edit(null), child: const Text('Cancel')),
      ],
    ),
  );
  List<Widget> browse(ProposalReview item) {
    final d = disclosure;
    return [
      const Divider(),
      Text('Clarifications', style: Theme.of(context).textTheme.titleMedium),
      if (item.messages.isEmpty) const Text('No messages on this request.'),
      for (final m in item.messages)
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(
            '${m["side"] == "CLIENT" ? "Client" : "Professional"} · ${stamp(m["created_at"])}',
          ),
          subtitle: Text(m['body']),
        ),
      if (item.messages.length == 200)
        const Text('The service returns the first 200 messages.'),
      if (item.open) command(ProposalAction.clarify),
      const Divider(),
      Text('Conflict check', style: Theme.of(context).textTheme.titleMedium),
      if (item.raw['conflict'] == null)
        const Text('No disclosure has been issued.')
      else if (d == null)
        const Text('Disclosure unavailable. Refresh the request.')
      else ...[
        ...declaration(d),
        if (item.open && d.waivable) command(ProposalAction.waive),
      ],
      const Divider(),
      Text('Quotes', style: Theme.of(context).textTheme.titleMedium),
      if (item.quotes.isEmpty) const Text('No quotes have been issued.'),
      for (final q in item.quotes) ...[
        if (q == item.quotes.first)
          GuideSpot(
            'terms',
            Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: terms(q),
            ),
          )
        else
          ...terms(q),
        if (item.request.state == 'QUOTED' && q.state == 'ISSUED') ...[
          if (d != null &&
              d.outcome == item.raw['conflict'] &&
              const ['CLEAR', 'WAIVED'].contains(d.outcome) &&
              DateTime.parse(q.raw['valid_until']).isAfter(DateTime.now()))
            command(ProposalAction.accept, q),
          command(ProposalAction.decline, q),
        ],
        const Divider(),
      ],
      if (item.open) command(ProposalAction.withdraw),
    ];
  }

  @override
  Widget build(BuildContext context) => ListView(
    key: ValueKey(action),
    padding: const EdgeInsets.all(20),
    children: [
      Align(
        alignment: Alignment.centerLeft,
        child: TextButton(
          onPressed: busy ? null : widget.back,
          child: const Text('Back to requests'),
        ),
      ),
      Text('Request review', style: Theme.of(context).textTheme.displaySmall),
      Text(workspace.title),
      SelectableText(widget.item.id),
      SizedBox(height: 8, child: busy ? const LinearProgressIndicator() : null),
      Semantics(liveRegion: true, child: Text(notice ?? '')),
      IgnorePointer(
        ignoring: busy,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (detail case final r?) ...[
              Text(
                r.request.purpose,
                style: Theme.of(context).textTheme.titleLarge,
              ),
              Text(
                '${displayWords(r.request.state)} · ${displayWords(r.request.service)} · ${r.request.region}',
              ),
              Text(r.request.scope),
              if (r.raw['property_ref'] != null)
                SelectableText(
                  'Property · ${r.raw["property_label"] ?? ""} · ${r.raw["property_ref"]}',
                ),
              if (r.raw['mandate_id'] != null)
                SelectableText('Mandate · ${r.raw["mandate_id"]}'),
              if (action case final a?) editor(a) else ...browse(r),
            ] else if (!busy)
              const Text('Could not load this request.'),
            if (!busy && action == null)
              OutlinedButton(
                onPressed: load,
                child: const Text('Refresh request'),
              ),
          ],
        ),
      ),
    ],
  );
}
