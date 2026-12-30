part of 'owner_operations.dart';

class _ListingMarket extends StatefulWidget {
  const _ListingMarket({required this.controls, required this.close});
  final _ListingControls controls;
  final VoidCallback close;
  @override
  State<_ListingMarket> createState() => _ListingMarketState();
}

class _ListingMarketState extends State<_ListingMarket> {
  _ListingControls get c => widget.controls;
  OwnerListing get row => c.record;
  Gateway get api => c.api;
  bool get open => !['ARCHIVED', 'WITHDRAWN'].contains(row.status);
  final note = TextEditingController();
  late final term = TextEditingController(
    text: (row.details['min_term_months'] ?? 12).toString(),
  );
  final keys = <bool, String>{};
  String? start, end, arrival, departure, state, message;
  MarketWindow? window;
  ListingEstimate? cost;
  List<MarketVersion>? versions, prices;
  int section = 0;
  int limit = 15;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  @override
  void dispose() {
    note.dispose();
    term.dispose();
    super.dispose();
  }

  Future<void> load() async {
    final data = await c.run((s) => api.window(s, row));
    if (!mounted || data == null) return;
    showWindow(data);
  }

  void showWindow(MarketWindow data) {
    setState(() {
      window = data;
      start = data.start;
      end = data.end;
      state = data.choices.contains(data.status) ? data.status : null;
      note.text = data.note;
      message = null;
    });
  }

  Future<void> save(MarketWindow a) async {
    if (state == null) {
      setState(() => message = 'Choose a new market status.');
      return;
    }
    if (start != null && end != null && start!.compareTo(end!) > 0) {
      setState(
        () => message = 'Choose an end date on or after the start date.',
      );
      return;
    }
    final data = await c.run(
      (s) => api.window(
        s,
        row,
        version: a.version,
        value: a.input(state!, start, end, note.text),
      ),
    );
    if (!mounted || data == null) return;
    showWindow(data);
    setState(() => message = 'Availability recorded');
    c.refresh();
  }

  Future<void> command(bool copy) async {
    final result = await c.run(
      (s) => api.marketCommand(
        s,
        row,
        keys.putIfAbsent(copy, api.newIntent),
        copy: copy,
      ),
    );
    if (!mounted || result == null) return;
    keys.remove(copy);
    widget.close();
    c.updated(result);
  }

  Future<void> calculate() async {
    final scenario = <String, dynamic>{};
    setState(() {
      cost = null;
      message = null;
    });
    if (row.type == 'SHORT_LET') {
      if (arrival == null ||
          departure == null ||
          arrival!.compareTo(departure!) >= 0) {
        setState(() => message = 'Choose an arrival and a later departure.');
        return;
      }
      scenario.addAll({
        'check_in': '${arrival}T00:00:00Z',
        'check_out': '${departure}T00:00:00Z',
      });
    } else if (row.type != 'SALE') {
      final months = int.tryParse(term.text);
      if (months == null || months < 1 || months > 600) {
        setState(() => message = 'Enter a term from 1 to 600 months.');
        return;
      }
      scenario['term_months'] = months;
    }
    final data = await c.run((s) => api.estimate(s, row, scenario));
    if (mounted && data != null) setState(() => cost = data);
  }

  Future<void> history(bool pricing) async {
    final data = await c.run((s) => api.revisions(s, row, pricing: pricing));
    if (!mounted || data == null) return;
    setState(() {
      if (pricing) {
        prices = data;
      } else {
        versions = data;
      }
    });
  }

  Widget day(String label, String? value, ValueChanged<String?> change) {
    return ListTile(
      contentPadding: EdgeInsets.zero,
      title: Text(label),
      subtitle: Text(value ?? 'Choose date'),
      leading: const Icon(Icons.calendar_today_outlined),
      trailing: value == null
          ? null
          : IconButton(
              tooltip: 'Clear $label',
              icon: const Icon(Icons.clear),
              onPressed: () => setState(() {
                cost = null;
                change(null);
              }),
            ),
      onTap: () async {
        final initial = DateTime.tryParse(value ?? '') ?? DateTime.now();
        final selected = await showDatePicker(
          context: context,
          initialDate: initial,
          firstDate: DateTime(initial.year - 100),
          lastDate: DateTime(initial.year + 150),
        );
        if (!mounted || selected == null) return;
        setState(() {
          cost = null;
          change(selected.toIso8601String().split('T').first);
        });
      },
    );
  }

  String local(DateTime t) =>
      '${MaterialLocalizations.of(context).formatMediumDate(t)} · ${TimeOfDay.fromDateTime(t).format(context)}';
  List<Widget> availability(MarketWindow a) => [
    Text(displayWords(a.status), style: Theme.of(context).textTheme.titleLarge),
    if (a.confirmed != null) Text('Last confirmed · ${local(a.confirmed!)}'),
    if (a.due != null) Text('Confirm by ${local(a.due!)}'),
    if (row.type == 'SHORT_LET')
      const Text(
        'These settings affect the listing. Individual nights have separate calendar controls.',
      ),
    const SizedBox(height: 16),
    if (open && a.choices.isNotEmpty) ...[
      DropdownButtonFormField<String>(
        key: ValueKey(a.version),
        initialValue: state,
        decoration: const InputDecoration(labelText: 'Market status'),
        isExpanded: true,
        items: [
          for (final s in a.choices)
            DropdownMenuItem(value: s, child: Text(displayWords(s))),
        ],
        onChanged: (v) => setState(() => state = v),
      ),
      day('Available from', start, (v) => start = v),
      day('Available until', end, (v) => end = v),
      TextField(
        controller: note,
        maxLength: 500,
        decoration: const InputDecoration(labelText: 'Availability note'),
      ),
      const Text(
        'Saving confirms availability. Off market, sold or occupied can pause publication. An occupied home can stay listed with a future start date.',
      ),
      FilledButton(
        onPressed: () => save(a),
        child: const Text('Save availability'),
      ),
    ] else ...[
      if (start != null) Text('From $start'),
      if (end != null) Text('Until $end'),
      Text(a.note),
    ],
    if (open && a.canConfirm) ...[
      const Divider(height: 32),
      const Text(
        'Confirm saved details without edits. This may republish a listing paused for a missed check.',
      ),
      OutlinedButton(
        onPressed: () => command(false),
        child: const Text('Confirm saved availability'),
      ),
    ],
  ];
  List<Widget> timeline(List<MarketVersion>? rows, bool pricing) => [
    OutlinedButton(
      onPressed: () => history(pricing),
      child: Text(pricing ? 'Load price history' : 'Load published versions'),
    ),
    if (rows != null) ...[
      if (rows.isEmpty) const Text('No versions yet.'),
      for (final v in rows.take(limit))
        ExpansionTile(
          title: Text('Version ${v.number} · ${displayWords(v.label)}'),
          subtitle: Text(local(v.created)),
          children: [
            if (pricing) ...[
              Text(
                '${formatAmount(v.currency, v.amount!)} · ${displayWords(v.text)}',
              ),
              Text('Deposit · ${formatAmount(v.currency, v.deposit!)}'),
              if (v.active) const Text('Active'),
              if (v.accepted) const Text('Accepted'),
            ] else ...[
              Text(v.text),
              Text(v.description),
            ],
          ],
        ),
      if (rows.length > limit)
        TextButton(
          onPressed: () => setState(() => limit += 15),
          child: const Text('Show more versions'),
        ),
    ],
  ];
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Align(
        alignment: AlignmentDirectional.centerStart,
        child: TextButton.icon(
          onPressed: widget.close,
          icon: const Icon(Icons.arrow_back),
          label: const Text('Back to editor'),
        ),
      ),
      Wrap(
        spacing: 8,
        children: [
          for (final item in [
            'Availability',
            'Customer cost',
            'History',
            'Copy listing',
          ].indexed)
            ChoiceChip(
              label: Text(item.$2),
              selected: section == item.$1,
              onSelected: (_) => setState(() {
                section = item.$1;
                message = null;
              }),
            ),
        ],
      ),
      const SizedBox(height: 16),
      if (message != null) Semantics(liveRegion: true, child: Text(message!)),
      if (section == 0) ...[
        if (window == null)
          OutlinedButton(
            onPressed: load,
            child: const Text('Reload availability'),
          )
        else
          ...availability(window!),
      ] else if (section == 1) ...[
        if (row.type == 'SHORT_LET') ...[
          day('Arrival', arrival, (v) => arrival = v),
          day('Departure', departure, (v) => departure = v),
        ] else if (row.type != 'SALE')
          TextField(
            controller: term,
            keyboardType: TextInputType.number,
            onChanged: (_) => setState(() => cost = null),
            decoration: const InputDecoration(labelText: 'Term in months'),
          ),
        FilledButton(
          onPressed: calculate,
          child: const Text('Calculate customer cost'),
        ),
        if (cost != null) ..._priceBreakdown(context, cost!),
      ] else if (section == 2) ...[
        ...timeline(versions, false),
        ...timeline(prices, true),
      ] else ...[
        const Text(
          'Start another draft for this property with the saved description, photos and price. The original listing stays unchanged.',
        ),
        FilledButton(
          onPressed: () => command(true),
          child: const Text('Create draft copy'),
        ),
      ],
    ],
  );
}

List<Widget> _priceBreakdown(
  BuildContext context,
  ListingEstimate e, {
  bool offer = false,
}) {
  String amount(int n) => formatAmount(e.currency, n);
  return [
    Text(
      'Due upfront · ${amount(e.upfront)}',
      style: Theme.of(context).textTheme.titleLarge,
    ),
    for (final i in e.items)
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text('${i.label} · ${amount(i.amount)}'),
        subtitle: Text(
          '${displayWords(i.timing)} · ${displayWords(i.payee)}${i.refundable ? ' · Refundable' : ''}',
        ),
      ),
    Text(
      'Recurring per cycle · ${amount(e.recurring)} · ${displayWords(e.cycle)}',
    ),
    Text('Refundable · ${amount(e.refundable)}'),
    Text('Term excluding refundable deposits · ${amount(e.total)}'),
    for (final i in e.optional)
      Text('Optional extra · ${i.label} · ${amount(i.amount)}'),
    for (final text in e.assumptions) Text(text),
    Text(
      offer
          ? 'Offer price reference ${e.reference}'
          : 'Estimate only · Price reference ${e.reference}',
      style: Theme.of(context).textTheme.bodySmall,
    ),
  ];
}
