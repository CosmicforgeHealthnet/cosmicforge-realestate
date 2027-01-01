part of 'main.dart';

class _CursorPages<T> extends StatefulWidget {
  const _CursorPages(this.fetch, this.render, this.cursor, this.label);
  final Future<T> Function(Json page) fetch;
  final Widget Function(T data) render;
  final String? Function(T data) cursor;
  final String label;
  @override
  State<_CursorPages<T>> createState() => _CursorPagesState<T>();
}

class _CursorPagesState<T> extends State<_CursorPages<T>> {
  final pages = <String>[];
  @override
  Widget build(BuildContext context) => Load<T>(
    () =>
        widget.fetch({'limit': 20, if (pages.isNotEmpty) 'cursor': pages.last}),
    (data) {
      final next = widget.cursor(data);
      return Column(
        children: [
          widget.render(data),
          if (pages.isNotEmpty || next != null)
            Wrap(
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                TextButton(
                  onPressed: pages.isEmpty
                      ? null
                      : () => setState(() => pages.removeLast()),
                  child: Text('Newer ${widget.label}'),
                ),
                Text('Page ${pages.length + 1}'),
                TextButton(
                  onPressed: next == null
                      ? null
                      : () => setState(() => pages.add(next)),
                  child: Text('Older ${widget.label}'),
                ),
              ],
            ),
        ],
      );
    },
    key: ValueKey(pages.length),
  );
}

String handoverReason(String value) =>
    RegExp(r'^[A-Z][A-Z_]+$').hasMatch(value) ? title(value) : value;

bool sameAppointmentQuote(Json expected, Json live, Json breakdown) {
  bool same(Json other, List<String> fields) =>
      fields.every((k) => live[k] != null && live[k] == other[k]);
  const charges = [
    'total_minor',
    'currency',
    'tax_minor',
    'gross_minor',
    'interval',
    'estimated',
    'formula',
    'unit_count',
    'property_count',
  ];
  bool linesMatch(Json other) {
    final lines = live['lines'], theirs = other['lines'];
    if (lines is! List ||
        lines.isEmpty ||
        theirs is! List ||
        lines.length != theirs.length) {
      return false;
    }
    for (var i = 0; i < lines.length; i++) {
      final line = lines[i], candidate = theirs[i];
      if (line is! Json ||
          candidate is! Json ||
          line['amount_minor'] is! int ||
          line['unit_amount_minor'] is! int) {
        return false;
      }
      for (final k in [
        'kind',
        'description',
        'amount_minor',
        'unit_amount_minor',
        'quantity',
        'tier_from',
        'tier_to',
      ]) {
        if (line[k] != candidate[k]) return false;
      }
    }
    return true;
  }

  return same(expected, [
        'id',
        'state',
        'source',
        'source_party_id',
        'profile_id',
        'manager_owner_id',
        'manager_owner_type',
        'scope_digest',
        'package_version_id',
        'price_book_version_id',
        'term_months',
        'billing_start',
        ...charges,
      ]) &&
      breakdown['quote_id'] == live['id'] &&
      same(breakdown, charges) &&
      linesMatch(expected) &&
      linesMatch(breakdown);
}

// The requester has already accepted the quote. The manager's separate
// deadline is the expiry of the appointment request.
bool appointmentOpen(Json appointment, Json quote, {DateTime? clock}) =>
    appointment['state'] == 'REQUESTED' &&
    quote['state'] == 'ACCEPTED' &&
    appointment['quote_id'] == quote['id'] &&
    [
      'source',
      'source_party_id',
      'profile_id',
      'manager_owner_type',
      'manager_owner_id',
    ].every((k) => appointment[k] != null && appointment[k] == quote[k]) &&
    DateTime.tryParse(
          appointment['expires_at'] as String? ?? '',
        )?.isAfter(clock ?? DateTime.now()) ==
        true;

bool readyToSign(Json record, {Json? current, DateTime? clock}) {
  final t = record['terms'];
  if (t is! Json ||
      t['schema'] != 'pm-management-agreement-v1' ||
      record['digest'] is! String ||
      (record['digest'] as String).trim().isEmpty ||
      (record['acceptances'] as List? ?? []).any(
        (a) => a['party'] == 'MANAGER',
      )) {
    return false;
  }
  if (current == null) return record['state'] == 'PENDING_SIGNATURES';
  final expiry = DateTime.tryParse(record['expires_at'] ?? '');
  return record['state'] == 'QUOTED' &&
      current['state'] == 'ACTIVE' &&
      current['termination_effective_on'] == null &&
      record['agreement_id'] == current['id'] &&
      record['id'] == current['open_amendment_id'] &&
      record['base_version_id'] == current['current_version_id'] &&
      expiry != null &&
      expiry.isAfter(clock ?? DateTime.now());
}

Widget _fact(String name, Object? value) => value == null || value == ''
    ? const SizedBox.shrink()
    : ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text(name),
        subtitle: SelectableText(value.toString()),
      );
Widget _charges(Json p) {
  final c = p['currency'];
  return Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      _fact(
        p['estimated'] == true ? 'Estimated fees' : 'Quoted fees',
        minorAmount(p['total_minor'], c),
      ),
      Text(title(p['interval'])),
      for (final l in p['lines'] ?? [])
        _fact(
          l['description'] ?? title(l['kind']),
          "${l['quantity']} × ${minorAmount(l['unit_amount_minor'], c)} · ${minorAmount(l['amount_minor'], c)}",
        ),
      _fact('Before tax', minorAmount(p['gross_minor'], c)),
      _fact('Tax', minorAmount(p['tax_minor'], c)),
      _fact('Calculation', priceFormula(p['formula'], c)),
      _fact('Additions', (p['addons'] as List?)?.join(', ')),
    ],
  );
}

Widget _properties(List? list) => Column(
  children: [
    for (final s in list ?? [])
      _fact(
        "${title(s['property_category'])} · ${s['region_code']}",
        [s['property_id'], ...?s['unit_ids'] as List?].join(' · '),
      ),
  ],
);
Widget _terms(Json t) {
  if (t['schema'] != 'pm-management-agreement-v1') {
    return const Text(
      'These terms cannot be displayed. Request an updated copy before signing.',
    );
  }
  final s = t['service'],
      term = t['term'],
      p = t['parties'],
      a = t['amendment'];
  return Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      _fact(s['name'], s['description']),
      _fact(
        'Term',
        "${term['starts_on']} – ${term['ends_on']} · ${term['months']} months",
      ),
      _fact(title(p['source']), p['source_party_id']),
      _fact('Manager', p['manager']['owner_id']),
      if (a != null) ...[
        _fact("Changes from ${a['effective_on']}", a['reason']),
        _fact('Changes', (a['changes'] as List?)?.join(', ')),
        _fact(
          'Removed properties',
          (a['removed_property_ids'] as List?)?.join(', '),
        ),
        _fact(
          'Added properties',
          (a['added_property_ids'] as List?)?.join(', '),
        ),
        for (final k in ['credit', 'charge', 'adjustment'])
          _fact(
            title(k),
            minorAmount(
              a['proration']['${k}_minor'],
              a['proration']['currency'],
            ),
          ),
        _fact('Proration', title(a['proration']['method'])),
      ],
      _properties(t['scope']['items']),
      _charges(t['price']),
      _fact('Fees', t['fees']),
      _fact('Cancellation', t['cancellation']),
      _fact('Manager responsibilities', t['obligations']['manager']),
      _fact('Owner responsibilities', t['obligations']['owner']),
      _fact('Includes', (s['inclusions'] as List?)?.join(', ')),
      _fact('Excludes', (s['exclusions'] as List?)?.join(', ')),
      _fact('Service terms', s['terms']),
      _fact(
        'Requested permissions',
        (t['permissions']['requested_capabilities'] as List?)
            ?.map((e) => title(e))
            .join(', '),
      ),
      _fact('Granted by', t['permissions']['granted_by']),
      _fact('Renewal', title(term['renewal'])),
      _fact(
        "Termination · ${t['termination']['notice_days']} days of notice",
        t['termination']['handover'],
      ),
      _fact('Signature', t['signature']),
    ],
  );
}

class _Signature extends StatefulWidget {
  const _Signature(this.label, this.apply, this.done, {super.key});
  final String label;
  final Future<void> Function(String) apply;
  final VoidCallback done;
  @override
  State<_Signature> createState() => _SignatureState();
}

class _SignatureState extends State<_Signature> {
  bool consent = false;
  @override
  Widget build(BuildContext context) => Column(
    children: [
      CheckboxListTile(
        value: consent,
        onChanged: (value) => setState(() => consent = value == true),
        title: const Text(
          'I have read this version and agree to sign these terms.',
        ),
      ),
      if (consent) NativeDecision(widget.label, widget.apply, widget.done),
    ],
  );
}

class ContractsPanel extends StatefulWidget {
  const ContractsPanel(
    this.sdk,
    this.account,
    this.firm,
    this.refresh, {
    super.key,
  });
  final ManagerClient sdk;
  final String account;
  final String? firm;
  final VoidCallback refresh;
  @override
  State<ContractsPanel> createState() => _ContractsState();
}

class _ContractsState extends State<ContractsPanel> {
  ManagerClient get sdk => widget.sdk;
  String tab = '', id = '', amend = '';
  void show(String name, [String record = '', String change = '']) =>
      setState(() {
        tab = name;
        id = record;
        amend = change;
      });
  bool mine(String type, String owner) =>
      type == (widget.firm == null ? 'ACCOUNT' : 'FIRM') &&
      owner == (widget.firm ?? widget.account);
  Widget row(String key, String text, String note) => ListTile(
    title: Text(text),
    subtitle: Text(note),
    trailing: const Icon(Icons.chevron_right),
    onTap: () => show(tab, key),
  );
  Widget appointment() {
    final path = {'appointment_id': id};
    return Load(() => sdk.p014(path: P014Path(path)), (a) {
      if (a.id != id || !mine(a.manager_owner_type, a.manager_owner_id)) {
        return const Text('Check the appointment workspace.');
      }
      final q = a.quote;
      final pending =
          a.state == 'REQUESTED' &&
          DateTime.parse(a.expires_at).isAfter(DateTime.now());
      return Column(
        children: [
          _fact(
            title(a.source),
            "${title(a.state)} · Expires ${when(a.expires_at)}",
          ),
          if (a.reason != null) Text(a.reason!),
          if (a.state == 'REQUOTE_REQUIRED')
            const Text(
              'The owner will need a new quote before you can accept a revised appointment.',
            ),
          if (q != null)
            Load(
              () => sdk.p178(path: P178Path({'quote_id': q.id})),
              (
                live,
              ) => Load(() => sdk.p179(path: P179Path({'quote_id': q.id})), (
                b,
              ) {
                if (!sameAppointmentQuote(q.data, live.data, b.data) ||
                    !mine(live.manager_owner_type, live.manager_owner_id) ||
                    live.source != a.source) {
                  return const Text(
                    'This quote has changed. Refresh before deciding.',
                  );
                }
                return Column(
                  children: [
                    _fact('Quote', title(live.state)),
                    _fact(
                      'Scope',
                      "${live.property_count} properties · ${live.unit_count} units · ${live.term_months} months",
                    ),
                    _properties(live.data['scope']),
                    _charges(live.data),
                    if (appointmentOpen(a.data, live.data))
                      NativeDecision('Accept quoted appointment', (key) async {
                        await sdk.p015(
                          key: key,
                          path: P015Path(path),
                          body: P015Body({'version': a.version}),
                        );
                      }, widget.refresh),
                  ],
                );
              }),
            ),
          if (pending) ...[
            _Reason(
              'Decline appointment',
              (reason, key) => sdk.p016(
                key: key,
                path: P016Path(path),
                body: P016Body({'version': a.version, 'reason': reason}),
              ),
              widget.refresh,
            ),
            _Reason(
              'Request a scope change',
              (reason, key) => sdk.p017(
                key: key,
                path: P017Path(path),
                body: P017Body({'version': a.version, 'reason': reason}),
              ),
              widget.refresh,
            ),
          ],
          if (a.agreement_id != null)
            OutlinedButton(
              onPressed: () => show('Agreements', a.agreement_id!),
              child: const Text('Review agreement'),
            ),
          const Text(
            'Signing does not grant property access. Wait for the source to confirm authority.',
          ),
        ],
      );
    });
  }

  Widget agreement() {
    final path = {'agreement_id': id};
    return Load(() => sdk.p003(path: P003Path(path)), (g) {
      if (g.id != id || g.firm_id != widget.firm) {
        return const Text('Switch to the correct workspace.');
      }
      if (amend.isNotEmpty) {
        final route = {...path, 'amendment_id': amend};
        return Load(() => sdk.p007(path: P007Path(route)), (a) {
          if (a.id != amend || a.agreement_id != id) {
            return const Text('Check the amendment reference.');
          }
          return Column(
            children: [
              _fact(
                'Amendment ${a.number}',
                "${title(a.state)} · Expires ${when(a.expires_at)}",
              ),
              _terms(a.terms.data),
              _fact('Version reference', a.digest),
              if (readyToSign(a.data, current: g.data)) ...[
                _Signature(
                  'Sign amendment',
                  (key) async {
                    await sdk.p008(
                      path: P008Path(route),
                      key: key,
                      body: P008Body({'digest': a.digest}),
                    );
                  },
                  widget.refresh,
                  key: ValueKey(a.digest),
                ),
                _Reason(
                  'Reject amendment',
                  (reason, key) => sdk.p009(
                    path: P009Path(route),
                    key: key,
                    body: P009Body({'reason': reason}),
                  ),
                  widget.refresh,
                ),
              ],
            ],
          );
        });
      }
      return Column(
        children: [
          _fact('Version ${g.version_number}', title(g.state)),
          _fact('Termination effective', g.termination_effective_on),
          _terms(g.terms.data),
          _fact('Version reference', g.digest),
          for (final a in g.acceptances ?? [])
            _fact('${title(a.party)} accepted', when(a.accepted_at)),
          if (readyToSign(g.data))
            _Signature(
              'Sign agreement',
              (key) async {
                await sdk.p004(
                  path: P004Path(path),
                  key: key,
                  body: P004Body({'digest': g.digest}),
                );
              },
              widget.refresh,
              key: ValueKey(g.digest),
            ),
          ExpansionTile(
            title: const Text('Version history'),
            children: [
              Load(
                () => sdk.p011(path: P011Path(path)),
                (list) => records(
                  list.items.map(
                    (v) => ExpansionTile(
                      title: Text(
                        "Version ${v.number} · ${title(v.status)} · ${when(v.created_at)}",
                      ),
                      children: [
                        _terms(v.terms.data),
                        _fact('Version reference', v.digest),
                      ],
                    ),
                  ),
                ),
              ),
            ],
          ),
          ExpansionTile(
            title: const Text('Amendments'),
            children: [
              Load(
                () => sdk.p006(path: P006Path(path)),
                (list) => records(
                  list.items.map(
                    (v) => ListTile(
                      title: Text(v.reason),
                      subtitle: Text("${v.effective_on} · ${title(v.state)}"),
                      onTap: () => show(tab, id, v.id),
                    ),
                  ),
                ),
              ),
            ],
          ),
          if (g.state == 'ACTIVE' &&
              g.termination_effective_on == null &&
              g.open_amendment_id == null) ...[
            const Text(
              'A new quote uses the latest published price. Review the calculation and any credit before signing. Both parties must accept the same version.',
            ),
            _CommandForm(
              'Request updated pricing with the same term',
              const ['effective_date_yyyy_mm_dd', 'reason'],
              const {},
              (v, key) async {
                final day = DateFormat(
                  'yyyy-MM-dd',
                ).parseStrict(v['effective_date_yyyy_mm_dd']);
                await sdk.p005(
                  path: P005Path(path),
                  key: key,
                  body: P005Body({
                    'reason': v['reason'],
                    'effective_on': DateFormat('yyyy-MM-dd').format(day),
                  }),
                );
              },
              widget.refresh,
            ),
            _CommandForm(
              'Propose a new term',
              const ['total_months', 'effective_date_yyyy_mm_dd', 'reason'],
              const {},
              (v, key) async {
                final months = int.tryParse(v['total_months']);
                if (months == null || months < 1 || months > 120) {
                  throw const GatewayError(400, 'INVALID_TERM');
                }
                final day = DateFormat(
                  'yyyy-MM-dd',
                ).parseStrict(v['effective_date_yyyy_mm_dd']);
                await sdk.p005(
                  path: P005Path(path),
                  key: key,
                  body: P005Body({
                    'reason': v['reason'],
                    'term_months': months,
                    'effective_on': DateFormat('yyyy-MM-dd').format(day),
                  }),
                );
              },
              widget.refresh,
            ),
          ],
          if (['ACTIVE', 'SUSPENDED'].contains(g.state) &&
              g.termination_effective_on == null)
            _Reason(
              'Give termination notice',
              (reason, key) => sdk.p010(
                path: P010Path(path),
                key: key,
                body: P010Body({'reason': reason}),
              ),
              widget.refresh,
            ),
        ],
      );
    });
  }

  Widget handover() {
    final path = {'case_id': id};
    return Load(() => sdk.p109(path: P109Path(path)), (h) {
      if (h.id != id) return const Text('Check the handover reference.');
      return Column(
        children: [
          _fact(
            handoverReason(h.reason),
            '${title(h.state)} · Due ${when(h.due_at)}',
          ),
          if (h.residual_until != null)
            _fact(
              DateTime.parse(h.residual_until!).isAfter(DateTime.now())
                  ? 'Limited work until'
                  : 'Limited work expired',
              when(h.residual_until!),
            ),
          for (final item in h.items) ...[
            _fact(
              title(item.kind),
              '${item.description} · ${title(item.state)}',
            ),
            if (h.state == 'OPEN' && item.state == 'PENDING')
              _CommandForm(
                'Resolve ${title(item.kind)}',
                const ['note'],
                const {
                  'state': ['DONE', 'NOT_APPLICABLE'],
                },
                (v, key) async {
                  await sdk.p111(
                    path: P111Path(path),
                    key: key,
                    body: P111Body({...v, 'item': item.kind}),
                  );
                },
                widget.refresh,
                key: ValueKey(item.kind),
              ),
          ],
          if (h.state == 'OPEN') ...[
            _CommandForm(
              'Allow limited handover work',
              const ['local_end_yyyy_mm_dd_hh_mm', 'reason'],
              const {},
              (v, key) async {
                final until = DateFormat(
                  'yyyy-MM-dd HH:mm',
                ).parseStrict(v['local_end_yyyy_mm_dd_hh_mm']);
                if (!until.isAfter(DateTime.now())) {
                  throw const GatewayError(400, 'INVALID_DATE');
                }
                await sdk.p112(
                  path: P112Path(path),
                  key: key,
                  body: P112Body({
                    'until': until.toUtc().toIso8601String(),
                    'version': h.version,
                    'reason': v['reason'],
                  }),
                );
              },
              widget.refresh,
            ),
            if (h.items.length == 4 &&
                h.items.every((i) => i.state != 'PENDING'))
              NativeDecision('Complete handover', (key) async {
                await sdk.p110(path: P110Path(path), key: key);
              }, widget.refresh),
          ],
          for (final e in h.events ?? [])
            _fact(title(e.kind), "${when(e.created_at)} · ${e.note ?? ''}"),
        ],
      );
    });
  }

  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Appointments and agreements'),
    children: [
      Wrap(
        spacing: 6,
        children: [
          for (final name in ['Appointments', 'Agreements', 'Handovers'])
            ChoiceChip(
              label: Text(name),
              selected: tab == name,
              onSelected: (_) => show(name),
            ),
        ],
      ),
      if (id.isNotEmpty)
        OutlinedButton(
          onPressed: () => show(tab, amend.isEmpty ? '' : id),
          child: Text(amend.isEmpty ? 'Return to list' : 'Return to agreement'),
        ),
      KeyedSubtree(
        key: ValueKey('$tab.$id.$amend'),
        child: switch (tab) {
          'Appointments' =>
            id.isNotEmpty
                ? appointment()
                : _CursorPages<P013Result>(
                    (page) => sdk.p013(
                      query: P013Query({
                        ...page,
                        'manager_owner_id': widget.firm ?? widget.account,
                      }),
                    ),
                    (p) => records(
                      p.items
                          .where(
                            (a) =>
                                mine(a.manager_owner_type, a.manager_owner_id),
                          )
                          .map(
                            (a) => row(
                              a.id,
                              '${title(a.source)} · ${title(a.state)}',
                              'Expires ${when(a.expires_at)}',
                            ),
                          ),
                    ),
                    (data) => data.next_cursor,
                    'requests',
                  ),
          'Agreements' =>
            id.isNotEmpty
                ? agreement()
                : _CursorPages<P002Result>(
                    (page) => sdk.p002(
                      query: P002Query({
                        ...page,
                        'manager_owner_id': widget.firm ?? widget.account,
                      }),
                    ),
                    (p) => records(
                      p.items
                          .where((g) => g.firm_id == widget.firm)
                          .map(
                            (g) => row(
                              g.id,
                              '${title(g.source)} · ${title(g.state)}',
                              '${g.starts_on} – ${g.ends_on}',
                            ),
                          ),
                    ),
                    (data) => data.next_cursor,
                    'agreements',
                  ),
          'Handovers' =>
            id.isNotEmpty
                ? handover()
                : Column(
                    children: [
                      const Text('Across all authorised workspaces'),
                      Load(
                        () => sdk.p108(),
                        (p) => records(
                          p.items.map(
                            (h) => row(
                              h.id,
                              handoverReason(h.reason),
                              '${title(h.state)} · Due ${when(h.due_at)}',
                            ),
                          ),
                        ),
                      ),
                    ],
                  ),
          _ => const SizedBox.shrink(),
        },
      ),
    ],
  );
}
