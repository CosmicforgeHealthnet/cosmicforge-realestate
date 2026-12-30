part of 'owner_operations.dart';

class ServiceCharges extends StatefulWidget implements _DocumentHost {
  const ServiceCharges({
    super.key,
    required this.property,
    required this.api,
    required this.run,
    required this.picking,
    required this.cancel,
    required this.editable,
  });
  final String property;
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
  State<ServiceCharges> createState() => _ChargesState();
}

class _ChargesState extends State<ServiceCharges> {
  List<ServiceBudget>? budgets;
  ServiceBudget? selected;
  List<ChargeEntry>? items;
  String? message, prior, hash, intent;
  String kind = 'BILLED', category = '';
  int serial = 0, limit = 15;
  final inputs = <String, String>{};
  final lines = <int>[];
  final files = <String>[];
  bool editing = false, adding = false, pending = false;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  void clear() {
    inputs.clear();
    lines.clear();
    files.clear();
    pending = editing = adding = false;
    kind = 'BILLED';
    category = '';
    message = prior = null;
    limit = 15;
  }

  Future<void> load() async {
    setState(() {
      clear();
      selected = null;
      budgets = null;
    });
    final page = await widget.run(
      (s) => widget.api.budgets(s, widget.property),
    );
    if (mounted) setState(() => budgets = page);
  }

  Future<void> open(
    ServiceBudget row, {
    bool refresh = true,
    String? note,
  }) async {
    final b = refresh
        ? await widget.run((s) => widget.api.budget(s, widget.property, row.id))
        : row;
    if (!mounted || b == null) return;
    setState(() {
      clear();
      selected = b;
      items = null;
      message = note;
    });
    if (b.status == 'DRAFT') return;
    final list = await widget.run((s) => widget.api.chargeItems(s, b));
    if (mounted && selected == b) setState(() => items = list);
  }

  String keyFor(Object data) {
    final next = jsonEncode(data);
    if (hash != next) {
      hash = next;
      intent = widget.api.newIntent();
    }
    return intent!;
  }

  void warn(String value) => setState(() => message = value);
  void edit() {
    setState(() {
      clear();
      editing = true;
      final b = selected;
      inputs['currency'] = b?.currency ?? 'NGN';
      if (b == null) {
        lines.add(++serial);
        return;
      }
      inputs['from'] = b.start;
      inputs['to'] = b.end;
      final digits = NumberFormat.currency(
        name: b.currency,
        locale: 'en_NG',
      ).decimalDigits!;
      for (final l in b.lines) {
        lines.add(++serial);
        inputs['cat$serial'] = l.category;
        final value = l.expected.toString().padLeft(digits + 1, '0');
        inputs['amount$serial'] = digits == 0
            ? value
            : '${value.substring(0, value.length - digits)}.${value.substring(value.length - digits)}';
      }
    });
  }

  Widget field(
    String name,
    String label, {
    bool number = false,
    bool fixed = false,
    int? max,
  }) => Padding(
    padding: const EdgeInsets.only(bottom: 10),
    child: TextFormField(
      key: ValueKey(name),
      initialValue: inputs[name],
      readOnly: fixed,
      maxLength: max,
      keyboardType: number
          ? const TextInputType.numberWithOptions(decimal: true, signed: true)
          : TextInputType.text,
      decoration: InputDecoration(labelText: label, counterText: ''),
      onChanged: (v) => inputs[name] = v.trim(),
    ),
  );
  Widget date(String target, String title, {bool fixed = false}) =>
      OutlinedButton.icon(
        icon: const Icon(Icons.calendar_today_outlined),
        label: Text('$title · ${inputs[target] ?? "Select date"}'),
        onPressed: fixed
            ? null
            : () async {
                final result = await showDatePicker(
                  context: context,
                  initialDate:
                      DateTime.tryParse(inputs[target] ?? '') ?? DateTime.now(),
                  firstDate: DateTime(1900),
                  lastDate: DateTime(2200),
                );
                if (mounted && result != null) {
                  setState(
                    () => inputs[target] = result.toIso8601String().substring(
                      0,
                      10,
                    ),
                  );
                }
              },
      );
  Future<void> save() async {
    final currency = inputs['currency']!.toUpperCase(),
        start = inputs['from'],
        end = inputs['to'];
    if (start == null || end == null || start.compareTo(end) >= 0) {
      warn('Choose an end date after the start.');
      return;
    }
    final categories = <Map<String, dynamic>>[];
    final names = <String>{};
    for (final i in lines) {
      final category = (inputs['cat$i'] ?? '').toUpperCase().replaceAll(
        RegExp(r'\s+'),
        '_',
      );
      final amount = leaseMinor(inputs['amount$i'] ?? '', currency);
      if (!categoryPattern.hasMatch(category) ||
          !names.add(category) ||
          amount == null) {
        warn(
          'Use distinct category names with letters, digits or spaces. Check amounts and currency.',
        );
        return;
      }
      categories.add({'category': category, 'expected_minor': amount});
    }
    final draft = {
      'period_start': start,
      'period_end': end,
      'currency': currency,
      'categories': categories,
    };
    final result = await widget.run(
      (s) => widget.api.saveBudget(
        s,
        widget.property,
        selected,
        draft,
        keyFor(draft),
      ),
    );
    if (mounted && result != null) {
      hash = null;
      await open(result, refresh: false, note: 'Draft saved.');
    }
  }

  Future<void> advance(ServiceBudget b) async {
    final close = b.status == 'APPROVED';
    if (!await _confirmLease(
          context,
          close ? 'Close budget' : 'Approve budget',
          'Personal workspace · ${b.start} – ${b.end}\nExpected ${formatAmount(b.currency, b.expected)}\n${close ? "Close this budget and prevent further entries." : "Lock the categories and expected amounts."}',
        ) ||
        !mounted) {
      return;
    }
    final updated = await widget.run((s) => widget.api.advanceBudget(s, b));
    if (mounted && updated != null) {
      await open(updated, refresh: false, note: 'Budget updated.');
    }
  }

  Future<void> add(ServiceBudget b) async {
    final text = inputs['amount'] ?? '';
    final negative = text.startsWith('-');
    final n = leaseMinor(negative ? text.substring(1) : text, b.currency);
    final description = inputs['description'] ?? '';
    if (n == null ||
        n == 0 ||
        negative && kind != 'ADJUSTMENT' ||
        inputs['date'] == null ||
        description.isEmpty ||
        kind == 'ADJUSTMENT' && prior == null) {
      warn(
        'Check the amount, date and description. Adjustments need an original entry.',
      );
      return;
    }
    if (pending || files.isEmpty && ['ACTUAL', 'PAID'].contains(kind)) {
      warn('Add a ready invoice or receipt.');
      return;
    }
    final amount = negative ? -n : n;
    final entry = {
      'category': category,
      'item_type': kind,
      'description': description,
      'amount_minor': amount,
      'incurred_on': inputs['date'],
      'evidence_media_ids': [...files],
      if (kind == 'ADJUSTMENT') 'adjusts_id': prior,
    };
    if (!await _confirmLease(
          context,
          'Record item',
          '${displayWords(kind)} · ${displayWords(category)}\n${formatAmount(b.currency, amount)} · $description\nThis permanent record requires a separate adjustment to correct it. No payment is made.',
        ) ||
        !mounted) {
      return;
    }
    final result = await widget.run(
      (s) => widget.api.addCharge(s, b, entry, keyFor([b.id, entry])),
    );
    if (mounted && result != null) {
      hash = null;
      setState(() {
        clear();
        items = null;
        message = 'Item saved. Refresh the budget to see updated amounts.';
      });
      await open(b, note: 'Item recorded.');
    }
  }

  List<Widget> entryForm(ServiceBudget b) => [
    _Choice(
      label: 'Item type',
      choices: chargeKinds
          .where((v) => v != 'ADJUSTMENT' || items!.isNotEmpty)
          .toList(),
      value: kind,
      onChanged: (v) => setState(() => kind = v),
    ),
    if (kind == 'ADJUSTMENT')
      DropdownButtonFormField<String>(
        decoration: const InputDecoration(labelText: 'Original entry'),
        isExpanded: true,
        initialValue: prior,
        items: [
          for (final v in items!)
            DropdownMenuItem(
              value: v.id,
              child: Text(
                '${v.date} · ${v.description} · ${formatAmount(b.currency, v.amount)}',
              ),
            ),
        ],
        onChanged: (v) => prior = v,
      ),
    _Choice(
      label: 'Cost category',
      choices: b.lines.map((l) => l.category).toList(),
      value: category,
      onChanged: (v) => setState(() => category = v),
    ),
    field('amount', 'Item amount · ${b.currency}', number: true),
    date('date', 'Date incurred'),
    field('description', 'Item description', max: 500),
    for (final (i, id) in files.indexed)
      TextButton(
        onPressed: () => setState(() => files.remove(id)),
        child: Text('Remove attachment ${i + 1}'),
      ),
    if (files.length < 10)
      KeyedSubtree(
        key: ValueKey(files.length),
        child: _AgreementFile(
          parent: widget,
          kind: 'SERVICE_CHARGE',
          label: ['ACTUAL', 'PAID'].contains(kind)
              ? 'Invoice or receipt (required)'
              : 'Supporting document',
          ready: (id) => setState(() {
            pending = id == null;
            if (id != null && !files.contains(id)) files.add(id);
          }),
        ),
      ),
    FilledButton(onPressed: () => add(b), child: const Text('Record item')),
  ];
  @override
  Widget build(BuildContext context) {
    final b = selected;
    final style = Theme.of(context).textTheme.titleMedium;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text('Service charges', style: Theme.of(context).textTheme.titleLarge),
        const Text(
          'Compare expected costs with recorded items. Paid entries document receipts. They do not initiate or confirm a payment.',
        ),
        if (message != null) Semantics(liveRegion: true, child: Text(message!)),
        if (editing) ...[
          date('from', 'Budget start', fixed: b != null),
          date('to', 'Budget end'),
          field('currency', 'Budget currency', fixed: b != null, max: 3),
          for (final (i, k) in lines.indexed)
            Column(
              key: ValueKey(k),
              children: [
                field('cat$k', 'Category ${i + 1}', max: 64),
                field('amount$k', 'Expected amount ${i + 1}', number: true),
                if (lines.length > 1)
                  TextButton(
                    onPressed: () => setState(() => lines.remove(k)),
                    child: Text('Remove line ${i + 1}'),
                  ),
              ],
            ),
          if (lines.length < 50)
            OutlinedButton(
              onPressed: () => setState(() => lines.add(++serial)),
              child: const Text('Add category'),
            ),
          FilledButton(onPressed: save, child: const Text('Save draft budget')),
          TextButton(
            onPressed: () => setState(clear),
            child: const Text('Cancel edit'),
          ),
        ] else if (b == null) ...[
          if (widget.editable)
            FilledButton(onPressed: edit, child: const Text('New budget')),
          if (budgets == null)
            TextButton(onPressed: load, child: const Text('Reload budgets')),
          if (budgets?.isEmpty == true)
            const Text('No budget recorded for this property.'),
          for (final row in budgets?.take(limit) ?? <ServiceBudget>[])
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text('${row.start} – ${row.end}'),
              subtitle: Text(
                '${displayWords(row.status)} · ${formatAmount(row.currency, row.expected)}',
              ),
              trailing: const Icon(Icons.chevron_right),
              onTap: () => open(row),
            ),
          if ((budgets?.length ?? 0) > limit)
            TextButton(
              onPressed: () => setState(() => limit += 15),
              child: const Text('Show more budgets'),
            ),
        ] else ...[
          TextButton(onPressed: load, child: const Text('All budgets')),
          Text(
            '${b.start} – ${b.end} · ${displayWords(b.status)}',
            style: style,
          ),
          Text('Expected ${formatAmount(b.currency, b.expected)}'),
          for (final line in b.lines)
            ExpansionTile(
              tilePadding: EdgeInsets.zero,
              title: Text(displayWords(line.category)),
              subtitle: Text(
                'Expected ${formatAmount(b.currency, line.expected)}',
              ),
              expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                for (final v in {
                  'Actual': line.actual,
                  'Billed': line.billed,
                  'Paid': line.paid,
                  'Adjusted': line.adjusted,
                }.entries)
                  Text('${v.key} · ${formatAmount(b.currency, v.value)}'),
              ],
            ),
          if (b.status == 'DRAFT' && widget.editable)
            OutlinedButton(onPressed: edit, child: const Text('Edit budget')),
          if (b.status != 'DRAFT') ...[
            Text('Recorded items', style: style),
            if (items == null)
              TextButton(
                onPressed: () => open(b),
                child: const Text('Reload budget and items'),
              )
            else ...[
              if (items!.isEmpty) const Text('No items yet.'),
              for (final entry in items!.take(limit))
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text(
                    '${displayWords(entry.type)} · ${formatAmount(b.currency, entry.amount)}',
                  ),
                  subtitle: Text(
                    '${entry.date} · ${displayWords(entry.category)}\n${entry.description} · ${entry.files.length} attachments${entry.prior.isEmpty ? "" : "\nAdjusts ${entry.prior}"}',
                  ),
                ),
              if (items!.length > limit)
                TextButton(
                  onPressed: () => setState(() => limit += 15),
                  child: const Text('More items'),
                ),
              if (widget.editable &&
                  b.status == 'APPROVED' &&
                  b.lines.isNotEmpty) ...[
                OutlinedButton(
                  onPressed: () => setState(() {
                    final start = !adding;
                    clear();
                    adding = start;
                    category = b.lines.first.category;
                  }),
                  child: Text(adding ? 'Cancel entry' : 'Record budget item'),
                ),
                if (adding) ...entryForm(b),
              ],
            ],
          ],
          if (widget.editable &&
              !adding &&
              (b.status == 'DRAFT' || b.status == 'APPROVED' && items != null))
            FilledButton(
              onPressed: () => advance(b),
              child: Text(
                b.status == 'DRAFT' ? 'Approve budget' : 'Close budget',
              ),
            ),
        ],
      ],
    );
  }
}
