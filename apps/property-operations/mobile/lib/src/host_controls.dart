part of 'owner_operations.dart';

class _HostControls extends StatefulWidget {
  const _HostControls({
    super.key,
    required this.api,
    required this.run,
    required this.listing,
    this.currency,
  });
  final Gateway api;
  final _RunLease run;
  final OwnerListing listing;
  final String? currency;
  @override
  State<_HostControls> createState() => _HostState();
}

class _HostState extends State<_HostControls> {
  HostTab? tab;
  int version = 0, serial = 0;
  bool ready = false, instant = false, verify = true, saving = false;
  final fields = <String, String>{};
  final lines = <int>[];
  List<_LeaseInput> days = [];
  DateTime month = DateTime(DateTime.now().year, DateTime.now().month);
  String? notice, error, intent, fingerprint;
  String get currency => widget.currency ?? '';
  String value(String k) => fields[k] ?? '';
  String amount(int n) {
    final digits = NumberFormat.currency(
      name: currency,
      locale: 'en_NG',
    ).decimalDigits!;
    final raw = n.toString().padLeft(digits + 1, '0');
    return digits == 0
        ? raw
        : '${raw.substring(0, raw.length - digits)}.${raw.substring(raw.length - digits)}';
  }

  Future<void> read(HostTab next, {String? saved}) async {
    setState(() {
      ready = false;
      tab = next;
      lines.clear();
      fields.clear();
      error = null;
      notice = saved;
      serial = 0;
    });
    if (next == HostTab.rates && currency.isEmpty) {
      setState(
        () => error =
            'Set the base price to establish a currency, then reopen nightly rates.',
      );
      return;
    }
    final calendar = next == HostTab.calendar;
    final result = await widget.run(
      (s) => widget.api.hostData(
        s,
        widget.listing,
        next,
        from: calendar ? _stayDate(month) : null,
        to: calendar
            ? _stayDate(DateTime(month.year, month.month + 1, 0))
            : null,
      ),
    );
    if (!mounted || result == null) return;
    setState(() {
      ready = true;
      if (calendar) {
        days = (result['data'] as List).cast<_LeaseInput>();
        fields['status'] = 'BLOCKED';
        fields['from'] = fields['to'] = _stayDate(month);
      } else if (next == HostTab.settings) {
        version = result['version'];
        final settings = result['settings'] as _LeaseInput;
        fields.addAll({
          'min_nights': '1',
          'max_nights': '30',
          'damage_claim_window_hours': '48',
          'turnover_buffer_days': '0',
        });
        for (final e in settings.entries) {
          if (e.value is String || e.value is int) {
            fields[e.key] = e.value.toString();
          }
        }
        instant = settings['instant_book'] == true;
        verify = settings['guest_verification_required'] != false;
        fields['rules'] = (settings['house_rules'] ?? []).join('\n');
        if (currency.isEmpty &&
            (settings['add_ons'] as List?)?.isNotEmpty == true) {
          ready = false;
          error =
              'Reload base pricing before editing rules with priced add-ons.';
          return;
        }
        for (final row in settings['add_ons'] ?? []) {
          add(row);
        }
      } else {
        for (final row in result['data']) {
          add(row);
        }
      }
    });
  }

  void add([_LeaseInput? row]) {
    final i = serial++;
    lines.add(i);
    if (tab == HostTab.settings) fields['per$i'] = 'STAY';
    if (row != null) {
      for (final e in row.entries) {
        if (e.value == null) continue;
        fields['${e.key}$i'] = e.key.endsWith('_minor')
            ? amount(e.value)
            : e.value.toString();
      }
    }
  }

  Widget field(
    String k,
    String label, {
    bool number = false,
    bool multi = false,
    int max = 80,
  }) => TextFormField(
    key: ValueKey(k),
    initialValue: value(k),
    decoration: InputDecoration(labelText: label),
    maxLength: max,
    maxLines: multi ? 4 : 1,
    keyboardType: number
        ? const TextInputType.numberWithOptions(decimal: true)
        : multi
        ? TextInputType.multiline
        : TextInputType.text,
    onChanged: (v) => fields[k] = v.trim(),
  );
  Widget choice(String k, String label, List<String> items) =>
      DropdownButtonFormField<String>(
        key: ValueKey(k),
        isExpanded: true,
        initialValue: items.contains(value(k)) ? value(k) : null,
        decoration: InputDecoration(labelText: label),
        items: [
          for (final v in items)
            DropdownMenuItem(value: v, child: Text(displayWords(v))),
        ],
        onChanged: (s) => setState(() => fields[k] = s ?? ''),
      );
  Widget date(String k, String label) => OutlinedButton(
    onPressed: () async {
      final d = await showDatePicker(
        context: context,
        initialDate: DateTime.tryParse(value(k)) ?? DateTime.now(),
        firstDate: DateTime(1),
        lastDate: DateTime(9999, 12, 31),
      );
      if (mounted && d != null) setState(() => fields[k] = _stayDate(d));
    },
    child: Text('$label · ${value(k).isEmpty ? "Choose date" : value(k)}'),
  );
  Widget time(String k, String label) => OutlinedButton(
    onPressed: () async {
      final v = value(k).split(':');
      final initial = v.length == 2
          ? TimeOfDay(hour: int.parse(v.first), minute: int.parse(v.last))
          : TimeOfDay.now();
      final d = await showTimePicker(context: context, initialTime: initial);
      if (mounted && d != null) {
        setState(
          () => fields[k] =
              '${d.hour.toString().padLeft(2, "0")}:${d.minute.toString().padLeft(2, "0")}',
        );
      }
    },
    child: Text('$label · ${value(k).isEmpty ? "Choose time" : value(k)}'),
  );
  String need(String k) {
    if (value(k).isEmpty) {
      throw FormatException('Complete ${k.replaceAll("_", " ")}.');
    }
    return value(k);
  }

  int number(String k, int low, int high) {
    final n = int.tryParse(need(k));
    if (n == null || n < low || n > high) {
      throw FormatException(
        'Enter $low to $high for ${k.replaceAll("_", " ")}.',
      );
    }
    return n;
  }

  int minor(String k) {
    final v = leaseMinor(need(k), currency);
    if (v == null || v <= 0) {
      throw FormatException('Enter a positive price in $currency.');
    }
    return v;
  }

  _LeaseInput draft() {
    switch (tab!) {
      case HostTab.settings:
        final min = number('min_nights', 1, 365);
        final rules = _stayLines(value('rules'));
        if (rules.length > 30) {
          throw const FormatException('Use up to 30 house rules.');
        }
        return {
          'min_nights': min,
          'max_nights': number('max_nights', min, 365),
          'max_guests': number('max_guests', 1, 100),
          'check_in_time': need('check_in_time'),
          'check_out_time': need('check_out_time'),
          'instant_book': instant,
          'guest_verification_required': verify,
          'payment_collection': need('payment_collection'),
          'cancellation_policy': need('cancellation_policy'),
          'house_rules': rules,
          'damage_claim_window_hours': number(
            'damage_claim_window_hours',
            1,
            720,
          ),
          'turnover_buffer_days': number('turnover_buffer_days', 0, 3),
          if (value('external_calendar_ref').isNotEmpty)
            'external_calendar_ref': value('external_calendar_ref'),
          'add_ons': [
            for (final i in lines)
              {
                'label': need('label$i'),
                'code': need('code$i'),
                'amount_minor': minor('amount_minor$i'),
                'per': need('per$i'),
              },
          ],
        };
      case HostTab.calendar:
        if (need('from').compareTo(need('to')) > 0) {
          throw const FormatException(
            'Choose an end date on or after the first night.',
          );
        }
        return {
          'ranges': [
            {'from': need('from'), 'to': need('to'), 'status': need('status')},
          ],
        };
      case HostTab.rates:
        final rates = <_LeaseInput>[
          for (final i in lines)
            {
              'start_date': need('start_date$i'),
              'end_date': need('end_date$i'),
              'nightly_rate_minor': minor('nightly_rate_minor$i'),
              if (value('min_nights$i').isNotEmpty)
                'min_nights': number('min_nights$i', 1, 365),
              if (value('label$i').isNotEmpty) 'label': value('label$i'),
            },
        ]..sort((a, b) => a['start_date'].compareTo(b['start_date']));
        String last = '';
        for (final row in rates) {
          if (last.compareTo(row['start_date']) >= 0 ||
              row['start_date'].compareTo(row['end_date']) > 0) {
            throw const FormatException(
              'Use ordered, non-overlapping rate dates.',
            );
          }
          last = row['end_date'];
        }
        return {'rates': rates};
    }
  }

  String get title => switch (tab!) {
    HostTab.settings => 'Save stay rules',
    HostTab.rates => 'Replace date rates',
    HostTab.calendar => 'Update inventory',
  };
  Future<void> save() async {
    if (saving || !ready) return;
    setState(() {
      saving = true;
      error = notice = null;
    });
    try {
      final data = draft();
      final summary = switch (tab!) {
        HostTab.settings =>
          'Review guest limits, verification and ${displayWords(value("payment_collection"))} collection.',
        HostTab.rates =>
          'Replace all date rates with ${lines.length} periods. Existing bookings keep their prices.',
        HostTab.calendar =>
          '${displayWords(value("status"))} · ${value("from")} to ${value("to")} inclusive. Existing holds or bookings prevent this update.',
      };
      if (!await _confirmLease(
            context,
            title,
            '${widget.listing.title}\n$summary',
          ) ||
          !mounted) {
        return;
      }
      final hash = jsonEncode([widget.listing.id, tab!.name, version, data]);
      if (hash != fingerprint) {
        intent = widget.api.newIntent();
        fingerprint = hash;
      }
      final result = await widget.run(
        (s) => widget.api.hostData(
          s,
          widget.listing,
          tab!,
          draft: data,
          version: tab == HostTab.settings ? version : null,
          intent: tab == HostTab.settings ? null : intent,
        ),
      );
      if (!mounted || result == null) return;
      fingerprint = null;
      await read(tab!, saved: 'Stay settings updated.');
    } on FormatException catch (e) {
      if (mounted) setState(() => error = e.message);
    } finally {
      if (mounted) setState(() => saving = false);
    }
  }

  List<Widget> rules() => [
    field('max_guests', 'Guest limit', number: true, max: 3),
    field('min_nights', 'Shortest stay', number: true, max: 3),
    field('max_nights', 'Longest stay', number: true, max: 3),
    time('check_in_time', 'Arrival time'),
    time('check_out_time', 'Departure time'),
    SwitchListTile(
      title: const Text('Allow instant booking'),
      value: instant,
      onChanged: (v) => setState(() => instant = v),
    ),
    SwitchListTile(
      title: const Text('Require verified primary guest'),
      value: verify,
      onChanged: (v) => setState(() => verify = v),
    ),
    choice('payment_collection', 'Stay collection', [
      'OFF_PLATFORM',
      'PLATFORM',
    ]),
    choice('cancellation_policy', 'Cancellation policy', [
      'FLEXIBLE',
      'MODERATE',
      'STRICT',
      'NON_REFUNDABLE',
    ]),
    field('turnover_buffer_days', 'Turnover days', number: true, max: 1),
    field(
      'damage_claim_window_hours',
      'Damage claim window in hours',
      number: true,
      max: 3,
    ),
    field('rules', 'House rules, one per line', multi: true, max: 4000),
    field(
      'external_calendar_ref',
      'Calendar reference (active provider required)',
      max: 500,
    ),
  ];
  List<Widget> prices(bool extra) => [
    for (final i in lines)
      Column(
        key: ValueKey(i),
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const Divider(),
          field('label$i', extra ? 'Service name' : 'Rate name'),
          if (extra) ...[
            field('code$i', 'Service code', max: 40),
            field(
              'amount_minor$i',
              'Add-on price ($currency)',
              number: true,
              max: 18,
            ),
            choice('per$i', 'Per', ['STAY', 'NIGHT', 'GUEST']),
          ] else ...[
            date('start_date$i', 'Rate starts'),
            date('end_date$i', 'Last rate night'),
            field(
              'nightly_rate_minor$i',
              'Nightly price ($currency)',
              number: true,
              max: 18,
            ),
            field(
              'min_nights$i',
              'Minimum stay (optional)',
              number: true,
              max: 3,
            ),
          ],
          TextButton(
            onPressed: () => setState(() => lines.remove(i)),
            child: Text(extra ? 'Remove add-on' : 'Remove rate'),
          ),
        ],
      ),
    if (currency.isNotEmpty && lines.length < (extra ? 20 : 200))
      OutlinedButton(
        onPressed: () => setState(() => add()),
        child: Text(extra ? 'Add a service' : 'Add date rate'),
      ),
  ];
  List<Widget> calendar() => [
    Row(
      children: [
        IconButton(
          tooltip: 'Previous month',
          onPressed: () {
            month = DateTime(month.year, month.month - 1);
            read(HostTab.calendar);
          },
          icon: const Icon(Icons.chevron_left),
        ),
        Expanded(
          child: Text(
            MaterialLocalizations.of(context).formatMonthYear(month),
            textAlign: TextAlign.center,
          ),
        ),
        IconButton(
          tooltip: 'Next month',
          onPressed: () {
            month = DateTime(month.year, month.month + 1);
            read(HostTab.calendar);
          },
          icon: const Icon(Icons.chevron_right),
        ),
      ],
    ),
    Row(
      children: [
        for (final v in ['M', 'T', 'W', 'T', 'F', 'S', 'S'])
          Expanded(child: Center(child: Text(v))),
      ],
    ),
    for (int i = 1 - month.weekday; i < days.length; i += 7)
      Row(
        children: [
          for (int j = i; j < i + 7; j++)
            Expanded(
              child: j < 0 || j >= days.length
                  ? const SizedBox.shrink()
                  : dayCell(days[j]),
            ),
        ],
      ),
    const Text('✓ Available · × Blocked · H Held · B Booked'),
    date('from', 'First night'),
    date('to', 'Last night included'),
    choice('status', 'Availability change', ['BLOCKED', 'AVAILABLE']),
  ];
  Widget dayCell(_LeaseInput d) {
    final key = d['day'] as String, status = d['status'] as String;
    final mark = switch (status) {
      'AVAILABLE' => '✓',
      'BLOCKED' => '×',
      'HOLD' => 'H',
      _ => 'B',
    };
    return Semantics(
      label: '$key ${displayWords(status)}',
      child: TextButton(
        style: TextButton.styleFrom(
          padding: EdgeInsets.zero,
          backgroundColor: key == value('from')
              ? Theme.of(context).colorScheme.secondaryContainer
              : null,
        ),
        onPressed: ['AVAILABLE', 'BLOCKED'].contains(status)
            ? () => setState(() => fields['from'] = fields['to'] = key)
            : null,
        child: Text('${key.substring(8)}\n$mark', textAlign: TextAlign.center),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Text(
        'Short-let operations',
        style: Theme.of(context).textTheme.titleLarge,
      ),
      Wrap(
        spacing: 8,
        children: [
          for (final area in HostTab.values)
            ChoiceChip(
              label: Text(area.label),
              selected: tab == area,
              onSelected: saving ? null : (_) => read(area),
            ),
        ],
      ),
      if (notice != null) Text(notice!),
      if (!ready && error != null)
        Semantics(liveRegion: true, child: Text(error!)),
      if (ready) ...[
        if (tab == HostTab.calendar)
          ...calendar()
        else if (tab == HostTab.rates && currency.isEmpty)
          const Text('Set the base price to establish a currency.')
        else ...[
          if (tab == HostTab.settings) ...rules(),
          ...prices(tab == HostTab.settings),
        ],
        if (error != null) Semantics(liveRegion: true, child: Text(error!)),
        if (tab != HostTab.rates || currency.isNotEmpty)
          FilledButton(onPressed: saving ? null : save, child: Text(title)),
      ],
    ],
  );
}
