part of 'owner_operations.dart';

class UtilityLedger extends StatefulWidget implements _DocumentHost {
  const UtilityLedger({
    super.key,
    required this.account,
    required this.api,
    required this.run,
    required this.picking,
    required this.cancel,
    required this.editable,
  });
  final UtilityAccount account;
  final bool editable;
  @override
  final Gateway api;
  @override
  final Future<T?> Function<T>(Future<T> Function(Session)) run;
  @override
  final ValueChanged<bool> picking;
  @override
  final ValueChanged<VoidCallback?> cancel;
  @override
  State<UtilityLedger> createState() => _LedgerState();
}

class _LedgerState extends State<UtilityLedger> {
  UtilityAccount get account => widget.account;
  List<UtilityReading>? readings;
  List<UtilityBill>? bills;
  bool? meter;
  bool form = false, uploading = false;
  String kind = 'PERIODIC', unit = 'KWH';
  String? file, corrects, note, intent, hash;
  int limit = 15;
  final inputs = <String, String>{};
  final dates = <String, DateTime>{};
  void reset() {
    inputs.clear();
    dates.clear();
    kind = 'PERIODIC';
    unit = 'KWH';
    corrects = file = note = null;
    uploading = false;
    form = false;
  }

  Future<void> open(bool reading, {String? message}) async {
    setState(() {
      reset();
      meter = reading;
      readings = null;
      bills = null;
      note = message;
      limit = 15;
    });
    if (reading) {
      final entries = await widget.run((s) => widget.api.readings(s, account));
      if (mounted) setState(() => readings = entries);
    } else {
      final entries = await widget.run(
        (s) => widget.api.utilityBills(s, account),
      );
      if (mounted) setState(() => bills = entries);
    }
  }

  String keyFor(Object payload) {
    final next = jsonEncode(payload);
    if (next != hash) {
      intent = widget.api.newIntent();
      hash = next;
    }
    return intent!;
  }

  Widget field(
    String name,
    String label, {
    bool number = false,
    String? initial,
    int? length,
  }) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 6),
    child: TextFormField(
      key: ValueKey(name),
      decoration: InputDecoration(labelText: label),
      maxLength: length,
      initialValue: initial,
      keyboardType: number
          ? const TextInputType.numberWithOptions(decimal: true)
          : TextInputType.text,
      onChanged: (v) => inputs[name] = v.trim(),
    ),
  );
  String day(String k) => dates[k]!.toIso8601String().substring(0, 10);
  Widget date(String key, String label) => OutlinedButton.icon(
    icon: const Icon(Icons.calendar_today_outlined),
    label: Text(
      dates[key] == null
          ? label
          : '$label · ${day(key)}${key == "at" ? " ${TimeOfDay.fromDateTime(dates[key]!).format(context)}" : ""}',
    ),
    onPressed: () async {
      var value = await showDatePicker(
        context: context,
        initialDate: dates[key] ?? DateTime.now(),
        firstDate: DateTime(1900),
        lastDate: DateTime(2200),
      );
      if (!mounted || value == null) return;
      if (key == 'at') {
        final time = await showTimePicker(
          context: context,
          initialTime: TimeOfDay.now(),
        );
        if (!mounted || time == null) return;
        value = value.add(Duration(hours: time.hour, minutes: time.minute));
      }
      final result = value;
      setState(() => dates[key] = result);
    },
  );
  Future<void> save() async {
    void warn(String text) => setState(() => note = text);
    if (uploading && file == null) {
      warn('Wait for a ready document or retry.');
      return;
    }
    if (meter == true) {
      final value = double.tryParse(inputs['value'] ?? '');
      final tenant = inputs['tenant'] ?? '';
      if (value == null || !value.isFinite || value < 0) {
        warn('Enter a non-negative meter value.');
        return;
      }
      if (kind.startsWith('MOVE_') && file == null) {
        warn('Attach a meter photo before saving.');
        return;
      }
      if (kind == 'CORRECTION' && corrects == null) {
        warn('Select the reading to correct.');
        return;
      }
      final draft = {
        'reading_type': kind,
        'unit': unit,
        'value': value,
        'media_id': ?file,
        'read_at': ?dates['at']?.toUtc().toIso8601String(),
        if (tenant.isNotEmpty) 'tenancy_id': tenant,
        if (kind == 'CORRECTION') 'corrects_id': corrects,
      };
      final saved = await widget.run(
        (s) => widget.api.recordReading(s, account, draft, keyFor(draft)),
      );
      if (mounted && saved != null) {
        hash = null;
        await open(true, message: 'Reading saved.');
      }
    } else {
      final currency = (inputs['currency'] ?? 'NGN').toUpperCase();
      final amount = leaseMinor(inputs['amount'] ?? '', currency);
      if (amount == null ||
          dates['start'] == null ||
          dates['end'] == null ||
          day('start').compareTo(day('end')) > 0) {
        warn('Check the dates, currency and amount.');
        return;
      }
      if (!await _confirmLease(
            context,
            'Save bill',
            '${account.provider} · ${formatAmount(currency, amount)}\n${day("start")} – ${day("end")}\nThis records a bill. No money moves.',
          ) ||
          !mounted) {
        return;
      }
      final draft = {
        'currency': currency,
        'period_start': day('start'),
        'period_end': day('end'),
        'amount_minor': amount,
        'bill_media_id': ?file,
      };
      final saved = await widget.run(
        (s) => widget.api.recordBill(s, account, draft, keyFor(draft)),
      );
      if (mounted && saved != null) {
        hash = null;
        await open(false, message: 'Bill saved.');
      }
    }
  }

  Future<void> act(UtilityBill b) async {
    final dispute = b.action == 'DISPUTE';
    final reason = inputs[b.id] ?? '';
    if (dispute && reason.isEmpty) {
      setState(() => note = 'Enter a reason for the dispute.');
      return;
    }
    if (!await _confirmLease(
          context,
          '${displayWords(b.action!)} bill',
          '${account.provider} · ${formatAmount(b.currency, b.amount)}\n${b.start} – ${b.end}\n${dispute ? "Preserve this allocation and dispute it.\n$reason" : "Apply current rule v${account.rule}. No money moves."}',
        ) ||
        !mounted) {
      return;
    }
    final result = await widget.run(
      (s) => widget.api.actOnBill(s, account, b, reason),
    );
    if (mounted && result != null) await open(false, message: 'Bill updated.');
  }

  @override
  Widget build(BuildContext context) {
    final reading = meter == true;
    final count = reading ? readings?.length : bills?.length;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Wrap(
          spacing: 8,
          children: [
            for (final option in [true, false])
              ChoiceChip(
                label: Text(option ? 'Meter readings' : 'Bills'),
                selected: meter == option,
                onSelected: (yes) {
                  if (yes) {
                    open(option);
                  } else {
                    setState(() {
                      reset();
                      meter = null;
                    });
                  }
                },
              ),
          ],
        ),
        if (meter != null) ...[
          if (note != null) Semantics(liveRegion: true, child: Text(note!)),
          if (count == null)
            TextButton(
              onPressed: () => open(reading),
              child: const Text('Reload records'),
            )
          else ...[
            if (widget.editable && account.status == 'ACTIVE')
              OutlinedButton(
                onPressed: () => setState(() {
                  if (form) {
                    reset();
                  } else {
                    form = true;
                  }
                }),
                child: Text(
                  form
                      ? 'Cancel entry'
                      : reading
                      ? 'Record reading'
                      : 'Record bill',
                ),
              ),
            if (form) ...[
              if (reading) ...[
                _Choice(
                  label: 'Reading type',
                  value: kind,
                  choices: readingTypes,
                  onChanged: (v) => setState(() => kind = v),
                ),
                if (kind == 'CORRECTION')
                  DropdownButtonFormField<String>(
                    decoration: const InputDecoration(
                      labelText: 'Correct reading',
                    ),
                    isExpanded: true,
                    initialValue: corrects,
                    items: [
                      for (final r in readings!)
                        DropdownMenuItem(
                          value: r.id,
                          child: Text('${r.date} · ${r.value} ${r.unit}'),
                        ),
                    ],
                    onChanged: (v) => corrects = v,
                  ),
                field('value', 'Meter value', number: true),
                _Choice(
                  label: 'Measurement',
                  value: unit,
                  choices: readingUnits,
                  onChanged: (v) => setState(() => unit = v),
                ),
                date('at', 'Reading time (defaults to now)'),
                field('tenant', 'Tenancy reference (optional)'),
              ] else ...[
                date('start', 'Period start'),
                date('end', 'Period end'),
                field('amount', 'Bill amount', number: true),
                field('currency', 'Bill currency', initial: 'NGN', length: 3),
              ],
              _AgreementFile(
                parent: widget,
                kind: reading ? 'METER_READING' : 'UTILITY_BILL',
                label: reading
                    ? 'Meter photo${kind.startsWith("MOVE_") ? " (required)" : ""}'
                    : 'Bill or receipt',
                ready: (id) => setState(() {
                  file = id;
                  uploading = true;
                }),
              ),
              FilledButton(
                onPressed: save,
                child: Text(reading ? 'Save reading' : 'Save bill'),
              ),
            ],
            if (count == 0)
              Text(reading ? 'No meter readings yet.' : 'No bills yet.'),
            if (reading)
              for (final r in readings!.take(limit))
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text('${r.value} ${r.unit} · ${displayWords(r.type)}'),
                  subtitle: Text(
                    '${DateTime.parse(r.date).toLocal()} · ${displayWords(r.party)}${r.media.isNotEmpty ? " · Photo attached" : ""}${r.corrects.isEmpty ? "" : "\nCorrects ${r.corrects}"}',
                  ),
                )
            else
              for (final b in bills!.take(limit)) ...[
                const Divider(),
                Text(
                  '${formatAmount(b.currency, b.amount)} · ${displayWords(b.status)}',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                Text(
                  '${b.start} – ${b.end}${b.file.isEmpty ? "" : " · Document attached"}',
                ),
                if (b.reason.isNotEmpty) Text('Dispute · ${b.reason}'),
                if (b.original.isNotEmpty) const Text('Original allocation'),
                for (final r in b.original)
                  Text('${r.party} · ${formatAmount(b.currency, r.amount)}'),
                if (b.rule != null) Text('Applied rule v${b.rule}'),
                for (final r in b.allocation)
                  Text('${r.party} · ${formatAmount(b.currency, r.amount)}'),
                if (widget.editable && b.action != null) ...[
                  if (b.action == 'DISPUTE')
                    field(b.id, 'Dispute reason', length: 1000),
                  if (account.rule == 0 && b.action != 'DISPUTE')
                    const Text('Set a rule before allocating this bill.')
                  else
                    OutlinedButton(
                      onPressed: () => act(b),
                      child: Text('${displayWords(b.action!)} bill'),
                    ),
                ],
              ],
            if (count > limit)
              TextButton(
                onPressed: () => setState(() => limit += 15),
                child: const Text('Show more'),
              ),
          ],
        ],
      ],
    );
  }
}
