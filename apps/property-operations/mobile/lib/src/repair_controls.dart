part of 'owner_operations.dart';

class _RepairControls extends StatefulWidget implements _DocumentHost {
  const _RepairControls({
    super.key,
    required this.row,
    required this.api,
    required this.run,
    required this.picking,
    required this.cancel,
    required this.saved,
    required this.reload,
  });
  final MaintenanceTicket row;
  @override
  final Gateway api;
  @override
  final _RunLease run;
  @override
  final ValueChanged<bool> picking;
  @override
  final ValueChanged<VoidCallback?> cancel;
  final ValueChanged<MaintenanceTicket> saved;
  final Future<void> Function() reload;
  @override
  State<_RepairControls> createState() => _RepairState();
}

class _RepairState extends State<_RepairControls> {
  MaintenanceTicket get r => widget.row;
  String money(int amount) => formatAmount(r.currency, amount);
  RepairAction? action;
  final fields = <String, String>{};
  _LeaseInput? quote, change, split, asset;
  List<_LeaseInput>? changes;
  String? file, error, fingerprint, token;
  String party = '', priority = '', source = '', event = '', decision = '';
  bool busy = false;
  bool get photo =>
      action == RepairAction.update && event == 'COMPLETION_SUBMITTED';
  bool get proof =>
      photo ||
      [
        RepairAction.quote,
        RepairAction.payment,
        RepairAction.warranty,
      ].contains(action);
  bool get accepts =>
      r.job?['payment_collection'] == 'OFF_PLATFORM' &&
      r.status == 'COMPLETION_REVIEW';
  void start(RepairAction? next, {_LeaseInput? q, _LeaseInput? order}) {
    setState(() {
      action = next;
      quote = q;
      change = order;
      fields.clear();
      error = file = null;
      party = r.responsibility;
      priority = r.priority;
      source = 'SELF_SOURCED';
      event = 'ATTENDED';
      decision = next == RepairAction.approve && q != null
          ? 'APPROVE'
          : next == RepairAction.review
          ? 'DISPUTE'
          : 'REJECT';
      if (next == RepairAction.triage) {
        fields['note'] = r.note;
        final digits = NumberFormat.currency(
          name: r.currency,
          locale: 'en_NG',
        ).decimalDigits!;
        if (r.budget case final amount?) {
          final raw = amount.toString().padLeft(digits + 1, '0');
          fields['amount'] = digits == 0
              ? raw
              : '${raw.substring(0, raw.length - digits)}.${raw.substring(raw.length - digits)}';
        }
      }
      fields['days'] = '0';
    });
  }

  Future<void> inspect(String section) async {
    if (section == 'changes') {
      final rows = await widget.run((s) => widget.api.repairChanges(s, r));
      if (mounted) setState(() => changes = rows);
    } else {
      final share = section == 'split';
      final row = await widget.run(
        (s) => widget.api.repairEvidence(s, r, split: share),
      );
      if (mounted) {
        setState(() {
          if (share) {
            split = row;
          } else {
            asset = row;
          }
        });
      }
    }
  }

  Widget trigger(
    String label,
    RepairAction next, {
    _LeaseInput? q,
    _LeaseInput? order,
  }) => OutlinedButton(
    onPressed: () => start(next, q: q, order: order),
    child: Text(label),
  );
  Widget select(
    String label,
    List<String> options,
    String value,
    ValueChanged<String> set,
  ) => DropdownButtonFormField<String>(
    initialValue: value,
    isExpanded: true,
    decoration: InputDecoration(labelText: label),
    items: [
      for (final v in options)
        DropdownMenuItem(value: v, child: Text(displayWords(v))),
    ],
    onChanged: (v) {
      if (v != null) setState(() => set(v));
    },
  );
  Widget input(
    String name,
    String label, {
    bool numeric = false,
    int max = 1000,
  }) => TextFormField(
    key: ValueKey(name),
    initialValue: fields[name],
    decoration: InputDecoration(labelText: label),
    keyboardType: numeric
        ? const TextInputType.numberWithOptions(decimal: true)
        : TextInputType.text,
    maxLength: max,
    onChanged: (v) => fields[name] = v.trim(),
  );
  Future<void> expiry() async {
    final now = DateTime.now();
    final d = await showDatePicker(
      context: context,
      firstDate: now,
      lastDate: now.add(
        Duration(days: action == RepairAction.split ? 7 : 3650),
      ),
    );
    if (!mounted || d == null) return;
    final t = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.now(),
    );
    if (!mounted || t == null) return;
    setState(
      () => fields['expiry'] = DateTime(
        d.year,
        d.month,
        d.day,
        t.hour,
        t.minute,
      ).toUtc().toIso8601String(),
    );
  }

  String require(String name) {
    final v = fields[name] ?? '';
    if (v.isEmpty) throw const FormatException('Complete the required fields.');
    return v;
  }

  int amount() {
    final v = leaseMinor(require('amount'), r.currency);
    if (v == null || v <= 0) {
      throw const FormatException(
        'Enter a positive amount in the displayed currency.',
      );
    }
    return v;
  }

  Future<void> submit() async {
    if (busy || action == null) return;
    final a = action!, q = quote, c = change;
    setState(() {
      busy = true;
      error = null;
    });
    try {
      if (proof && file == null) {
        throw const FormatException('Attach evidence and wait for the scan.');
      }
      final note = fields['note'] ?? '';
      final evidence = {
        if (file != null) 'evidence_media_ids': [file!],
      };
      final memo = {if (note.isNotEmpty) 'note': note};
      late final _LeaseInput data;
      var summary = r.title;
      switch (a) {
        case RepairAction.triage:
          data = {
            'priority': priority,
            'responsibility': party,
            if (party == 'INSURER') 'insurance_claim_id': require('claim'),
            if (note.isNotEmpty) 'responsibility_note': note,
            if (r.contextId.isNotEmpty) 'cfmeet_context_id': r.contextId,
            if ((fields['amount'] ?? '').isNotEmpty) 'budget_minor': amount(),
          };
          summary += '\n${displayWords(priority)} · ${displayWords(party)}';
        case RepairAction.source:
          data = {'sourcing': source};
          summary += '\n${displayWords(source)}';
        case RepairAction.quote:
          final days = int.tryParse(require('days'));
          if (days == null || days < 0 || days > 3650) {
            throw const FormatException('Enter a warranty of 0 to 3650 days.');
          }
          data = {
            'provider_display_name': require('provider'),
            'scope': require('scope'),
            'amount_minor': amount(),
            'warranty_days': days,
            'valid_until': ?fields['expiry'],
            ...evidence,
          };
          summary += '\n${require("provider")} · ${money(amount())}';
        case RepairAction.split:
          final owner = amount();
          final total = q!['amount_minor'] as int;
          if (owner >= total) {
            throw const FormatException('Both parties need a positive share.');
          }
          data = {
            'owner_minor': owner,
            'request_version': r.version,
            'quote_id': q['id'],
            'expires_at': require('expiry'),
          };
          summary +=
              '\nOwner ${money(owner)} · Tenant ${money(total - owner)}. The owner fronts the full invoice.';
        case RepairAction.approve:
          if (q == null) {
            data = {'decision': 'REJECT', ...memo};
            summary += '\nReject every submitted quote.';
          } else {
            final total = q['amount_minor'] as int;
            final over = r.budget != null && total > r.budget!;
            final shared = r.responsibility == 'SHARED';
            data = {
              'decision': 'APPROVE',
              'quote_id': q['id'],
              'payment_collection': 'OFF_PLATFORM',
              'exceed_budget': over,
              'owner_fronts_total': shared,
              if (shared) 'share_digest': split!['digest'],
              ...memo,
            };
            summary +=
                '\nAssign ${q["provider_display_name"]} · ${money(total)}. Payments are off-platform. No charge is initiated.';
            if (over) {
              summary += '\nApprove above the ${money(r.budget!)} budget.';
            }
            if (shared) {
              summary +=
                  '\nAgree to front the entire invoice with no debit to the tenant.';
            }
          }
        case RepairAction.update:
          data = {
            'event_type': event,
            ...memo,
            ...evidence,
            if (event == 'INVOICE') 'amount_minor': amount(),
          };
          summary +=
              '\n${displayWords(event)} ${event == "INVOICE" ? money(amount()) : ""}';
        case RepairAction.review:
          if (decision != 'ACCEPT') require('note');
          data = {'decision': decision, ...memo, ...evidence};
          summary += '\n${displayWords(decision)} · $note';
        case RepairAction.payment:
          if (amount() > (r.job!['amount_minor'] as int)) {
            throw const FormatException(
              'The total cannot exceed the approved cost.',
            );
          }
          data = {'amount_minor': amount(), ...evidence};
          summary +=
              '\nRecord ${money(amount())} paid externally. This does not transfer funds.';
        case RepairAction.warranty:
          data = {'description': require('description'), ...evidence};
          summary += '\n${require("description")}';
        case RepairAction.cancel:
          final code = require('reason').toUpperCase().replaceAll(' ', '_');
          if (!RegExp(r'^[A-Z][A-Z0-9_]{1,63}$').hasMatch(code)) {
            throw const FormatException('Use a code like DUPLICATE_REQUEST.');
          }
          data = {'reason_code': code};
          summary += '\nCancel request · ${displayWords(code)}';
        case RepairAction.change:
          if (require('reason').length < 3) {
            throw const FormatException('Describe the extra work.');
          }
          data = {
            'reason': require('reason'),
            'amount_minor': amount(),
            'currency': r.currency,
            ...evidence,
          };
          summary +=
              '\nIncrease the authorised cost immediately by ${money(amount())}.';
        case RepairAction.decision:
          data = {'decision': decision, ...memo};
          summary +=
              '\n${displayWords(decision)} · ${money(c!["amount_minor"])}';
      }
      if (!await _confirmLease(
            context,
            a.label,
            'Personal workspace\n$summary',
          ) ||
          !mounted) {
        return;
      }
      final signature = jsonEncode([
        r.id,
        r.version,
        a.name,
        c?['id'],
        c?['version'],
        data,
      ]);
      if (signature != fingerprint) {
        token = widget.api.newIntent();
        fingerprint = signature;
      }
      final result = await widget.run(
        (s) => widget.api.repairUpdate(s, r, a, data, token!, change: c),
      );
      if (!mounted || result == null) return;
      if (identical(result, r)) {
        start(null);
        setState(() {
          changes = null;
          split = null;
          error = 'Update recorded. Reload to see the current decision.';
        });
        await widget.reload();
      } else {
        widget.saved(result);
      }
    } on FormatException catch (e) {
      if (mounted) setState(() => error = e.message);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  List<Widget> editor(RepairAction a) => [
    Text(a.label, style: Theme.of(context).textTheme.titleLarge),
    if (quote case final q?)
      Text(
        '${q["provider_display_name"]} · ${money(q["amount_minor"])}\n${q["scope"]}',
      ),
    if (change case final c?)
      Text('${c["reason"]} · ${money(c["amount_minor"])}'),
    if (a == RepairAction.triage) ...[
      select(
        'Repair priority',
        maintenancePriorities,
        priority,
        (v) => priority = v,
      ),
      select(
        'Responsible party',
        [
          'OWNER',
          'SHARED',
          'TENANT',
          'WARRANTY',
          'INSURER',
          if (r.status == 'OPEN') 'PENDING_REVIEW',
        ],
        party,
        (v) => party = v,
      ),
      if (party == 'INSURER')
        input('claim', 'Current insurance claim ID', max: 36),
      input(
        'amount',
        'Budget (${r.currency}, optional)',
        numeric: true,
        max: 20,
      ),
    ],
    if (a == RepairAction.source) ...[
      select(
        'Provider source',
        ['SELF_SOURCED', 'PLATFORM'],
        source,
        (v) => source = v,
      ),
      Text(
        source == 'PLATFORM'
            ? 'Publish for artisan discovery.'
            : 'Collect quotes from your own provider.',
      ),
    ],
    if (a == RepairAction.quote) ...[
      input('provider', 'Provider name', max: 120),
      input('scope', 'Work included', max: 4000),
      input('days', 'Warranty days', numeric: true, max: 4),
    ],
    if (a == RepairAction.split)
      const Text(
        'Choose an expiry within seven days and within the quote validity. A recent security check is required.',
      ),
    if (a == RepairAction.quote || a == RepairAction.split)
      TextButton(
        onPressed: expiry,
        child: Text(
          fields['expiry'] == null
              ? (a == RepairAction.split
                    ? 'Set offer expiry'
                    : 'Set quote expiry (optional)')
              : DateTime.parse(fields['expiry']!).toLocal().toString(),
        ),
      ),
    if (a == RepairAction.update)
      select(
        'Work update',
        [
          'ATTENDED',
          'PROGRESS',
          'INVOICE',
          'COMPLETION_SUBMITTED',
          'WITHDRAWN',
        ],
        event,
        (v) {
          event = v;
          file = null;
        },
      ),
    if (a == RepairAction.review) ...[
      select(
        'Work decision',
        [
          'DISPUTE',
          if (r.status != 'COMPLETED') 'REWORK',
          if (accepts) 'ACCEPT',
        ],
        decision,
        (v) => decision = v,
      ),
      if (r.job?['payment_collection'] == 'PLATFORM')
        const Text(
          'Platform acceptance can request payment. A separate payment review is required.',
        ),
    ],
    if (a == RepairAction.decision)
      select(
        'Change decision',
        ['REJECT', 'APPROVE'],
        decision,
        (v) => decision = v,
      ),
    if (a == RepairAction.payment)
      Text(
        'Enter the total paid externally including previous payments. Already recorded · ${money(r.job!["paid_minor"])}',
      ),
    if (a == RepairAction.warranty)
      input('description', 'Describe the defect', max: 4000),
    if (a == RepairAction.change) input('reason', 'Reason for additional work'),
    if (a == RepairAction.cancel)
      input('reason', 'Cancellation reason code', max: 64),
    if ([
          RepairAction.quote,
          RepairAction.split,
          RepairAction.change,
          RepairAction.payment,
        ].contains(a) ||
        a == RepairAction.update && event == 'INVOICE')
      input(
        'amount',
        '${a == RepairAction.split ? "Owner share" : "Amount"} (${r.currency})',
        numeric: true,
        max: 20,
      ),
    if ([
      RepairAction.approve,
      RepairAction.review,
      RepairAction.triage,
      RepairAction.update,
      RepairAction.decision,
    ].contains(a))
      input(
        'note',
        a == RepairAction.review && decision != 'ACCEPT'
            ? 'Explain what needs attention'
            : 'Note (optional)',
      ),
    if (proof ||
        [
          RepairAction.update,
          RepairAction.review,
          RepairAction.change,
        ].contains(a))
      KeyedSubtree(
        key: ValueKey(event),
        child: _AgreementFile(
          parent: widget,
          kind: photo ? 'REPAIR_PHOTO' : 'MAINTENANCE',
          label: photo
              ? 'Completion photo'
              : proof
              ? 'Supporting document'
              : 'Supporting document (optional)',
          ready: (v) {
            if (mounted) setState(() => file = v);
          },
        ),
      ),
    if (error != null) Semantics(liveRegion: true, child: Text(error!)),
    FilledButton(
      onPressed: busy || proof && file == null ? null : submit,
      child: Text(a.label),
    ),
    TextButton(
      onPressed: busy ? null : () => start(null),
      child: const Text('Back to request'),
    ),
  ];
  @override
  Widget build(BuildContext context) {
    final job = r.job, shared = r.responsibility == 'SHARED';
    final editable = [
      'OPEN',
      'TRIAGED',
      'QUOTING',
      'APPROVAL_PENDING',
    ].contains(r.status);
    final assigned =
        job != null && ['ASSIGNED', 'IN_PROGRESS'].contains(job['status']);
    final heading = Theme.of(context).textTheme.titleLarge;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (r.budget case final total?) Text('Budget · ${money(total)}'),
        if (r.note.isNotEmpty) Text(r.note),
        if (r.cancelReason.isNotEmpty) Text(displayWords(r.cancelReason)),
        if (action case final a?)
          ...editor(a)
        else ...[
          if (error != null) Text(error!),
          if (editable) trigger('Assess request', RepairAction.triage),
          if (r.status == 'TRIAGED' &&
              ['OWNER', 'SHARED', 'WARRANTY'].contains(r.responsibility))
            trigger('Choose providers', RepairAction.source),
          if (r.sourcing == 'SELF_SOURCED' &&
              ['QUOTING', 'APPROVAL_PENDING'].contains(r.status))
            trigger('Add a quote', RepairAction.quote),
          if (shared && r.status == 'APPROVAL_PENDING')
            TextButton(
              onPressed: () => inspect('split'),
              child: const Text('Check tenant agreement'),
            ),
          if (split case final v?)
            Text(
              '${displayWords(v["state"])} · Owner ${money(v["owner_minor"])} · Tenant ${money(v["resident_minor"])} · Expires ${v["expires_at"]}',
            ),
          if (r.quotes.isNotEmpty) Text('Provider quotes', style: heading),
          for (final q in r.quotes) ...[
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(
                '${q["provider_display_name"]} · ${money(q["amount_minor"])}',
              ),
              subtitle: Text(
                '${q["scope"]}\n${displayWords(q["status"])} · ${q["warranty_days"]} warranty days ${q["valid_until"] ?? ""}',
              ),
            ),
            if (r.status == 'APPROVAL_PENDING' &&
                q['status'] == 'SUBMITTED') ...[
              if (shared) trigger('Propose split', RepairAction.split, q: q),
              if (!shared ||
                  split?['state'] == 'ACCEPTED' &&
                      split?['quote_id'] == q['id'] &&
                      split?['request_version'] == r.version)
                trigger('Review quote', RepairAction.approve, q: q),
            ],
          ],
          if (r.status == 'APPROVAL_PENDING')
            trigger('Reject all quotes', RepairAction.approve),
          for (final entry in r.approvals)
            Text(
              '${displayWords(entry["decision"])} · ${displayWords(entry["approved_via"])} · ${entry["created_at"]} ${entry["note"] ?? ""}',
            ),
          if (job != null) ...[
            Text('Work order · ${displayWords(job["status"])}', style: heading),
            Text('Approved · ${money(job["amount_minor"])}'),
            Text(
              job['invoiced_minor'] == null
                  ? 'Awaiting invoice'
                  : 'Invoiced · ${money(job["invoiced_minor"])}',
            ),
            Text(
              'Recorded paid · ${money(job["paid_minor"])} · ${displayWords(job["payment_status"] ?? job["payment_collection"])}',
            ),
            for (final e in job['events'] ?? [])
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(displayWords(e['event_type'])),
                subtitle: Text(
                  '${e["occurred_at"]} · ${e["note"] ?? ""} ${e["amount_minor"] != null ? money(e["amount_minor"]) : ""}',
                ),
              ),
            if (r.sourcing == 'SELF_SOURCED' &&
                (assigned || job['status'] == 'REWORK_REQUESTED'))
              trigger('Record progress', RepairAction.update),
            if (assigned) trigger('Change scope', RepairAction.change),
            TextButton(
              onPressed: () => inspect('changes'),
              child: const Text('Change orders'),
            ),
            if (changes?.isEmpty == true) const Text('No change orders yet.'),
            for (final c in changes ?? <_LeaseInput>[]) ...[
              Text(
                '${displayWords(c["status"])} · ${money(c["amount_minor"])} · ${c["reason"]}',
              ),
              if (c['status'] == 'PROPOSED' &&
                  assigned &&
                  c['job_id'] == job['id'])
                trigger('Review change', RepairAction.decision, order: c),
            ],
            if (job['provider_ref'] != null && r.asset.isNotEmpty)
              TextButton(
                onPressed: () => inspect('asset'),
                child: const Text('Asset history'),
              ),
            if (asset case final v?) ...[
              Text(
                '${v["name"]} ${v["model"] ?? ""} · ${v["warranty_state"] ?? ""} ${v["workmanship_until"] ?? ""}',
              ),
              for (final visit in v['history'] ?? [])
                Text(
                  '${visit["recorded_at"]} · ${visit["report"]["fault"]} · ${visit["report"]["service"]} · ${visit["report"]["checklist"]} ${visit["report"]["recommendation"] ?? ""}',
                ),
            ],
            if (['COMPLETION_REVIEW', 'COMPLETED'].contains(r.status))
              trigger(
                r.status == 'COMPLETED' ? 'Dispute work' : 'Review work',
                RepairAction.review,
              ),
            if (job['payment_collection'] == 'OFF_PLATFORM' &&
                job['status'] == 'ACCEPTED')
              trigger('Document payment', RepairAction.payment),
          ],
          if (r.warranty case final w?) ...[
            Text('Workmanship warranty', style: heading),
            Text(
              '${displayWords(w["status"])} · ${w["starts_on"]} to ${w["ends_on"]}',
            ),
            if (w['status'] == 'ACTIVE' && w['claim_request_id'] == null)
              trigger('Claim warranty', RepairAction.warranty),
          ],
          if (editable || assigned || r.status == 'REWORK')
            trigger('Review cancellation', RepairAction.cancel),
        ],
      ],
    );
  }
}
