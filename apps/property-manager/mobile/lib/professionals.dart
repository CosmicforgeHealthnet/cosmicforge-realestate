part of 'main.dart';

bool verifiedCopy(P215Result r) {
  final info = r.integrity;
  return info?.current == true &&
      info?.content_intact == true &&
      info?.manifest_intact == true &&
      info?.signatures_valid == true &&
      r.state == 'SIGNED' &&
      r.manifest_digest?.isNotEmpty == true;
}

P220Body quoteInput(
  P287Result shown,
  P287Result live,
  String name,
  String region,
  String currency,
  String purpose,
  String scope, {
  String outputs = '',
  bool confidential = false,
  DateTime? deadline,
}) {
  if (live.accepting != true ||
      live.id == null ||
      live.id != shown.id ||
      live.service == null ||
      live.service != shown.service ||
      live.published_version == null ||
      live.published_version != shown.published_version ||
      live.jurisdictions?.contains(region) != true) {
    throw const GatewayError(409, 'REVIEW_AGAIN');
  }
  final deliverables = outputs
      .split('\n')
      .map((line) => line.trim())
      .where((line) => line.isNotEmpty)
      .toList();
  if (deliverables.length > 30 ||
      deliverables.any((line) => line.runes.length > 200) ||
      purpose.trim().runes.length > 300 ||
      scope.trim().runes.length > 5000 ||
      name.trim().runes.length < 2 ||
      name.trim().runes.length > 150) {
    throw const GatewayError(422, 'INVALID_QUOTE');
  }
  if (!RegExp('^[A-Z]{3}\$').hasMatch(currency) ||
      purpose.trim().runes.length < 5 ||
      scope.trim().runes.length < 10) {
    throw const GatewayError(422, 'INVALID_QUOTE');
  }
  return P220Body({
    'offering_id': live.id,
    'service': live.service,
    'requester_name': name,
    'jurisdiction': region,
    'currency': currency,
    'purpose': purpose.trim(),
    'scope': scope.trim(),
    if (confidential) 'confidential': true,
    if (deliverables.isNotEmpty) 'deliverables': deliverables,
    if (deadline != null)
      'deadline': deadline.toIso8601String().split('T').first,
  });
}

class ProfessionalPanel extends StatefulWidget {
  const ProfessionalPanel(this.gateway, this.mandate, this.name, {super.key});
  final Gateway gateway;
  ManagerClient get sdk => gateway.sdk;
  final P167ResultItemsItem mandate;
  final String name;
  @override
  State<ProfessionalPanel> createState() => _ProfessionalState();
}

class _ProfessionalState extends State<ProfessionalPanel> {
  int version = 0;
  String view = 'Requests', region = '', language = '';
  final trail = <String>[];
  ManagerClient get sdk => widget.sdk;
  Json get path => {
    'mandate_id': widget.mandate.mandate_id,
    'mandate_source': widget.mandate.mandate_source,
  };
  Json ref(String? id) => {...path, 'id': id};
  Json get page => {'limit': '10', 'cursor': ?trail.lastOrNull};
  void reset([String? tab]) => setState(() {
    version++;
    trail.clear();
    view = tab ?? view;
  });
  Widget pages(Iterable<Widget> list, String? next) => Column(
    children: [
      records(list),
      Wrap(
        children: [
          if (trail.isNotEmpty)
            TextButton(
              onPressed: () => setState(() => trail.removeLast()),
              child: const Text('Previous page'),
            ),
          if (next?.isNotEmpty == true)
            TextButton(
              onPressed: () => setState(() => trail.add(next!)),
              child: const Text('Next page'),
            ),
        ],
      ),
    ],
  );
  String value(int? n, String? c) =>
      n == null || c == null ? 'Amount unavailable' : minorAmount(n, c);
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Professional services'),
    children: [
      const Text(
        'Arrange advice and visits. The owner reviews commitments and payments.',
      ),
      DropdownButtonFormField<String>(
        initialValue: view,
        key: ValueKey(view),
        decoration: const InputDecoration(labelText: 'Activity'),
        items: [
          for (final option in [
            'Requests',
            'Find a service',
            'Professionals',
            'Visits',
            'Engagements',
            'Reports',
            'Complaints',
            'Timeline',
          ])
            DropdownMenuItem(value: option, child: Text(option)),
        ],
        onChanged: reset,
      ),
      if (view == 'Find a service' || view == 'Professionals') ...[
        TextFormField(
          initialValue: region,
          decoration: const InputDecoration(
            labelText: 'Region code',
            hintText: 'NG-LA',
          ),
          onChanged: (s) => region = s.trim().toUpperCase(),
        ),
        TextFormField(
          initialValue: language,
          decoration: const InputDecoration(
            labelText: 'Language code',
            hintText: 'en',
          ),
          onChanged: (s) => language = s.trim().toLowerCase(),
        ),
        OutlinedButton(
          onPressed: () => reset(),
          child: Text(
            view == 'Professionals'
                ? 'Search professionals'
                : 'Search services',
          ),
        ),
      ],
      KeyedSubtree(
        key: ValueKey('$view-$version-${trail.length}'),
        child: switch (view) {
          'Professionals' => Load(
            () => sdk.p227(
              query: P227Query({
                ...path,
                if (region.isNotEmpty) 'region': region,
                if (language.isNotEmpty) 'language': language,
              }),
            ),
            (d) => d.mandate_id != widget.mandate.mandate_id
                ? const Text('Check the assignment.')
                : records(
                    d.items
                        .where((x) => x.verified)
                        .map(
                          (x) => ListTile(
                            title: Text(x.display_name),
                            subtitle: Text(
                              [
                                title(x.profession),
                                'Verified',
                                ...x.regions,
                                ...?x.languages,
                                if (x.fee_from_minor != null &&
                                    x.fee_currency != null)
                                  'From ${minorAmount(x.fee_from_minor!, x.fee_currency!)}',
                              ].join(' · '),
                            ),
                          ),
                        ),
                  ),
          ),
          'Find a service' => Load(
            () => sdk.p286(
              path: P286Path(path),
              query: P286Query({
                ...page,
                'accepting': 'true',
                if (region.isNotEmpty) 'jurisdiction': region,
                if (language.isNotEmpty) 'language': language,
              }),
            ),
            (d) => pages(
              (d.items ?? []).map(
                (x) => ExpansionTile(
                  title: Text(x.title ?? 'Service'),
                  subtitle: Text(x.provider_name ?? ''),
                  children: [
                    Load(() => sdk.p287(path: P287Path(ref(x.id))), offer),
                  ],
                ),
              ),
              d.next_cursor,
            ),
          ),
          'Visits' => Load(
            () => sdk.p184(path: P184Path(path), query: P184Query(page)),
            (d) => pages(
              (d.items ?? []).map(
                (x) => ExpansionTile(
                  title: Text(x.title ?? 'Visit'),
                  subtitle: Text(
                    '${title(x.state ?? '')} · ${x.starts_at == null ? '' : when(x.starts_at!)}',
                  ),
                  children: [
                    Text(x.directions ?? ''),
                    Text(x.access_requirements ?? ''),
                    if (x.state == 'PROPOSED' && x.version != null)
                      NativeDecision('Confirm visit without granting access', (
                        key,
                      ) async {
                        await sdk.p185(
                          path: P185Path(ref(x.id)),
                          key: key,
                          body: P185Body({
                            'version': x.version,
                            'state': 'CONFIRMED',
                            'allows_access': false,
                          }),
                        );
                      }, reset),
                    if (['PROPOSED', 'CONFIRMED'].contains(x.state) &&
                        x.version != null)
                      _Reason(
                        'Cancel visit',
                        (text, key) => sdk.p185(
                          path: P185Path(ref(x.id)),
                          key: key,
                          body: P185Body({
                            'version': x.version,
                            'state': 'CANCELLED',
                            'reason': text,
                          }),
                        ),
                        reset,
                        max: 500,
                      ),
                  ],
                ),
              ),
              d.next_cursor,
            ),
          ),
          'Engagements' => Load(
            () => sdk.p203(path: P203Path(path), query: P203Query(page)),
            (d) => pages(
              (d.items ?? []).map(
                (x) => ExpansionTile(
                  title: Text(title(x.service ?? 'Engagement')),
                  subtitle: Text(title(x.state ?? '')),
                  children: [
                    Load(
                      () => sdk.p204(path: P204Path(ref(x.id))),
                      (m) => Column(
                        children: [
                          Text(m.title ?? ''),
                          Text('Fee · ${value(m.fee_minor, m.currency)}'),
                          Text(
                            'Expense cap · ${value(m.expense_cap_minor, m.currency)}',
                          ),
                          for (final c
                              in m.changes ?? <P204ResultChangesItem>[])
                            ListTile(
                              title: Text(c.description ?? ''),
                              subtitle: Text(title(c.state ?? '')),
                            ),
                        ],
                      ),
                    ),
                    if (x.id != null) _EngagementCases(sdk, ref(x.id), reset),
                    ExpansionTile(
                      title: const Text('Questions'),
                      children: [
                        Load(
                          () => sdk.p210(path: P210Path(ref(x.id))),
                          (d) => records(
                            (d.items ?? []).map(
                              (q) => Column(
                                children: [
                                  ListTile(
                                    title: Text(q.question ?? ''),
                                    subtitle: Text(
                                      q.answer ?? title(q.state ?? ''),
                                    ),
                                  ),
                                  if (q.side == 'PROVIDER' && q.state == 'OPEN')
                                    _Reason(
                                      'Send answer',
                                      (text, key) => sdk.p212(
                                        key: key,
                                        path: P212Path({
                                          ...ref(x.id),
                                          'question_id': q.id,
                                        }),
                                        body: P212Body({'answer': text}),
                                      ),
                                      reset,
                                      max: 5000,
                                    ),
                                ],
                              ),
                            ),
                          ),
                        ),
                        _Reason(
                          'Ask a question',
                          (text, key) => sdk.p211(
                            path: P211Path(ref(x.id)),
                            key: key,
                            body: P211Body({'question': text}),
                          ),
                          reset,
                          min: 5,
                          max: 3000,
                        ),
                      ],
                    ),
                    ExpansionTile(
                      title: const Text('Evidence'),
                      children: [
                        Load(
                          () => sdk.p208(path: P208Path(ref(x.id))),
                          (d) => records(
                            (d.items ?? []).map(
                              (i) => ExpansionTile(
                                title: Text(i.label ?? 'Document'),
                                subtitle: Text(title(i.state ?? '')),
                                children: [
                                  if (i.id != null &&
                                      i.media_id != null &&
                                      [
                                        'PROVIDED',
                                        'ACCEPTED',
                                      ].contains(i.state))
                                    _Attachment(widget.gateway, ref(i.id)),
                                  if (i.id != null &&
                                      i.requested_from == 'CLIENT' &&
                                      [
                                        'REQUESTED',
                                        'UNAVAILABLE',
                                        'REJECTED',
                                      ].contains(i.state))
                                    ProfessionalUpload(
                                      widget.gateway,
                                      x.id,
                                      ref(i.id),
                                      reset,
                                      key: ValueKey(i.id),
                                    ),
                                ],
                              ),
                            ),
                          ),
                        ),
                      ],
                    ),
                    ExpansionTile(
                      title: const Text('Invoices'),
                      children: [
                        Load(
                          () => sdk.p209(path: P209Path(ref(x.id))),
                          (d) => records(
                            (d.items ?? []).map(
                              (i) => ExpansionTile(
                                title: Text(i.number ?? 'Invoice'),
                                subtitle: Text(
                                  '${value(i.total_minor, i.currency)} · ${title(i.state ?? '')}',
                                ),
                                children: [
                                  Load(
                                    () => sdk.p202(path: P202Path(ref(i.id))),
                                    (d) => records(
                                      (d.charges ?? []).map(
                                        (c) => ExpansionTile(
                                          title: Text(c.label ?? 'Charge'),
                                          subtitle: Text(
                                            '${value(c.amount_minor, c.currency)} · ${title(c.state ?? '')}',
                                          ),
                                          children: [
                                            if (c.id != null)
                                              _Charge(sdk, ref(c.id), reset),
                                          ],
                                        ),
                                      ),
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
              d.next_cursor,
            ),
          ),
          'Complaints' => Load(
            () => sdk.p188(path: P188Path(path), query: P188Query(page)),
            (p) => pages(
              (p.items ?? []).map(
                (item) => _Complaint(sdk, ref(item.id), item, reset),
              ),
              p.next_cursor,
            ),
          ),
          'Reports' => Load(
            () => sdk.p214(path: P214Path(path), query: P214Query(page)),
            (d) => pages(
              (d.items ?? []).map(
                (x) => ExpansionTile(
                  title: Text(x.title ?? 'Report'),
                  subtitle: Text(title(x.state ?? '')),
                  children: [
                    Load(() => sdk.p215(path: P215Path(ref(x.id))), report),
                  ],
                ),
              ),
              d.next_cursor,
            ),
          ),
          'Timeline' => Load(
            () => sdk.p226(path: P226Path(path)),
            (d) => records(
              (d.steps ?? []).map(
                (t) => ListTile(
                  title: Text(t.title ?? title(t.action ?? 'Update')),
                  subtitle: Text(
                    '${title(t.state ?? '')} · ${t.at == null ? '' : when(t.at!)}',
                  ),
                ),
              ),
            ),
          ),
          _ => Load(
            () => sdk.p219(path: P219Path(path), query: P219Query(page)),
            (d) => pages(
              (d.items ?? []).map(
                (x) => ExpansionTile(
                  title: Text(x.purpose ?? title(x.service ?? 'Request')),
                  subtitle: Text(title(x.state ?? '')),
                  children: [
                    Load(() => sdk.p221(path: P221Path(ref(x.id))), request),
                  ],
                ),
              ),
              d.next_cursor,
            ),
          ),
        },
      ),
    ],
  );
  Widget offer(P287Result x) {
    return _QuoteForm(x, (
      jurisdiction,
      currency,
      purpose,
      scope,
      outputs,
      confidential,
      deadline,
      key,
    ) async {
      final current = await sdk.p287(path: P287Path(ref(x.id)));
      if (!mounted) throw const GatewayError(409, 'CHANGED');
      await sdk.p220(
        path: P220Path(path),
        key: key,
        body: quoteInput(
          x,
          current,
          widget.name,
          jurisdiction,
          currency,
          purpose,
          scope,
          outputs: outputs,
          confidential: confidential,
          deadline: deadline,
        ),
      );
    }, () => reset('Requests'));
  }

  Widget request(P221Result r) {
    final active = ['OPEN', 'QUOTED'].contains(r.state);
    return Column(
      children: [
        Text(r.scope ?? ''),
        if (r.confidential == true) const Text('Confidential request'),
        _fact('Requested by', r.deadline?.split('T').first),
        for (final t in r.deliverables ?? <String>[]) Text(t),
        if (r.id != null) _Conversation(sdk, path, r.id!, key: ValueKey(r.id)),
        if (r.conflict != null)
          Load(
            () => sdk.p222(path: P222Path(ref(r.id))),
            (c) => Column(
              children: [
                Text('Conflicts · ${title(c.outcome ?? '')}'),
                Text(c.statement ?? ''),
                ...c.interests?.map((t) => _fact(title(t.code), t.detail)) ??
                    [],
                ...c.findings?.map((t) => Text(t.detail ?? '')) ?? [],
                if (active &&
                    c.outcome == 'WAIVER_REQUIRED' &&
                    c.digest != null &&
                    r.id != null) ...[
                  _ConfirmIdentity(sdk),
                  _CommandForm(
                    'Waive disclosed conflict',
                    const ['full_name'],
                    const {},
                    (v, key) async {
                      await sdk.p223(
                        key: key,
                        path: P223Path(ref(r.id)),
                        body: P223Body({
                          'digest': c.digest,
                          'name': v['full_name'],
                        }),
                      );
                    },
                    reset,
                    key: ValueKey(c.digest),
                  ),
                ],
              ],
            ),
          ),
        for (final q in r.quotes ?? <P221ResultQuotesItem>[])
          Column(
            children: [
              ListTile(
                title: Text(value(q.amount_minor, q.currency)),
                subtitle: Text(title(q.state ?? '')),
              ),
              ProfessionalQuoteTerms(q),
              if (active && q.state == 'ISSUED')
                const Text(
                  'The property principal must arrange any appointment and authorise costs separately. This quote does not engage the professional.',
                ),
              if (active && q.state == 'ISSUED')
                _Reason(
                  'Decline quote',
                  (t, key) => sdk.p213(
                    path: P213Path(ref(q.id)),
                    key: key,
                    body: P213Body({'reason': t}),
                  ),
                  reset,
                  max: 500,
                ),
            ],
          ),
        for (final m in r.messages ?? <P221ResultMessagesItem>[])
          ListTile(
            title: Text(m.body ?? ''),
            subtitle: Text(title(m.side ?? '')),
          ),
        if (active) ...[
          _Reason(
            'Send message',
            (text, key) => sdk.p224(
              path: P224Path(ref(r.id)),
              key: key,
              body: P224Body({'body': text}),
            ),
            reset,
            min: 2,
            max: 3000,
          ),
          _Reason(
            'Withdraw request',
            (text, key) => sdk.p225(
              path: P225Path(ref(r.id)),
              key: key,
              body: P225Body({'reason': text}),
            ),
            reset,
            max: 500,
          ),
        ],
      ],
    );
  }

  Widget report(P215Result r) => Column(
    children: [
      if (!verifiedCopy(r))
        const Text(
          'This revision could not be verified as current and intact.',
        ),
      Text(r.body?.summary ?? r.content ?? ''),
      Text(r.body?.methodology ?? ''),
      for (final item in r.body?.findings ?? <P215ResultBodyFindingsItem>[])
        ListTile(
          title: Text('${title(item.severity)} · ${item.title}'),
          subtitle: Text('${item.detail}\n${item.recommendation ?? ''}'),
        ),
      if (verifiedCopy(r) && r.id != null)
        for (final e in r.body?.attachments ?? <String>[])
          _Attachment(widget.gateway, ref(r.id), e),
      Text(r.body?.conclusion ?? ''),
      Text(r.body?.limitations ?? ''),
      Text(r.body?.reliance ?? ''),
      if (r.acknowledged_at != null)
        Text('Acknowledged ${when(r.acknowledged_at!)}')
      else if (verifiedCopy(r))
        NativeDecision('Acknowledge this report', (key) async {
          await sdk.p216(
            path: P216Path(ref(r.id)),
            key: key,
            body: P216Body({'manifest_digest': r.manifest_digest}),
          );
        }, reset),
      if (r.state == 'SIGNED')
        _Reason(
          'Query report',
          (text, key) => sdk.p218(
            path: P218Path(ref(r.id)),
            key: key,
            body: P218Body({'notes': text}),
          ),
          reset,
          min: 5,
          max: 3000,
        ),
    ],
  );
}

class ProfessionalQuoteTerms extends StatelessWidget {
  const ProfessionalQuoteTerms(this.q, {super.key});
  final P221ResultQuotesItem q;
  String cost(int? n) => n == null || q.currency == null
      ? 'Amount unavailable'
      : minorAmount(n, q.currency!);
  @override
  Widget build(BuildContext context) => Column(
    children: [
      _fact('Valid until', q.valid_until == null ? null : when(q.valid_until!)),
      _fact('Expenses up to', cost(q.expense_cap_minor)),
      for (final l in q.lines ?? <P221ResultQuotesItemLinesItem>[])
        _fact(l.description, cost(l.amount_minor)),
      for (final t in q.deliverables ?? <String>[]) Text(t),
      ExpansionTile(
        title: const Text('Scope, expenses and cancellation'),
        children: [
          _fact('Starts', q.starts_on?.split('T').first),
          _fact('Ends', q.ends_on?.split('T').first),
          _fact('Assumptions', q.assumptions),
          _fact('Reliance', q.reliance),
          _fact('Exclusions', q.exclusions),
          _fact('Expenses', q.expense_policy),
          _fact('Cancellation', q.cancellation_terms),
          if (q.no_show_fee_minor != null)
            _fact('Missed appointment fee', cost(q.no_show_fee_minor)),
        ],
      ),
    ],
  );
}

class _Reason extends StatefulWidget {
  const _Reason(
    this.name,
    this.send,
    this.done, {
    this.min = 1,
    this.max = 1000,
  });
  final int min, max;
  final String name;
  final Future<Object> Function(String, String) send;
  final VoidCallback done;
  @override
  State<_Reason> createState() => _ReasonState();
}

class _ReasonState extends State<_Reason> {
  String text = '';
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: Text(widget.name),
    children: [
      TextField(
        maxLength: widget.max,
        maxLines: 3,
        decoration: InputDecoration(
          labelText: 'Details',
          helperText: widget.min > 1
              ? 'At least ${widget.min} characters'
              : null,
        ),
        onChanged: (s) => text = s.trim(),
      ),
      NativeDecision(widget.name, (key) async {
        if (text.runes.length < widget.min || text.runes.length > widget.max) {
          throw const GatewayError(422, 'DETAILS_REQUIRED');
        }
        await widget.send(text, key);
      }, widget.done),
    ],
  );
}

class _QuoteForm extends StatefulWidget {
  const _QuoteForm(this.offer, this.send, this.done);
  final P287Result offer;
  final Future<void> Function(
    String,
    String,
    String,
    String,
    String,
    bool,
    DateTime?,
    String,
  )
  send;
  final VoidCallback done;
  @override
  State<_QuoteForm> createState() => _QuoteFormState();
}

class _QuoteFormState extends State<_QuoteForm> {
  late String jurisdiction = widget.offer.jurisdictions?.firstOrNull ?? '',
      currency = widget.offer.currency ?? '';
  String purpose = '', scope = '', outputs = '';
  DateTime? deadline;
  bool confidential = false;
  @override
  Widget build(BuildContext context) {
    final x = widget.offer;
    return Column(
      children: [
        Text(x.description ?? ''),
        if (x.fee_from_minor != null && x.currency != null)
          Text('From ${minorAmount(x.fee_from_minor!, x.currency!)}'),
        for (final p in x.practitioners ?? <P287ResultPractitionersItem>[])
          ListTile(
            title: Text(p.name ?? ''),
            subtitle: Text(p.issuing_body ?? ''),
          ),
        Text(x.notice ?? ''),
        if (x.accepting == true && jurisdiction.isNotEmpty) ...[
          DropdownButtonFormField<String>(
            initialValue: jurisdiction,
            decoration: const InputDecoration(labelText: 'Jurisdiction'),
            items: [
              for (final j in x.jurisdictions!)
                DropdownMenuItem(value: j, child: Text(j)),
            ],
            onChanged: (s) => jurisdiction = s!,
          ),
          TextFormField(
            initialValue: currency,
            maxLength: 3,
            decoration: const InputDecoration(labelText: 'Currency'),
            onChanged: (s) => currency = s.toUpperCase(),
          ),
          TextField(
            maxLength: 300,
            decoration: const InputDecoration(labelText: 'Purpose'),
            onChanged: (s) => purpose = s,
          ),
          TextField(
            maxLines: 3,
            maxLength: 5000,
            decoration: const InputDecoration(labelText: 'Scope of work'),
            onChanged: (s) => scope = s,
          ),
          TextField(
            maxLines: 3,
            decoration: const InputDecoration(
              labelText: 'Deliverables, one per line',
              helperText: 'Up to 30, 200 characters each.',
              helperMaxLines: 2,
            ),
            onChanged: (s) => outputs = s,
          ),
          ListTile(
            title: const Text('Requested deadline'),
            subtitle: Text(
              deadline == null
                  ? 'Optional'
                  : MaterialLocalizations.of(
                      context,
                    ).formatMediumDate(deadline!),
            ),
            onTap: () async {
              final now = DateTime.now();
              final picked = await showDatePicker(
                context: context,
                initialDate: deadline ?? now,
                firstDate: now,
                lastDate: DateTime(now.year + 100),
              );
              if (picked != null && mounted) setState(() => deadline = picked);
            },
            trailing: deadline == null
                ? const Icon(Icons.calendar_today)
                : IconButton(
                    tooltip: 'Clear deadline',
                    onPressed: () => setState(() => deadline = null),
                    icon: const Icon(Icons.close),
                  ),
          ),
          CheckboxListTile(
            value: confidential,
            title: const Text('Treat as confidential'),
            onChanged: (v) => setState(() => confidential = v ?? false),
          ),
          const Text('This requests a quote only.'),
          NativeDecision(
            'Request a quote',
            (key) => widget.send(
              jurisdiction,
              currency,
              purpose,
              scope,
              outputs,
              confidential,
              deadline,
              key,
            ),
            widget.done,
          ),
        ] else
          const Text('This service is unavailable.'),
      ],
    );
  }
}
