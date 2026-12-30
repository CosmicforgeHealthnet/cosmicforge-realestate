part of 'owner_operations.dart';

class _StayControls extends StatefulWidget implements _DocumentHost {
  const _StayControls({
    super.key,
    required this.row,
    required this.api,
    required this.run,
    required this.picking,
    required this.cancel,
    required this.reload,
  });
  final Stay row;
  @override
  final Gateway api;
  @override
  final _RunLease run;
  @override
  final ValueChanged<bool> picking;
  @override
  final ValueChanged<VoidCallback?> cancel;
  final Future<void> Function() reload;
  @override
  State<_StayControls> createState() => _StayState();
}

String _stayDate(DateTime d) => d.toIso8601String().substring(0, 10);
List<String> _stayLines(String value) =>
    value.split('\n').map((v) => v.trim()).where((v) => v.isNotEmpty).toList();

class _StayState extends State<_StayControls> {
  Stay get row => widget.row;
  String money(int n) => formatAmount(row.currency, n);
  StayTab? tab;
  StayAction? action;
  List<StayEntry>? entries;
  StayEntry? target;
  String choice = '',
      task = 'CLEANING',
      assignee = 'OWNER',
      status = 'SCHEDULED';
  List<String> get available =>
      const ['CLEANING', 'INSPECTION', 'RESTOCK', 'MAINTENANCE_CHECK']
          .where(
            (kind) => !(entries ?? const <StayEntry>[]).any(
              (entry) =>
                  entry.raw['job_type'] == kind && entry.status != 'CANCELLED',
            ),
          )
          .toList();
  String? error, fingerprint, token;
  bool busy = false;
  final inputs = <String, String>{};
  final photos = <int, String>{};
  final ids = [0];
  int serial = 0;
  DateTime? date;
  Future<void> load(StayTab section) async {
    setState(() {
      tab = section;
      entries = null;
      error = null;
    });
    final result = await widget.run(
      (s) => widget.api.stayRecords(s, row, section),
    );
    if (mounted) setState(() => entries = result);
  }

  void start(StayAction? next, {StayEntry? item, String option = ''}) {
    setState(() {
      action = next;
      choice = option;
      target = item;
      error = null;
      date = null;
      if (next == StayAction.schedule) task = available.first;
      assignee = 'OWNER';
      status = item?.status ?? 'SCHEDULED';
      inputs.clear();
      photos.clear();
      ids
        ..clear()
        ..add(0);
      serial = 0;
      if (item?.tab == StayTab.jobs) {
        inputs['notes'] = item!.raw['notes'] ?? '';
        inputs['checklist'] = (item.raw['checklist'] as List).join('\n');
      }
    });
  }

  Future<void> pickDate() async {
    final scheduled = action == StayAction.schedule;
    final first = scheduled
        ? DateTime.now()
        : DateTime.parse(row.departure).add(const Duration(days: 1));
    final d = await showDatePicker(
      context: context,
      firstDate: first,
      lastDate: DateTime(first.year + 5),
      initialDate: date ?? first,
    );
    if (!mounted || d == null) return;
    if (!scheduled) {
      setState(() => date = d);
      return;
    }
    final t = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.now(),
    );
    if (mounted && t != null) {
      setState(() => date = DateTime(d.year, d.month, d.day, t.hour, t.minute));
    }
  }

  Widget field(
    String name,
    String label, {
    bool lines = false,
    bool numeric = false,
    int max = 2000,
  }) => TextFormField(
    key: ValueKey(name),
    decoration: InputDecoration(labelText: label),
    initialValue: inputs[name],
    maxLength: max,
    maxLines: lines ? 4 : 1,
    keyboardType: numeric
        ? const TextInputType.numberWithOptions(decimal: true)
        : lines
        ? TextInputType.multiline
        : TextInputType.text,
    onChanged: (v) => inputs[name] = v.trim(),
  );
  Widget proof(int i, String label, {bool receipt = false}) => KeyedSubtree(
    key: ValueKey('proof$i'),
    child: _AgreementFile(
      kind: receipt ? 'STAY_RECEIPT' : 'STAY_PHOTO',
      parent: widget,
      label: label,
      ready: (v) {
        if (mounted) {
          setState(() {
            if (v == null) {
              photos.remove(i);
            } else {
              photos[i] = v;
            }
          });
        }
      },
    ),
  );
  String need(String key) {
    final value = inputs[key] ?? '';
    if (value.isEmpty) {
      throw const FormatException('Complete the required fields.');
    }
    return value;
  }

  String reason() {
    final code = need('reason').toUpperCase().replaceAll(' ', '_');
    if (!RegExp(r'^[A-Z][A-Z0-9_]{1,63}$').hasMatch(code)) {
      throw const FormatException(
        'Use letters and underscores for the reason code.',
      );
    }
    return code;
  }

  Future<void> submit() async {
    if (action == null || busy) return;
    final a = action!;
    setState(() {
      busy = true;
      error = null;
    });
    try {
      final data = <String, dynamic>{};
      var explanation = choice.isEmpty ? a.label : displayWords(choice);
      switch (a) {
        case StayAction.status:
          data['action'] = choice;
          if (['CANCEL', 'DECLINE'].contains(choice)) {
            data['reason_code'] = reason();
          }
          if (choice == 'CHECK_IN' && (inputs['grant'] ?? '').isNotEmpty) {
            data['access_grant_ref'] = inputs['grant'];
          }
          if (choice == 'CANCEL') {
            explanation +=
                ' · Refund due for the full paid amount ${money(row.paid)}. Check the service for settlement.';
          }
          if (choice == 'CHECK_OUT') {
            explanation +=
                ' · Close pending extensions and create a cleaning job.';
          }
        case StayAction.extend:
          if (date == null) {
            throw const FormatException('Set a later checkout date.');
          }
          data['new_check_out'] = _stayDate(date!);
          explanation += ' · ${_stayDate(date!)}. The guest must agree.';
        case StayAction.answer:
          data['decision'] = choice;
          if (choice == 'DECLINE') data['reason_code'] = reason();
          explanation +=
              ' · ${target!.raw["new_check_out"]} · ${money(target!.raw["amount_minor"])}';
        case StayAction.schedule:
        case StayAction.progress:
          final checklist = _stayLines(inputs['checklist'] ?? '');
          if (checklist.length > 50) {
            throw const FormatException('Use up to 50 checklist items.');
          }
          data['checklist'] = checklist;
          if ((inputs['notes'] ?? '').isNotEmpty) {
            data['notes'] = inputs['notes'];
          }
          if (a == StayAction.schedule) {
            if (date == null) {
              throw const FormatException('Choose a time for the job.');
            }
            data.addAll({
              'job_type': task,
              'scheduled_for': date!.toUtc().toIso8601String(),
              'assignee_type': assignee,
              if (assignee != 'OWNER') 'assignee_ref_id': need('assignee'),
            });
            explanation +=
                ' · ${displayWords(task)} · $date · ${displayWords(assignee)}';
          } else {
            if (status == 'COMPLETED' &&
                photos[0] == null &&
                (target!.raw['evidence_media_ids'] ?? []).isEmpty) {
              throw const FormatException('Attach a completion photo.');
            }
            data.addAll({
              'status': status,
              if (photos[0] != null) 'evidence_media_ids': [photos[0]],
            });
            explanation += ' · ${displayWords(status)}';
          }
        case StayAction.damage:
          final items = <_LeaseInput>[];
          var total = 0;
          for (final i in ids) {
            final amount = leaseMinor(need('amount$i'), row.currency);
            if (amount == null || amount <= 0 || photos[i] == null) {
              throw const FormatException(
                'Each item needs a positive amount and a photo.',
              );
            }
            total += amount;
            if (total > 9007199254740991) {
              throw const FormatException(
                'The combined claim exceeds the supported range.',
              );
            }
            items.add({
              'description': need('description$i'),
              'amount_minor': amount,
              'media_ids': [photos[i]],
            });
          }
          data['items'] = items;
          explanation += ' · ${items.length} items · ${money(total)}';
        case StayAction.settle:
          data['action'] = choice;
          if (choice == 'RECORD_SETTLEMENT') {
            if (photos[0] == null) {
              throw const FormatException('Add the external receipt.');
            }
            data['evidence_media_ids'] = [photos[0]];
            explanation += ' · Record an existing payment only.';
          }
          explanation += ' · ${money(target!.raw["claimed_minor"])} claimed';
      }
      if (!await _confirmLease(
            context,
            a.label,
            'Personal workspace\n${row.title}\n$explanation',
          ) ||
          !mounted) {
        return;
      }
      final signature = jsonEncode([
        row.id,
        row.version,
        target?.id,
        target?.version,
        a.name,
        data,
      ]);
      if (signature != fingerprint) {
        fingerprint = signature;
        token = widget.api.newIntent();
      }
      final saved = await widget.run(
        (s) => widget.api.actOnStay(s, row, a, data, token!, target: target),
      );
      if (!mounted || saved != true) return;
      start(null);
      setState(() {
        entries = null;
        tab = null;
        error =
            'Update recorded. Reload the reservation for the latest status.';
      });
      await widget.reload();
    } on FormatException catch (e) {
      if (mounted) setState(() => error = e.message);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Widget open(
    String label,
    StayAction a, {
    String option = '',
    StayEntry? item,
  }) => OutlinedButton(
    onPressed: () => start(a, item: item, option: option),
    child: Text(label),
  );
  List<Widget> edit(StayAction a) => [
    Text(
      choice.isNotEmpty ? displayWords(choice) : a.label,
      style: Theme.of(context).textTheme.titleLarge,
    ),
    if (['CANCEL', 'DECLINE'].contains(choice))
      field('reason', 'Reason code', max: 64),
    if (choice == 'CHECK_IN')
      field('grant', 'Access grant ID (optional)', max: 36),
    if (choice == 'NO_SHOW')
      const Text('Only record a no-show after the arrival date.'),
    if (a == StayAction.extend || a == StayAction.schedule)
      OutlinedButton(
        onPressed: pickDate,
        child: Text(
          date == null
              ? a == StayAction.extend
                    ? 'Proposed checkout'
                    : 'Schedule date and time'
              : a == StayAction.extend
              ? _stayDate(date!)
              : date.toString(),
        ),
      ),
    if (a == StayAction.schedule) ...[
      _Choice(
        label: 'Task',
        choices: available,
        value: task,
        onChanged: (v) => setState(() => task = v),
      ),
      _Choice(
        label: 'Assigned to',
        choices: const ['OWNER', 'MANAGER', 'ARTISAN'],
        value: assignee,
        onChanged: (v) => setState(() => assignee = v),
      ),
      if (assignee != 'OWNER')
        field(
          'assignee',
          assignee == 'MANAGER' ? 'Manager assignment ID' : 'Artisan job ID',
          max: 36,
        ),
    ],
    if (a == StayAction.progress) ...[
      _Choice(
        label: 'Task status',
        choices: const [
          'SCHEDULED',
          'IN_PROGRESS',
          'ISSUE_REPORTED',
          'COMPLETED',
          'CANCELLED',
        ],
        value: status,
        onChanged: (v) => setState(() => status = v),
      ),
      proof(0, 'Task photo'),
    ],
    if (a == StayAction.progress || a == StayAction.schedule) ...[
      field('checklist', 'Checklist, one item per line', lines: true),
      field('notes', 'Task notes', lines: true),
    ],
    if (a == StayAction.damage) ...[
      for (final i in ids)
        Column(
          key: ValueKey(i),
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            field(
              'description$i',
              'Damage item ${ids.indexOf(i) + 1}',
              max: 500,
            ),
            field(
              'amount$i',
              'Claim amount (${row.currency})',
              numeric: true,
              max: 20,
            ),
            proof(i, 'Damage photo'),
            if (ids.length > 1)
              TextButton(
                onPressed: () => setState(() {
                  ids.remove(i);
                  photos.remove(i);
                }),
                child: const Text('Remove item'),
              ),
          ],
        ),
      if (ids.length < 30)
        OutlinedButton(
          onPressed: () => setState(() => ids.add(++serial)),
          child: const Text('Add damage item'),
        ),
    ],
    if (choice == 'RECORD_SETTLEMENT')
      proof(0, 'Settlement receipt', receipt: true),
    if (error != null) Semantics(liveRegion: true, child: Text(error!)),
    FilledButton(onPressed: busy ? null : submit, child: Text(a.label)),
    TextButton(
      onPressed: busy ? null : () => start(null),
      child: const Text('Back to reservation'),
    ),
  ];
  List<Widget> entry(StayEntry item) {
    final v = item.raw;
    return [
      const Divider(),
      Text(
        displayWords(item.status),
        style: Theme.of(context).textTheme.titleMedium,
      ),
      if (item.tab == StayTab.extensions) ...[
        Text(
          '${v["new_check_out"]} · ${money(v["amount_minor"])} · Paid ${money(v["paid_minor"])}',
        ),
        Text(
          'Requested by ${displayWords(v["requested_by"])} · ${v["respond_by"]}',
        ),
        if (item.status == 'REQUESTED' && v['awaiting'] == 'OWNER') ...[
          open(
            'Accept extension',
            StayAction.answer,
            option: 'ACCEPT',
            item: item,
          ),
          open(
            'Decline extension',
            StayAction.answer,
            option: 'DECLINE',
            item: item,
          ),
        ],
      ] else if (item.tab == StayTab.jobs) ...[
        Text(
          '${displayWords(v["job_type"])} · ${displayWords(v["assignee_type"])} · ${DateTime.parse(v["scheduled_for"]).toLocal()}',
        ),
        if (v['notes'] != null) Text(v['notes']),
        for (final task in v['checklist']) Text('• $task'),
        if (!['COMPLETED', 'CANCELLED'].contains(item.status))
          open('Update task', StayAction.progress, item: item),
      ] else ...[
        Text(
          'Claimed · ${money(v["claimed_minor"])} · Paid ${money(v["paid_minor"])}',
        ),
        for (final each in v['items'])
          Text('${each["description"]} · ${money(each["amount_minor"])}'),
        if (v['awarded_minor'] != null)
          Text('Awarded · ${money(v["awarded_minor"])}'),
        if (v['guest_response_note'] != null) Text(v['guest_response_note']),
        Text('Response deadline · ${v["respond_by"]}'),
        if ([
          'OPEN',
          'GUEST_ACCEPTED',
          'DISPUTED',
          'RESPONSE_OVERDUE',
        ].contains(item.status))
          open(
            'Withdraw claim',
            StayAction.settle,
            option: 'WITHDRAW',
            item: item,
          ),
        if (v['settlement'] == 'OFF_PLATFORM' &&
            ['GUEST_ACCEPTED', 'RESOLVED'].contains(item.status))
          open(
            'Record settlement',
            StayAction.settle,
            option: 'RECORD_SETTLEMENT',
            item: item,
          ),
      ],
    ];
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Text('Original stay · ${money(row.total)}'),
      Text('Applied extensions · ${money(row.extra)}'),
      Text(
        'Original payment reported · ${money(row.paid)} · ${displayWords(row.collection)}',
      ),
      Text(
        'Refund due · ${money(row.due)}\nRefunded · ${money(row.refunded)} ${row.refundStatus.isEmpty ? "" : displayWords(row.refundStatus)}',
      ),
      for (final g in row.people)
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(g['display_name']),
          subtitle: Text(
            '${g["primary"] == true ? "Primary guest" : "Guest"} · ${displayWords(g["verification_status"])}',
          ),
        ),
      if (action case final a?)
        ...edit(a)
      else ...[
        if (error != null) Text(error!),
        for (final cmd in stayTransitions[row.status] ?? [])
          open(displayWords(cmd), StayAction.status, option: cmd),
        Wrap(
          spacing: 8,
          children: [
            for (final option in StayTab.values)
              ChoiceChip(
                label: Text(option.label),
                selected: tab == option,
                onSelected: (_) => load(option),
              ),
          ],
        ),
        if (entries != null) ...[
          if (tab == StayTab.extensions && row.status == 'CHECKED_IN')
            open('Offer a later checkout', StayAction.extend),
          if (tab == StayTab.jobs &&
              !['CANCELLED', 'NO_SHOW'].contains(row.status))
            if (available.isEmpty)
              const Text('All task types have been scheduled for this stay.')
            else
              open('Add turnover job', StayAction.schedule),
          if (tab == StayTab.claims && row.status == 'CHECKED_OUT')
            open('Report damage', StayAction.damage),
          if (entries!.isEmpty) const Text('No records for this stay.'),
          for (final item in entries!) ...entry(item),
        ],
      ],
    ],
  );
}
