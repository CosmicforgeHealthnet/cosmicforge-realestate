part of 'owner_operations.dart';

typedef _OfferAction =
    Future<void> Function(OfferCommand, RentalOffer?, Map<String, dynamic>);

Widget _choice(
  String label,
  List<String> items,
  String? value,
  ValueChanged<String> change, {
  String Function(String)? title,
}) {
  return Padding(
    padding: const EdgeInsets.symmetric(vertical: 8),
    child: DropdownButtonFormField<String>(
      initialValue: value,
      isExpanded: true,
      decoration: InputDecoration(labelText: label),
      items: [
        for (final v in items)
          DropdownMenuItem(
            value: v,
            child: Text(title?.call(v) ?? displayWords(v)),
          ),
      ],
      onChanged: (v) {
        if (v != null) change(v);
      },
    ),
  );
}

List<String> _conditions(String raw) =>
    raw.split('\n').map((v) => v.trim()).where((v) => v.isNotEmpty).toList();
String _moment(BuildContext context, DateTime t) =>
    '${MaterialLocalizations.of(context).formatMediumDate(t)} · ${TimeOfDay.fromDateTime(t).format(context)}';

class _RentalControls extends StatefulWidget {
  const _RentalControls({
    super.key,
    required this.row,
    required this.review,
    required this.offer,
    required this.save,
  });
  final RentalApplication row;
  final Future<void> Function(ReviewCommand, Map<String, dynamic>) review;
  final _OfferAction offer;
  final Future<void> Function(ApplicantGrant) save;
  @override
  State<_RentalControls> createState() => _RentalState();
}

class _RentalState extends State<_RentalControls> {
  RentalApplication get row => widget.row;
  String? decision, document, criterion, result, source, problem;
  String applicant = 'ALL',
      days = '7',
      purpose = '',
      note = '',
      conditions = '',
      finding = '';
  final reasons = <String>{};
  bool confirmed = false;
  Future<void> submit(
    ReviewCommand action,
    Map<String, dynamic> input,
    String message,
  ) async {
    setState(() => problem = row.allows(action, input) ? null : message);
    if (problem == null) await widget.review(action, input);
  }

  @override
  Widget build(BuildContext context) {
    final header = Theme.of(context).textTheme.titleMedium;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text('Received ${_moment(context, row.created)}'),
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          title: Text('Listing ${row.listing.substring(0, 8)}'),
          subtitle: const Text('Show references'),
          children: [
            SelectableText(
              'Property ${row.propertyId}\nListing ${row.listing}',
            ),
          ],
        ),
        if (row.expires case final expires?)
          Text('Expires ${_moment(context, expires)}'),
        if (row.desired.isNotEmpty) Text('Move-in · ${row.desired}'),
        if (row.months != null) Text('Term · ${row.months} months'),
        if (row.occupants != null) Text('Occupants · ${row.occupants}'),
        if (row.pets != null) Text(row.pets! ? 'With pets' : 'No pets'),
        for (final p in row.applicants)
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: Text(p.name),
            subtitle: Text(displayWords(p.role)),
            children: [
              if (p.relationship.isNotEmpty) Text(p.relationship),
              if (p.employment.isNotEmpty) Text(displayWords(p.employment)),
              Text(
                p.linked
                    ? 'Identity review linked'
                    : 'No identity review linked',
              ),
              if (p.income case final value?)
                Text(
                  'Declared monthly income · ${formatAmount(p.currency, value)}',
                ),
            ],
          ),
        if (row.allows(ReviewCommand.review, {}))
          FilledButton(
            onPressed: () => widget.review(ReviewCommand.review, {}),
            child: Text(
              row.status == 'APPEAL' ? 'Review appeal' : 'Start review',
            ),
          ),
        const SizedBox(height: 16),
        Text('Supporting documents', style: header),
        if (row.grants.isEmpty) const Text('No evidence requested.'),
        for (final g in row.grants) ...[
          Text('${displayWords(g.type)} · ${displayWords(g.status)}'),
          Text(
            row.applicants
                    .where((p) => p.id == g.participant)
                    .firstOrNull
                    ?.name ??
                'All applicants',
          ),
          if (g.note.isNotEmpty) Text(g.note),
          if (g.due case final due?) Text('Due ${_moment(context, due)}'),
          if (g.expires case final end?)
            Text('Access expires ${_moment(context, end)}'),
          if (g.available) ...[
            Text(
              'Access is logged · ${g.accessCount} prior requests. Use private storage for this review only.',
            ),
            OutlinedButton(
              onPressed: () => widget.save(g),
              child: const Text('Save evidence to device'),
            ),
          ],
        ],
        if (row.moves.contains('INFO_REQUESTED'))
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: const Text('Request evidence'),
            children: [
              _choice(
                'Request from',
                ['ALL', ...row.applicants.map((a) => a.id)],
                applicant,
                (v) => setState(() => applicant = v),
                title: (v) => v == 'ALL'
                    ? 'All applicants'
                    : row.applicants.firstWhere((a) => a.id == v).name,
              ),
              _choice(
                'Document',
                RentalApplication.documents,
                document,
                (v) => setState(() => document = v),
              ),
              TextFormField(
                decoration: const InputDecoration(
                  labelText: 'What do you need to verify?',
                ),
                maxLength: 1000,
                onChanged: (v) => purpose = v.trim(),
              ),
              TextFormField(
                decoration: const InputDecoration(labelText: 'Days to respond'),
                initialValue: days,
                keyboardType: TextInputType.number,
                onChanged: (v) => days = v,
              ),
              FilledButton(
                onPressed: () {
                  if (purpose.isEmpty) {
                    setState(
                      () => problem = 'Explain why the document is needed.',
                    );
                    return;
                  }
                  submit(
                    ReviewCommand.evidence,
                    {
                      'items': [
                        {
                          'evidence_type': document,
                          'note': purpose,
                          'due_in_days': int.tryParse(days),
                          if (applicant != 'ALL') 'participant_id': applicant,
                        },
                      ],
                    },
                    'Choose evidence and allow 1 to 30 days.',
                  );
                },
                child: const Text('Send evidence request'),
              ),
            ],
          ),
        if (row.policyVersion != null) ...[
          const Divider(),
          Text('Screening · policy ${row.policyVersion}', style: header),
          const Text(
            'Automated flags are advisory. Review each criterion independently.',
          ),
          for (final entry in row.criteria.entries)
            Text('${displayWords(entry.key)} · ${entry.value}'),
          for (final f in row.findings)
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(
                '${displayWords(f.criterion)} · ${displayWords(f.outcome)}',
              ),
              subtitle: Text(
                '${displayWords(f.source)} · ${_moment(context, f.at)}\n${f.note}',
              ),
            ),
          if (row.choices.isNotEmpty && row.criteria.isNotEmpty)
            ExpansionTile(
              title: const Text('Record assessment'),
              tilePadding: EdgeInsets.zero,
              children: [
                _choice(
                  'Criterion',
                  row.criteria.keys.toList(),
                  criterion,
                  (v) => setState(() => criterion = v),
                ),
                _choice(
                  'Finding',
                  ['MET', 'NOT_MET', 'UNKNOWN', 'WAIVED'],
                  result,
                  (v) => setState(() => result = v),
                ),
                _choice(
                  'Basis',
                  ['APPLICANT_DECLARED', 'EVIDENCE_REVIEWED', 'OWNER_ASSESSED'],
                  source,
                  (v) => setState(() => source = v),
                ),
                TextFormField(
                  decoration: const InputDecoration(
                    labelText: 'Assessment note',
                  ),
                  maxLength: 500,
                  onChanged: (v) => finding = v.trim(),
                ),
                FilledButton(
                  onPressed: () => submit(
                    ReviewCommand.screening,
                    {
                      'results': [
                        {
                          'criterion': criterion,
                          'outcome': result,
                          'source': source,
                          if (finding.isNotEmpty) 'note': finding,
                        },
                      ],
                    },
                    'Choose a criterion, finding and basis.',
                  ),
                  child: const Text('Save assessment'),
                ),
              ],
            ),
        ],
        if (row.history.isNotEmpty) ...[
          const Divider(),
          Text('Decision history', style: header),
          for (final d in row.history)
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(
                '${displayWords(d.decision)} · ${_moment(context, d.at)}',
              ),
              subtitle: Text(
                [
                  if (d.human) 'Appeal review',
                  'Policy ${d.policy}',
                  ...d.reasons.map(displayWords),
                  ...d.conditions,
                  d.note,
                ].join('\n'),
              ),
            ),
        ],
        if (row.choices.isNotEmpty) ...[
          _choice(
            'Your decision',
            row.choices,
            decision,
            (v) => setState(() {
              decision = v;
              confirmed = false;
              reasons.clear();
              conditions = '';
            }),
          ),
          if (decision != null) ...[
            if (decision == 'DECLINED')
              for (final v in RentalApplication.reasons)
                CheckboxListTile(
                  contentPadding: EdgeInsets.zero,
                  value: reasons.contains(v),
                  title: Text(displayWords(v)),
                  onChanged: (checked) => setState(() {
                    confirmed = false;
                    checked == true ? reasons.add(v) : reasons.remove(v);
                  }),
                ),
            if (decision == 'CONDITIONAL')
              TextFormField(
                key: const ValueKey('conditions'),
                decoration: const InputDecoration(
                  labelText: 'Conditions · one per line',
                ),
                maxLines: 4,
                onChanged: (v) => setState(() {
                  confirmed = false;
                  conditions = v;
                }),
              ),
            TextFormField(
              key: const ValueKey('decision-note'),
              decoration: const InputDecoration(labelText: 'Decision note'),
              maxLength: 2000,
              onChanged: (v) => setState(() {
                confirmed = false;
                note = v.trim();
              }),
            ),
            CheckboxListTile(
              value: confirmed,
              contentPadding: EdgeInsets.zero,
              title: Text(
                'I reviewed the application and confirm my decision for ${row.title}.',
              ),
              onChanged: (v) => setState(() => confirmed = v == true),
            ),
            FilledButton(
              onPressed: confirmed
                  ? () => submit(
                      ReviewCommand.decision,
                      {
                        'decision': decision,
                        if (note.isNotEmpty) 'note': note,
                        if (decision == 'DECLINED')
                          'reason_codes': reasons.toList(),
                        if (decision == 'CONDITIONAL')
                          'conditions': _conditions(conditions),
                      },
                      decision == 'DECLINED'
                          ? 'Choose 1 to 5 reasons. Other lawful reasons need at least ten characters of explanation.'
                          : 'Enter 1 to 10 conditions of at most 500 characters each.',
                    )
                  : null,
              child: const Text('Record decision'),
            ),
          ],
        ],
        if (problem != null)
          Semantics(
            liveRegion: true,
            child: Text(
              problem!,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            ),
          ),
        for (final offer in row.offers)
          _RentalTerms(
            key: ValueKey('${offer.id}/${offer.version}/${offer.status}'),
            row: row,
            offer: offer,
            send: widget.offer,
          ),
        if (row.mayDraft)
          _RentalTerms(
            key: const ValueKey('new-offer'),
            row: row,
            send: widget.offer,
          ),
      ],
    );
  }
}

class _RentalTerms extends StatefulWidget {
  const _RentalTerms({
    super.key,
    required this.row,
    required this.send,
    this.offer,
  });
  final RentalApplication row;
  final RentalOffer? offer;
  final _OfferAction send;
  @override
  State<_RentalTerms> createState() => _TermsState();
}

class _TermsState extends State<_RentalTerms> {
  RentalOffer? get offer => widget.offer;
  late String start = offer?.start ?? widget.row.desired;
  late String months =
      offer?.months.toString() ?? widget.row.months?.toString() ?? '';
  late String conditions =
      (offer?.conditions ??
              widget.row.history
                  .where((v) => v.decision == 'CONDITIONAL')
                  .firstOrNull
                  ?.conditions ??
              [])
          .join('\n');
  String days = '', note = '';
  bool confirmed = false, dirty = false;
  String? error, reason;
  void change() {
    setState(() {
      confirmed = false;
      dirty = true;
    });
  }

  void save() {
    final count = int.tryParse(months),
        valid = int.tryParse(days),
        lines = _conditions(conditions);
    if (DateTime.tryParse(start) == null ||
        count == null ||
        count < 1 ||
        count > 600 ||
        days.isNotEmpty && (valid == null || valid < 1 || valid > 30) ||
        lines.length > 10 ||
        lines.any((v) => v.length > 500)) {
      setState(
        () => error =
            'Check the lease start, term (1–600 months), validity (1–30 days) and conditions (up to 10, each up to 500 characters).',
      );
      return;
    }
    setState(() => error = null);
    widget.send(offer == null ? OfferCommand.draft : OfferCommand.edit, offer, {
      'term_months': count,
      'start_date': start,
      'conditions': lines,
      'expires_in_days': ?valid,
    });
  }

  Future<void> calendar() async {
    final now = DateTime.now(), selected = DateTime.tryParse(start);
    final initial = selected != null && selected.isAfter(now) ? selected : now;
    final day = await showDatePicker(
      context: context,
      initialDate: initial,
      firstDate: now,
      lastDate: DateTime(initial.year + 100),
    );
    if (!mounted || day == null) return;
    start = day.toIso8601String().substring(0, 10);
    change();
  }

  @override
  Widget build(BuildContext context) {
    final o = offer;
    final terms = [
      OutlinedButton.icon(
        onPressed: calendar,
        icon: const Icon(Icons.calendar_today_outlined),
        label: Text(
          start.isEmpty ? 'Choose lease start' : 'Lease start · $start',
        ),
      ),
      TextFormField(
        key: const ValueKey('months'),
        initialValue: months,
        decoration: const InputDecoration(labelText: 'Lease months'),
        keyboardType: TextInputType.number,
        onChanged: (v) {
          months = v;
          change();
        },
      ),
      TextFormField(
        key: const ValueKey('valid'),
        decoration: InputDecoration(
          labelText: 'Offer validity in days',
          hintText: o == null ? 'Policy default' : 'Keep current expiry',
        ),
        keyboardType: TextInputType.number,
        onChanged: (v) {
          days = v;
          change();
        },
      ),
      TextFormField(
        key: const ValueKey('conditions'),
        initialValue: conditions,
        maxLines: 4,
        decoration: const InputDecoration(
          labelText: 'Conditions · one per line',
        ),
        onChanged: (v) {
          conditions = v;
          change();
        },
      ),
      const Text('Save to review the recalculated price before sending.'),
      if (error != null)
        Semantics(
          liveRegion: true,
          child: Text(
            error!,
            style: TextStyle(color: Theme.of(context).colorScheme.error),
          ),
        ),
      FilledButton(
        onPressed: save,
        child: Text(o == null ? 'Draft rental offer' : 'Save and reprice'),
      ),
    ];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const Divider(height: 32),
        Text(
          o == null ? 'New rental offer' : 'Offer · ${displayWords(o.status)}',
          style: Theme.of(context).textTheme.titleLarge,
        ),
        if (o == null)
          ...terms
        else ...[
          Text('${o.start} · ${o.months} months'),
          Text('Expires ${_moment(context, o.expires)}'),
          OutlinedButton(
            onPressed: () => widget.send(OfferCommand.check, o, {}),
            child: const Text('Check offer status'),
          ),
          ..._priceBreakdown(context, o.cost, offer: true),
          for (final text in o.conditions) Text(text),
          if (o.status == 'DRAFT') ...[
            ExpansionTile(
              title: const Text('Edit offer'),
              tilePadding: EdgeInsets.zero,
              maintainState: true,
              children: terms,
            ),
            if (dirty)
              const Text('Save the changes before sending.')
            else ...[
              CheckboxListTile(
                contentPadding: EdgeInsets.zero,
                value: confirmed,
                title: Text('I confirm these terms for ${widget.row.title}.'),
                onChanged: (v) => setState(() => confirmed = v == true),
              ),
              FilledButton(
                onPressed: confirmed
                    ? () => widget.send(OfferCommand.send, o, {})
                    : null,
                child: const Text('Send rental offer'),
              ),
            ],
          ],
          if (o.status == 'DRAFT' || o.status == 'SENT')
            ExpansionTile(
              title: const Text('Withdraw offer'),
              tilePadding: EdgeInsets.zero,
              children: [
                _choice(
                  'Reason',
                  [
                    'TERMS_CHANGED',
                    'PROPERTY_NO_LONGER_AVAILABLE',
                    'ISSUED_IN_ERROR',
                    'OTHER',
                  ],
                  reason,
                  (v) => setState(() => reason = v),
                ),
                TextFormField(
                  maxLength: 1000,
                  decoration: const InputDecoration(
                    labelText: 'Withdrawal note',
                  ),
                  onChanged: (v) => note = v.trim(),
                ),
                OutlinedButton(
                  onPressed: reason == null
                      ? null
                      : () => widget.send(OfferCommand.withdraw, o, {
                          'reason_code': reason,
                          if (note.isNotEmpty) 'note': note,
                        }),
                  child: const Text('Confirm withdrawal'),
                ),
              ],
            ),
        ],
      ],
    );
  }
}
