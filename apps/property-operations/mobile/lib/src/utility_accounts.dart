part of 'property_register.dart';

class _Utilities extends StatefulWidget {
  const _Utilities({required this.host});
  final _RegisterState host;
  @override
  State<_Utilities> createState() => _UtilitiesState();
}

enum _AccountView { accounts, details, rule }

class _UtilitiesState extends State<_Utilities> {
  _RegisterState get host => widget.host;
  List<UtilityAccount>? accounts;
  List<OwnerUnit>? units;
  UtilityAccount? account;
  final form = GlobalKey<FormState>();
  final fields = <String, String>{};
  _AccountView view = _AccountView.accounts;
  String type = utilityTypes.first,
      party = utilityParties.first,
      meter = meterTypes.first,
      unit = '',
      status = 'ACTIVE',
      method = allocationMethods.first;
  String? error, note;
  bool confirmed = false;
  int shown = 15, serial = 2;
  final keys = [1, 2];
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  Future<void> load([String? message]) async {
    setState(() {
      accounts = null;
      view = _AccountView.accounts;
      error = null;
      note = message;
    });
    final result = await host.action(
      (s) => host.api.utilityAccounts(s, host.id),
    );
    if (mounted) setState(() => accounts = result);
  }

  Future<void> edit(UtilityAccount? item, {bool rule = false}) async {
    if (item == null) {
      units = await host.action((s) => host.api.units(s, host.id, false));
      if (!mounted || units == null) return;
    }
    setState(() {
      view = rule ? _AccountView.rule : _AccountView.details;
      error = note = null;
      account = item;
      type = item?.type ?? utilityTypes.first;
      meter = item?.meter ?? meterTypes.first;
      party = item?.party ?? utilityParties.first;
      status = item?.status ?? 'ACTIVE';
      unit = item?.unit ?? '';
      method = allocationMethods.first;
      confirmed = false;
      keys
        ..clear()
        ..addAll([1, 2]);
      fields
        ..clear()
        ..addAll({
          'provider': item?.provider ?? '',
          'number': item?.number ?? '',
          'suffix': item?.suffix ?? '',
        });
    });
  }

  Widget field(
    String key,
    String label,
    int max, {
    bool required = false,
    bool integer = false,
  }) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 6),
    child: TextFormField(
      key: ValueKey(key),
      initialValue: fields[key],
      maxLength: max,
      keyboardType: integer ? TextInputType.number : TextInputType.text,
      decoration: InputDecoration(labelText: label, counterText: ''),
      onChanged: (v) => fields[key] = v.trim(),
      validator: (value) {
        final v = value?.trim() ?? '';
        if (required && v.isEmpty) return 'Enter $label';
        if (integer && (int.tryParse(v) ?? -1) < 0) {
          return 'Use a non-negative whole number';
        }
        if (key == 'suffix' && !UtilityAccount.validSuffix(v)) {
          return 'Use up to four letters or digits';
        }
        return null;
      },
    ),
  );
  Widget pick(
    String label,
    String current,
    List<String> items,
    ValueChanged<String> select, {
    Map<String, String>? names,
  }) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 6),
    child: DropdownButtonFormField<String>(
      key: ValueKey(label),
      initialValue: current,
      isExpanded: true,
      decoration: InputDecoration(labelText: label),
      items: [
        for (final v in items)
          DropdownMenuItem(value: v, child: Text(names?[v] ?? displayWords(v))),
      ],
      onChanged: (v) {
        if (v != null) setState(() => select(v));
      },
    ),
  );
  Future<void> save() async {
    if (host.busy || !form.currentState!.validate()) return;
    final a = account;
    if (view == _AccountView.rule) {
      if (a == null || !confirmed) return;
      final AllocationPlan plan;
      try {
        plan = AllocationPlan(method, [
          for (final k in keys)
            (
              party: fields['p$k']!,
              value: method == 'EQUAL' ? 0 : int.parse(fields['$method$k']!),
            ),
        ]);
      } on Problem {
        setState(
          () => error =
              'Use distinct parties and valid shares. Percentages must total 10,000 basis points.',
        );
        return;
      }
      final key = host.keyFor([a.id, a.rule, plan.body]);
      final next = await host.action(
        (s) => host.api.setUtilityRule(s, a, plan, key),
      );
      if (mounted && next != null) await load('Allocation rule v$next saved.');
      return;
    }
    final draft = <String, dynamic>{
      'utility_type': type,
      'provider_name': fields['provider'],
      'meter_type': meter,
      'responsibility': party,
      if (a == null && unit.isNotEmpty) 'unit_id': unit,
      if (a != null) 'status': status,
      if (fields['suffix']!.isNotEmpty) 'account_ref_last4': fields['suffix'],
      if (fields['number']!.isNotEmpty) 'meter_number': fields['number'],
    };
    final key = host.keyFor([a?.id, draft]);
    final saved = await host.action(
      (s) => host.api.saveUtility(s, host.id, a, draft, key),
    );
    if (mounted && saved != null) await load('Utility account saved.');
  }

  @override
  Widget build(BuildContext context) {
    final a = account;
    final options = {
      '': 'Whole property',
      for (final u in units ?? <OwnerUnit>[]) u.id: u.label,
    };
    final label = method == 'PERCENTAGE'
        ? 'Basis points'
        : method == 'FIXED'
        ? 'Amount in minor units'
        : 'Consumption units';
    return Form(
      key: form,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            view == _AccountView.accounts
                ? 'Utility accounts'
                : view == _AccountView.rule
                ? 'New allocation rule'
                : a == null
                ? 'Add utility'
                : 'Edit utility',
            style: Theme.of(context).textTheme.titleLarge,
          ),
          if (note != null) Semantics(liveRegion: true, child: Text(note!)),
          if (view == _AccountView.accounts) ...[
            const Text(
              'Manage meters, billing responsibility and the rules used to divide shared bills.',
            ),
            if (accounts == null && !host.busy)
              OutlinedButton(
                onPressed: load,
                child: const Text('Reload accounts'),
              ),
            if (accounts?.isEmpty == true)
              const Text('No utility accounts for this property yet.'),
            if (host.editable)
              FilledButton.icon(
                onPressed: () => edit(null),
                icon: const Icon(Icons.add),
                label: const Text('Add utility'),
              ),
            for (final row in accounts?.take(shown) ?? <UtilityAccount>[])
              ExpansionTile(
                key: ValueKey(row.id),
                tilePadding: EdgeInsets.zero,
                title: Text(row.provider),
                subtitle: Text(
                  '${displayWords(row.type)} · ${displayWords(row.status)}',
                ),
                expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Text(
                    '${displayWords(row.meter)} · ${displayWords(row.party)} responsibility',
                  ),
                  if (row.unit.isNotEmpty) SelectableText('Unit ${row.unit}'),
                  if (row.suffix.isNotEmpty)
                    Text('Account · ••••${row.suffix}'),
                  if (row.number.isNotEmpty) Text('Meter · ${row.number}'),
                  if (row.rule > 0) Text('Allocation v${row.rule}'),
                  UtilityLedger(
                    key: ValueKey(row.version),
                    account: row,
                    api: host.api,
                    run: host.action,
                    editable: host.editable,
                    picking: host.widget.picking ?? (_) {},
                    cancel: host.transferChanged,
                  ),
                  if (host.editable)
                    OutlinedButton(
                      onPressed: () => edit(row),
                      child: const Text('Edit utility'),
                    ),
                  if (host.editable && row.status == 'ACTIVE')
                    TextButton(
                      onPressed: () => edit(row, rule: true),
                      child: const Text('Set allocation rule'),
                    ),
                ],
              ),
            if ((accounts?.length ?? 0) > shown)
              TextButton(
                onPressed: () => setState(() => shown += 15),
                child: const Text('More accounts'),
              ),
          ] else ...[
            if (view == _AccountView.details) ...[
              if (a == null) ...[
                pick('Utility type', type, utilityTypes, (v) => type = v),
                pick(
                  'Service area',
                  unit,
                  options.keys.toList(),
                  (v) => unit = v,
                  names: options,
                ),
              ] else
                Text(
                  '${displayWords(type)} · ${unit.isEmpty ? 'Whole property' : unit}',
                ),
              field('provider', 'Provider name', 120, required: true),
              field('suffix', 'Last four account characters only', 4),
              pick('Meter type', meter, meterTypes, (v) => meter = v),
              field('number', 'Meter number', 64),
              pick(
                'Billing responsibility',
                party,
                utilityParties,
                (v) => party = v,
              ),
              if (a != null)
                pick('Account status', status, [
                  'ACTIVE',
                  'CLOSED',
                ], (v) => status = v),
            ] else ...[
              Text('${a!.provider} · ${displayWords(type)}'),
              pick('Allocation method', method, allocationMethods, (v) {
                method = v;
                confirmed = false;
              }),
              Text(switch (method) {
                'PERCENTAGE' =>
                  '100 basis points equals 1%. Enter 10,000 in total.',
                'FIXED' => 'Fixed shares must equal the bill in minor units.',
                'SUB_METER' =>
                  'Use readings in the same unit. The total must be positive.',
                _ => 'Each party receives an equal share.',
              }),
              if (method != 'FIXED')
                const Text('The first party receives any rounding remainder.'),
              for (final (i, k) in keys.indexed)
                Column(
                  key: ValueKey(k),
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    field('p$k', 'Party ${i + 1}', 64, required: true),
                    if (method != 'EQUAL')
                      field(
                        '$method$k',
                        '$label ${i + 1}',
                        16,
                        required: true,
                        integer: true,
                      ),
                    if (keys.length > 1)
                      TextButton(
                        onPressed: () => setState(() {
                          keys.remove(k);
                          confirmed = false;
                        }),
                        child: Text('Remove party ${i + 1}'),
                      ),
                  ],
                ),
              if (keys.length < 50)
                OutlinedButton(
                  onPressed: () => setState(() {
                    keys.add(++serial);
                    confirmed = false;
                  }),
                  child: const Text('Add party'),
                ),
              CheckboxListTile(
                value: confirmed,
                onChanged: (v) => setState(() => confirmed = v == true),
                title: const Text(
                  'Use this rule for new allocations and dispute resolutions.',
                ),
              ),
            ],
            if (error != null)
              Semantics(
                liveRegion: true,
                child: Text(
                  error!,
                  style: TextStyle(color: Theme.of(context).colorScheme.error),
                ),
              ),
            FilledButton(
              onPressed: view == _AccountView.rule && !confirmed ? null : save,
              child: Text(
                view == _AccountView.rule
                    ? 'Save allocation rule'
                    : 'Save utility',
              ),
            ),
            TextButton(
              onPressed: () => setState(() {
                view = _AccountView.accounts;
                error = null;
              }),
              child: const Text('Back to accounts'),
            ),
          ],
        ],
      ),
    );
  }
}
