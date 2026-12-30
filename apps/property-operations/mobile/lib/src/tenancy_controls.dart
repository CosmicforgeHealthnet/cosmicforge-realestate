part of 'owner_operations.dart';

typedef _RunLease = Future<T?> Function<T>(Future<T> Function(Session));
Future<bool> _confirmLease(
  BuildContext context,
  String title,
  String message,
) async =>
    await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(title),
        content: SingleChildScrollView(child: Text(message)),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Go back'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: Text(title),
          ),
        ],
      ),
    ) ??
    false;

class _TenancyControls extends StatefulWidget implements _DocumentHost {
  const _TenancyControls({
    super.key,
    required this.lease,
    required this.api,
    required this.run,
    required this.picking,
    required this.cancel,
    required this.updated,
    required this.keyFor,
  });
  final OwnerTenancy lease;
  @override
  final Gateway api;
  @override
  final _RunLease run;
  @override
  final ValueChanged<bool> picking;
  @override
  final ValueChanged<VoidCallback?> cancel;
  final ValueChanged<OwnerTenancy> updated;
  final String Function(Object) keyFor;
  @override
  State<_TenancyControls> createState() => _TenancyState();
}

class _TenancyState extends State<_TenancyControls> {
  OwnerTenancy get lease => widget.lease;
  LeasePanel? panel;
  Object? data;
  int generation = 0;
  String? error, ack, proof, correction;
  bool attaching = false;
  final fields = <String, String>{};
  String value(String k) => fields[k] ?? '';
  String? optional(String k) => value(k).isEmpty ? null : value(k);
  Widget field(String k, String label, {bool numeric = false, int max = 120}) =>
      Padding(
        padding: const EdgeInsets.only(bottom: 12),
        child: TextFormField(
          key: ValueKey('$generation/$k'),
          initialValue: fields[k],
          maxLength: max,
          keyboardType: numeric
              ? const TextInputType.numberWithOptions(decimal: true)
              : TextInputType.text,
          onChanged: (v) => fields[k] = v.trim(),
          decoration: InputDecoration(labelText: label),
        ),
      );
  Widget choice(String k, String label, List<String> items) {
    fields.putIfAbsent(k, () => items.first);
    return _Choice(
      label: label,
      choices: items,
      value: value(k),
      onChanged: (v) => setState(() => fields[k] = v),
    );
  }

  void invalid(String message) => setState(() => error = message);
  void clear() {
    generation++;
    data = null;
    error = ack = proof = correction = null;
    fields.clear();
    attaching = false;
  }

  Future<void> select(LeasePanel next, {OwnerTenancy? updated}) async {
    final row = updated ?? lease;
    setState(() {
      clear();
      panel = next;
    });
    if (next == LeasePanel.moveOut &&
        !['MOVE_OUT_PENDING', 'ENDED'].contains(row.status)) {
      return;
    }
    final result = await widget.run(
      (s) => widget.api.tenancySection(s, row, next),
    );
    if (!mounted || next != panel) return;
    setState(() => data = result);
  }

  Future<void> save(
    LeaseTask task,
    _LeaseInput body,
    String title,
    String summary, {
    String? target,
  }) async {
    final row = lease;
    if (!await _confirmLease(context, title, '${row.title}\n$summary') ||
        !mounted ||
        row != lease) {
      return;
    }
    final changed = await widget.run(
      (s) => widget.api.updateTenancy(
        s,
        row,
        task,
        body,
        widget.keyFor([row.id, task.name, target, body]),
        target: target,
      ),
    );
    if (!mounted || changed == null) return;
    widget.updated(changed);
    if (panel case final current?) {
      await select(current, updated: changed);
    } else {
      setState(clear);
    }
  }

  List<Widget> access(List<AccessRecord> items) => [
    if (items.isEmpty) const Text('No access items recorded.'),
    for (final item in items)
      ExpansionTile(
        key: ValueKey('${item.id}/${item.returned}'),
        title: Text(item.label),
        subtitle: Text(
          '${displayWords(item.type)} · Issued ${item.count} on ${item.issued.split("T").first}',
        ),
        children: [
          if (item.notes.isNotEmpty) Text(item.notes),
          if (item.returned != null)
            Text('Returned ${item.returned} of ${item.count}')
          else ...[
            field(item.id, 'Number returned', numeric: true, max: 3),
            field('notes/${item.id}', 'Return notes', max: 500),
            FilledButton(
              onPressed: () {
                final n = int.tryParse(value(item.id));
                if (n == null || n < 0 || n > item.count) {
                  return invalid(
                    'Enter a return quantity between 0 and ${item.count}.',
                  );
                }
                save(
                  LeaseTask.returnItem,
                  {
                    'returned_quantity': n,
                    'notes': ?optional('notes/${item.id}'),
                  },
                  'Save return',
                  'Close this handover with $n of ${item.count} returned · ${item.label}',
                  target: item.id,
                );
              },
              child: const Text('Record return'),
            ),
          ],
        ],
      ),
    if (lease.status != 'ENDED') ...[
      const Text(
        'Issue an access item. Never enter access codes or credentials.',
      ),
      choice('type', 'Access type', [
        'KEY',
        'CARD',
        'FOB',
        'REMOTE',
        'LOCKBOX',
        'SMART_ACCESS',
        'OTHER',
      ]),
      field('label', 'Item label'),
      field('quantity', 'Quantity issued', numeric: true, max: 3),
      field('grant', 'Smart access grant reference (optional)'),
      field('notes', 'Handover notes', max: 500),
      FilledButton(
        onPressed: () {
          final n = int.tryParse(value('quantity'));
          final grant = optional('grant');
          if (n == null || n < 1 || n > 100 || value('label').isEmpty) {
            return invalid('Enter a label and a quantity from 1 to 100.');
          }
          if (grant != null && !uuidV7.hasMatch(grant)) {
            return invalid('Check the smart access grant reference.');
          }
          save(
            LeaseTask.issue,
            {
              'item_type': value('type'),
              'label': value('label'),
              'quantity': n,
              'access_grant_ref': ?grant,
              'notes': ?optional('notes'),
            },
            'Record handover',
            'Issue $n × ${value("label")}',
          );
        },
        child: const Text('Record handover'),
      ),
    ],
  ];
  List<Widget> inspection(InspectionRecord row) {
    final out = panel == LeasePanel.departure;
    final offline = lease.customer == null && row.status == 'OPEN';
    final writable = out
        ? lease.status == 'MOVE_OUT_PENDING'
        : !['MOVE_OUT_PENDING', 'ENDED'].contains(lease.status);
    return [
      Text(
        'Inspection · ${displayWords(row.status)}',
        style: Theme.of(context).textTheme.titleMedium,
      ),
      for (final entry in row.items)
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text('${entry.room} · ${entry.item}'),
          subtitle: Text(
            [
              displayWords(entry.condition),
              displayWords(entry.party),
              if (entry.notes.isNotEmpty) entry.notes,
              if (entry.addendum) 'Addendum',
              if (entry.correction) 'Correction',
              if (entry.evidence > 0) 'Evidence attached',
            ].join(' · '),
          ),
          selected: correction == entry.id,
          trailing: writable && ['OPEN', 'ACKNOWLEDGED'].contains(row.status)
              ? TextButton(
                  onPressed: () => setState(
                    () => correction = correction == entry.id ? null : entry.id,
                  ),
                  child: Text(correction == entry.id ? 'Undo' : 'Correct'),
                )
              : null,
        ),
      if (writable && ['OPEN', 'ACKNOWLEDGED'].contains(row.status)) ...[
        Text(
          correction != null
              ? 'Correct selected item'
              : row.status == 'OPEN'
              ? 'Record condition'
              : 'Append a condition addendum',
        ),
        field('room', 'Room or area', max: 80),
        field('item', 'Inspected item'),
        choice('condition', 'Condition', [
          'SELECT_CONDITION',
          'EXCELLENT',
          'GOOD',
          'FAIR',
          'POOR',
          'DAMAGED',
          'MISSING',
          'NOT_PRESENT',
        ]),
        field('detail', 'Inspection notes', max: 1000),
        _AgreementFile(
          parent: widget,
          label: 'Condition evidence',
          ready: (v) => setState(() {
            attaching = true;
            proof = v;
          }),
        ),
        if (attaching && proof == null)
          TextButton(
            onPressed: () => setState(() => attaching = false),
            child: const Text('Continue without attachment'),
          ),
        FilledButton(
          onPressed: attaching && proof == null
              ? null
              : () {
                  if (value('room').isEmpty ||
                      value('item').isEmpty ||
                      value('condition') == 'SELECT_CONDITION') {
                    return invalid('Enter a room, item and condition.');
                  }
                  save(
                    out ? LeaseTask.departureItem : LeaseTask.arrivalItem,
                    {
                      'items': [
                        {
                          'room': value('room'),
                          'item': value('item'),
                          'condition': value('condition'),
                          'notes': ?optional('detail'),
                          'supersedes_id': ?correction,
                          if (proof != null) 'media_ids': [proof],
                        },
                      ],
                    },
                    'Save inspection item',
                    '${value("room")} · ${value("item")} · ${displayWords(value("condition"))}',
                  );
                },
          child: const Text('Save inspection item'),
        ),
      ],
      if (row.status == 'SUBMITTED')
        const Text('Waiting for the tenant to review this record.'),
      if (writable &&
          row.items.isNotEmpty &&
          ['OPEN', 'DISPUTED'].contains(row.status)) ...[
        if (offline)
          _AgreementFile(
            parent: widget,
            label: 'Checklist signed by tenant',
            ready: (v) => setState(() => ack = v),
          ),
        FilledButton(
          onPressed: offline && ack == null
              ? null
              : () => save(
                  out ? LeaseTask.departureSubmit : LeaseTask.arrivalSubmit,
                  {if (offline) 'tenant_ack_evidence_media_id': ack},
                  'Submit inspection',
                  row.status == 'DISPUTED'
                      ? 'Accept the disputed record with the tenant’s additions.'
                      : 'Confirm the recorded condition.',
                ),
          child: const Text('Submit inspection'),
        ),
      ],
    ];
  }

  List<Widget> proposal([String? target]) => [
    Text(
      'The term starts the day after ${lease.end}. Acceptance requires a signed addendum.',
    ),
    field('rent', 'New cycle rent · ${lease.currency}', numeric: true),
    field('term', 'Renewal months', numeric: true, max: 3),
    field('why', 'Explain any rent change', max: 2000),
    FilledButton(
      onPressed: () {
        final rent = leaseMinor(value('rent'), lease.currency),
            months = int.tryParse(value('term'));
        if (rent == null ||
            rent < 1 ||
            months == null ||
            months < 1 ||
            months > 600) {
          return invalid(
            'Enter a positive rent and a term from 1 to 600 months.',
          );
        }
        if ((rent != lease.rent || value('why').isNotEmpty) &&
            value('why').length < 10) {
          return invalid('Explain the rent change in at least 10 characters.');
        }
        final terms = {
          'rent_minor': rent,
          'term_months': months,
          'change_explanation': ?optional('why'),
        };
        save(
          target == null ? LeaseTask.renew : LeaseTask.respond,
          target == null ? terms : {'decision': 'COUNTER', 'counter': terms},
          target == null ? 'Propose renewal' : 'Send counterproposal',
          'Share ${formatAmount(lease.currency, rent)} per cycle for $months months.',
          target: target,
        );
      },
      child: Text(target == null ? 'Propose renewal' : 'Send counterproposal'),
    ),
  ];
  List<Widget> renewals(List<RenewalRecord> rows) => [
    if (rows.isEmpty) const Text('No renewals yet.'),
    for (final row in rows) ...[
      Text('${displayWords(row.status)} · Response deadline ${row.deadline}'),
      for (final r in row.rounds)
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(
            'Round ${r.number} · ${displayWords(r.party)} · ${formatAmount(r.currency, r.rent)}',
          ),
          subtitle: Text('${r.months} months from ${r.start} · ${r.reason}'),
        ),
      if (row.addendum.isNotEmpty)
        SelectableText('Review in Agreements · ${row.addendum}'),
      if (row.status == 'COUNTERED') ...proposal(row.id),
      if (['PROPOSED', 'COUNTERED'].contains(row.status))
        for (final action in [
          if (row.status == 'COUNTERED') ...['ACCEPT', 'DECLINE'],
          'WITHDRAW',
        ])
          OutlinedButton(
            onPressed: () => save(
              LeaseTask.respond,
              {'decision': action},
              '${displayWords(action)} renewal',
              'Apply this response to the latest terms.',
              target: row.id,
            ),
            child: Text('${displayWords(action)} renewal'),
          ),
    ],
    if (lease.end == null)
      const Text('Open-ended tenancies have no renewal date.')
    else if (lease.status == 'ACTIVE')
      ...proposal(),
  ];

  Future<void> schedule({bool start = false}) async {
    final now = DateTime.now();
    final date = await showDatePicker(
      context: context,
      initialDate: DateTime.tryParse(lease.end ?? '') ?? now,
      firstDate: DateTime(1900),
      lastDate: DateTime(2200),
    );
    if (!mounted || date == null) return;
    if (start) {
      final day = date.toIso8601String().split('T').first;
      final id = optional('notice');
      if (id != null && !uuidV7.hasMatch(id)) {
        return invalid('Check the termination notice reference.');
      }
      await save(
        LeaseTask.moveOut,
        {'action': 'START', 'move_out_date': day, 'notice_id': ?id},
        'Start move-out',
        'The parties have agreed on $day.',
      );
    } else {
      final t = await showTimePicker(
        context: context,
        initialTime: TimeOfDay.now(),
      );
      if (!mounted || t == null) return;
      final at = DateTime(date.year, date.month, date.day, t.hour, t.minute);
      await save(
        LeaseTask.moveOut,
        {
          'action': 'SCHEDULE_INSPECTION',
          'inspection_at': at.toUtc().toIso8601String(),
        },
        'Schedule inspection',
        'Appointment · $at local time',
      );
    }
  }

  List<Widget> departure(MoveOutRecord row) => [
    Text('${displayWords(row.status)} · ${row.date}'),
    if (row.appointment.isNotEmpty)
      Text(
        'Appointment · ${DateTime.tryParse(row.appointment)?.toLocal() ?? row.appointment}',
      ),
    if (row.inspected.isNotEmpty) Text('Inspected · ${row.inspected}'),
    if (row.returned.isNotEmpty) Text('Access reconciled · ${row.returned}'),
    if (row.completed.isNotEmpty)
      Text('Closed · ${row.market ? "Returned to market" : "Kept off market"}')
    else ...[
      if (row.inspected.isEmpty) ...[
        OutlinedButton(
          onPressed: schedule,
          child: const Text('Schedule inspection'),
        ),
        FilledButton(
          onPressed: () => save(
            LeaseTask.moveOut,
            {'action': 'COMPLETE_INSPECTION'},
            'Finish inspection',
            'I completed and submitted the departure inspection.',
          ),
          child: const Text('Finish inspection'),
        ),
      ],
      if (row.returned.isEmpty)
        OutlinedButton(
          onPressed: () => save(
            LeaseTask.moveOut,
            {'action': 'KEYS_RETURNED'},
            'Confirm access returns',
            'All access items have been accounted for.',
          ),
          child: const Text('Confirm access returns'),
        ),
      if (row.inspected.isNotEmpty && row.returned.isNotEmpty) ...[
        const Text('Verify the deposit settlement before closing.'),
        for (final market in [false, true])
          OutlinedButton(
            onPressed: () => save(
              LeaseTask.moveOut,
              {'action': 'COMPLETE', 'return_to_market': market},
              'Complete move-out',
              market
                  ? 'End the tenancy and return to market.'
                  : 'End the tenancy and keep off market.',
            ),
            child: Text(
              market ? 'End and return to market' : 'End and keep off market',
            ),
          ),
      ],
    ],
  ];
  @override
  Widget build(BuildContext context) {
    final pending = lease.status == 'PENDING_MOVE_IN',
        ended = lease.status == 'ENDED';
    final options = {
      if (lease.depositHandling == "PLATFORM") LeasePanel.deposit: "Deposit",
      LeasePanel.access: 'Access inventory',
      LeasePanel.policy: 'Property policy',
      if (!pending) ...{
        LeasePanel.arrival: 'Arrival inspection',
        LeasePanel.notices: 'Notices',
        LeasePanel.renewals: 'Renewals',
        LeasePanel.moveOut: 'Move-out',
      },
      if (lease.status == 'MOVE_OUT_PENDING' || ended)
        LeasePanel.departure: 'Departure inspection',
    };
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text('Handover & term', style: Theme.of(context).textTheme.titleLarge),
        if (pending) ...[
          const Text(
            'Confirm possession on or after the start date. Platform rent and deposits must clear first.',
          ),
          FilledButton(
            onPressed: () => save(
              LeaseTask.moveIn,
              {},
              'Record move-in',
              'The tenant has taken possession.',
            ),
            child: const Text('Record move-in'),
          ),
          ExpansionTile(
            title: const Text('Cancel before move-in'),
            children: [
              choice('reason', 'Cancellation reason', [
                'TERMS_CHANGED',
                'TENANT_WITHDREW',
                'ISSUED_IN_ERROR',
              ]),
              field('note', 'Cancellation note', max: 500),
              OutlinedButton(
                onPressed: () => save(
                  LeaseTask.cancel,
                  {'reason_code': value('reason'), 'note': ?optional('note')},
                  'Cancel tenancy',
                  'End this tenancy before possession. No funds were received.',
                ),
                child: const Text('Cancel tenancy'),
              ),
            ],
          ),
        ],
        Wrap(
          spacing: 8,
          children: [
            for (final option in options.entries)
              ChoiceChip(
                label: Text(option.value),
                selected: panel == option.key,
                onSelected: (yes) {
                  if (yes) {
                    select(option.key);
                  } else {
                    setState(() {
                      panel = null;
                      clear();
                    });
                  }
                },
              ),
          ],
        ),
        KeyedSubtree(
          key: ValueKey(generation),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (panel == LeasePanel.moveOut &&
                  ['ACTIVE', 'TERMINATION_PENDING'].contains(lease.status)) ...[
                const Text(
                  'Choose the agreed move-out date. Early departure requires a termination notice.',
                ),
                field('notice', 'Termination notice reference (optional)'),
                FilledButton(
                  onPressed: () => schedule(start: true),
                  child: const Text('Start move-out'),
                ),
              ] else if (panel == LeasePanel.moveOut &&
                  lease.status == 'RENEWAL_PENDING')
                const Text('Close the open renewal before starting move-out.')
              else if (data case final List<TenancyNotice> records)
                _NoticePanel(
                  host: widget,
                  records: records,
                  send: (task, body, title, note, id) =>
                      save(task, body, title, note, target: id),
                )
              else if (data case final PropertyPolicy rules)
                _PolicyView(rules)
              else if (data case final HeldDeposit deposit)
                _DepositPanel(
                  host: widget,
                  deposit: deposit,
                  save: (task, body, title, note) =>
                      save(task, body, title, note, target: deposit.id),
                  refresh: () => select(LeasePanel.deposit),
                )
              else if (data case final List<AccessRecord> rows)
                ...access(rows)
              else if (data case final InspectionRecord row)
                ...inspection(row)
              else if (data case final List<RenewalRecord> rows)
                ...renewals(rows)
              else if (data case final MoveOutRecord row)
                ...departure(row)
              else if (panel != null)
                TextButton(
                  onPressed: () => select(panel!),
                  child: const Text('Reload section'),
                ),
              if (error != null)
                Semantics(
                  liveRegion: true,
                  child: Text(
                    error!,
                    style: TextStyle(
                      color: Theme.of(context).colorScheme.error,
                    ),
                  ),
                ),
            ],
          ),
        ),
      ],
    );
  }
}

class _PolicyView extends StatelessWidget {
  const _PolicyView(this.policy);
  final PropertyPolicy policy;
  @override
  Widget build(BuildContext context) {
    final p = policy;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          [
            p.region,
            p.country,
            p.approved
                ? 'Approved policy v${p.version}'
                : 'Operational defaults',
          ].where((v) => v.isNotEmpty).join(' · '),
          style: Theme.of(context).textTheme.titleMedium,
        ),
        if (!p.approved)
          const Text(
            'No approved local policy is on file. Consequential decisions need manual review.',
          ),
        Text('Deposit response · ${p.response} days'),
        Text('Maximum release window · ${p.release} days'),
        Text(
          p.accepts
              ? 'No response accepts deductions at the deadline.'
              : 'No response requires manual review.',
        ),
        Text(
          'Late fee cap · ${p.bps / 100}% of rent · ${p.automatic ? 'Automatic' : 'Manual'}',
        ),
      ],
    );
  }
}

class _RentReview extends StatefulWidget {
  const _RentReview({
    super.key,
    required this.api,
    required this.lease,
    required this.item,
    required this.run,
    required this.keyFor,
    required this.reload,
  });
  final Gateway api;
  final OwnerTenancy lease;
  final RentDue item;
  final _RunLease run;
  final String Function(Object) keyFor;
  final Future<void> Function() reload;
  @override
  State<_RentReview> createState() => _RentState();
}

class _RentState extends State<_RentReview> {
  RentLedger? ledger;
  RentFeeReview? fee;
  Future<void> checkFee(RentLedger entry) async {
    setState(() => fee = null);
    final result = await widget.run(
      (s) => widget.api.feeReview(s, widget.lease, entry),
    );
    if (mounted && ledger == entry) setState(() => fee = result);
  }

  Future<void> assess(RentFeeReview snapshot) async {
    final lease = snapshot.lease;
    final entry = snapshot.entry;
    final amount = formatAmount(lease.currency, snapshot.amount);
    if (!await _confirmLease(
          context,
          'Record late fee',
          'Personal workspace · ${lease.title}\nProperty ${lease.propertyId}\nAgreement ${lease.agreement} · v${snapshot.version}\n${entry.start} – ${entry.end}\nAdd $amount to this tenant’s obligations. No money moves now. If the result is uncertain, check the rent schedule before retrying.',
        ) ||
        !mounted ||
        fee != snapshot) {
      return;
    }
    final result = await widget.run(
      (s) => widget.api.assessFee(
        s,
        snapshot,
        widget.keyFor(['late-fee', snapshot.fingerprint]),
      ),
    );
    if (!mounted) return;
    setState(() => fee = null);
    if (result != null) await widget.reload();
  }

  String reason = 'AMOUNT_QUERY';
  Future<void> review() async {
    setState(() => fee = null);
    final result = await widget.run(
      (s) => widget.api.rentHistory(s, widget.lease, widget.item),
    );
    if (mounted) setState(() => ledger = result);
  }

  Future<void> decide(RentLedger entry, String action) async {
    final due = entry.row;
    final title = '${displayWords(action)} obligation';
    if (!await _confirmLease(
          context,
          title,
          '${widget.lease.title} · ${formatAmount(due.currency, due.amount)} due ${due.due}\n${displayWords(reason)}\nWaiving removes a charge. Reinstatement restores the calculated status. Payment receipts come from the payment service.',
        ) ||
        !mounted) {
      return;
    }
    final changed = await widget.run(
      (s) => widget.api.rentDecision(
        s,
        widget.lease,
        entry,
        action,
        reason,
        widget.keyFor([due.id, action, reason]),
      ),
    );
    if (changed != null && mounted) await widget.reload();
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      OutlinedButton(onPressed: review, child: const Text('Payment history')),
      if (ledger case final record?) ...[
        Text(
          '${record.start} – ${record.end} · ${displayWords(record.row.status)} ${record.reason}',
        ),
        if (record.payment.isNotEmpty)
          Text(
            'Last payment · ${displayWords(record.payment)} ${record.reference}',
          ),
        if (record.events.isEmpty) const Text('No status changes recorded.'),
        for (final event in record.events)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text('${displayWords(event.status)} · ${event.date}'),
            subtitle: Text(
              [
                event.source,
                event.reason,
                event.ref,
                if (event.paid case final amount?)
                  formatAmount(record.row.currency, amount),
              ].join(' '),
            ),
          ),
        if (record.row.kind == 'RENT' && record.row.status == 'OVERDUE') ...[
          OutlinedButton(
            onPressed: () => checkFee(record),
            child: const Text('Review late fee'),
          ),
          if (fee case final preview?) ...[
            _PolicyView(preview.policy),
            if (preview.blocked case final reason?)
              Text(reason)
            else ...[
              Text(
                'Agreed fee · ${formatAmount(record.row.currency, preview.amount)}',
              ),
              Text(
                'Maximum · ${formatAmount(record.row.currency, preview.cap)}',
              ),
              FilledButton(
                onPressed: () => assess(preview),
                child: const Text('Record late fee'),
              ),
            ],
          ],
        ],
        if (record.choices.isNotEmpty) ...[
          _Choice(
            label: 'Decision reason',
            choices: const [
              'AMOUNT_QUERY',
              'DUPLICATE_CHARGE',
              'AGREED_CONCESSION',
              'DISPUTE_RESOLVED',
              'ISSUED_IN_ERROR',
            ],
            value: reason,
            onChanged: (v) => setState(() => reason = v),
          ),
          for (final action in record.choices)
            OutlinedButton(
              onPressed: () => decide(record, action),
              child: Text('${displayWords(action)} obligation'),
            ),
        ],
      ],
    ],
  );
}
