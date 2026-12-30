part of 'owner_operations.dart';

int? leaseMinor(String raw, String currency) {
  if (!RegExp(r'^[A-Z]{3}$').hasMatch(currency) ||
      !RegExp(r'^\d+(\.\d+)?$').hasMatch(raw)) {
    return null;
  }
  final places = NumberFormat.currency(
    name: currency,
    locale: 'en_NG',
  ).decimalDigits!;
  final p = raw.split('.');
  final fraction = p.length == 1 ? '' : p.last;
  if (fraction.length > places) return null;
  final v = int.tryParse(p.first + fraction.padRight(places, '0'));
  return v != null && v >= 0 && v <= 9007199254740991 ? v : null;
}

class _LeaseEditor extends StatefulWidget {
  const _LeaseEditor({required this.parent});
  final _AgreementControls parent;
  @override
  State<_LeaseEditor> createState() => _LeaseEditorState();
}

class _LeaseEditorState extends State<_LeaseEditor> {
  LeaseAgreement? get row => widget.parent.row;
  AgreementVersion? get rev => row?.revision;
  late String kind = row?.kind ?? leaseKinds.first;
  late String? document = rev?.document;
  late String? template = rev?.template;
  bool replacing = false;
  String? error;
  final values = <String, String>{};
  final clauses = <String>{};
  List<_LeaseInput>? templates;
  @override
  void initState() {
    super.initState();
    values.addAll({
      'country': 'NG',
      'currency': 'NGN',
      'frequency': 'MONTHLY',
      'due_day': '1',
      'rent_collection': 'OFF_PLATFORM',
      'deposit_handling': 'NONE',
      'service_charge_by': 'TENANT',
      'insurance_by': 'OWNER',
      'repairs_by': 'OWNER',
    });
    final saved = rev?.terms;
    if (saved != null) {
      for (final e in {
        ...saved,
        ...?(saved['commercial'] as _LeaseInput?),
      }.entries) {
        if (e.key == 'clauses') {
          clauses.addAll((e.value as List).cast<String>());
          continue;
        }
        if (e.key == 'commercial') continue;
        values[e.key] = e.key.endsWith('_minor')
            ? formatAmount(
                saved['currency'],
                e.value,
              ).split(' ').last.replaceAll(',', '')
            : e.value is List
            ? e.value.join('\n')
            : e.value.toString();
      }
    }
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  Future<void> load() async {
    final country = values['country']!.toUpperCase();
    if (!RegExp(r'^[A-Z]{2}$').hasMatch(country)) {
      setState(() => error = 'Enter a two-letter country code.');
      return;
    }
    final result = await widget.parent.run(
      (s) => widget.parent.api.agreementTemplates(s, country, kind),
    );
    if (mounted) {
      setState(() {
        templates = result;
        error = null;
      });
    }
  }

  Widget field(
    String name,
    String label, {
    bool number = false,
    bool multiline = false,
  }) => Padding(
    padding: const EdgeInsets.only(bottom: 14),
    child: TextFormField(
      key: ValueKey(name),
      initialValue: values[name],
      maxLines: multiline ? 4 : 1,
      keyboardType: number
          ? const TextInputType.numberWithOptions(decimal: true, signed: true)
          : multiline
          ? TextInputType.multiline
          : TextInputType.text,
      decoration: InputDecoration(labelText: label),
      onChanged: (v) {
        values[name] = v.trim();
        if (name == 'country') {
          setState(() {
            templates = null;
            template = null;
            clauses.clear();
          });
        }
      },
    ),
  );
  Widget choice(String name, String label, List<String> items) => _Choice(
    label: label,
    choices: items,
    value: values[name]!,
    onChanged: (v) => setState(() => values[name] = v),
  );
  Widget toggle(String name, String label) => SwitchListTile(
    contentPadding: EdgeInsets.zero,
    title: Text(label),
    value: values[name] == 'true',
    onChanged: (v) => setState(() => values[name] = v.toString()),
  );
  _LeaseInput? get selected =>
      templates?.where((r) => r['id'] == template).firstOrNull;
  List get options => selected?['clauses'] ?? [];
  void save() {
    final v = values;
    String? text(String k) => v[k]?.isNotEmpty == true ? v[k] : null;
    String require(String k) =>
        text(k) ??
        (throw FormatException('Enter ${displayWords(k).toLowerCase()}.'));
    int? number(String k, int max, {int min = 1, bool required = false}) {
      if (!required && text(k) == null) return null;
      final n = int.tryParse(require(k));
      if (n == null || n < min || n > max) {
        throw FormatException(
          '${displayWords(k)} must be between $min and $max.',
        );
      }
      return n;
    }

    final currency = v['currency']!.toUpperCase();
    int? amount(String k) {
      if (k != 'rent_minor' && text(k) == null) return null;
      final value = leaseMinor(require(k), currency);
      if (value == null || k == 'rent_minor' && value == 0) {
        throw FormatException(
          'Check ${displayWords(k.replaceFirst('_minor', ''))} and the currency.',
        );
      }
      return value;
    }

    List<String> lines(String k) =>
        v[k]
            ?.split('\n')
            .map((s) => s.trim())
            .where((s) => s.isNotEmpty)
            .toList() ??
        [];
    try {
      if (replacing && document == null) {
        throw const FormatException(
          'Wait for a ready document or select another file.',
        );
      }
      if ((template != null && selected == null) ||
          (rev?.template != null && template == null)) {
        throw const FormatException(
          'Load the templates and select an active one.',
        );
      }
      if (options.any(
        (c) => c['required'] == true && !clauses.contains(c['code']),
      )) {
        throw const FormatException('Review all required clauses.');
      }
      final date = require('start_date');
      if (DateTime.tryParse(date)?.toIso8601String().split('T').first != date) {
        throw const FormatException('Select a valid start date.');
      }
      final deposit = amount('deposit_minor');
      if ((deposit == null || deposit == 0) !=
          (v['deposit_handling'] == 'NONE')) {
        throw const FormatException('Check the deposit amount and handling.');
      }
      for (final name in ['unit_id', 'listing_id', 'customer_ref_id']) {
        if (text(name) != null && !uuidV7.hasMatch(text(name)!)) {
          throw FormatException('Check ${displayWords(name)}.');
        }
      }
      final terms = {
        'start_date': date,
        'term_months': number('term_months', 600, required: true),
        'currency': currency,
        'rent_minor': amount('rent_minor'),
        'frequency': v['frequency'],
        'due_day': number('due_day', 28, required: true),
        'rent_collection': v['rent_collection'],
        'deposit_handling': v['deposit_handling'],
        'deposit_minor': ?deposit,
        'deposit_release_days': ?number('deposit_release_days', 180),
        'recurring_fees_minor': ?amount('recurring_fees_minor'),
        'late_fee_minor': ?amount('late_fee_minor'),
        'late_fee_grace_days': ?number('late_fee_grace_days', 60, min: 0),
        'escalation_after_months': ?number('escalation_after_months', 600),
        'escalation_bps': ?number('escalation_bps', 10000, min: -10000),
        'rent_free_months': ?number('rent_free_months', 120),
        'clauses': clauses.toList(),
        'house_rules': lines('house_rules'),
        'special_conditions': lines('special_conditions'),
        'inventory_notes': ?text('inventory_notes'),
        if (kind == 'COMMERCIAL_LEASE' || rev?.terms['commercial'] != null)
          'commercial': {
            'permitted_use': require('permitted_use'),
            'fit_out_days': ?number('fit_out_days', 730),
            'break_after_months': ?number('break_after_months', 600),
            'break_notice_days': ?number('break_notice_days', 730),
            'parking_spaces': ?number('parking_spaces', 10000),
            for (final k in ['service_charge_by', 'insurance_by', 'repairs_by'])
              k: v[k],
            for (final k in ['subletting_allowed', 'signage_allowed'])
              k: v[k] == 'true',
          },
      };
      final input = {
        'terms': terms,
        'template_id': ?template,
        'document_media_id': ?document,
        if (row != null)
          'change_note': ?text('change_note')
        else ...{
          'agreement_kind': kind,
          'property_id': widget.parent.property,
          'unit_id': ?text('unit_id'),
          'listing_id': ?text('listing_id'),
          'tenant': {
            'display_name': require('tenant'),
            'customer_ref_id': ?text('customer_ref_id'),
            'signing_email': ?text('signing_email'),
          },
        },
      };
      setState(() => error = null);
      widget.parent.send(
        row == null ? AgreementAction.create : AgreementAction.edit,
        input,
      );
    } on FormatException catch (e) {
      setState(() => error = e.message);
    }
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      if (row == null) ...[
        _Choice(
          label: 'Agreement type',
          choices: leaseKinds,
          value: kind,
          onChanged: (v) {
            setState(() {
              kind = v;
              templates = null;
              template = null;
              clauses.clear();
            });
            load();
          },
        ),
        field('tenant', 'Tenant name'),
        field('signing_email', 'Signing email (optional)'),
        ExpansionTile(
          title: const Text('Existing references'),
          maintainState: true,
          children: [
            field('unit_id', 'Unit ID'),
            field('listing_id', 'Listing ID'),
            field('customer_ref_id', 'Marketplace customer ID'),
          ],
        ),
      ],
      Text('Rent and deposit', style: Theme.of(context).textTheme.titleLarge),
      OutlinedButton.icon(
        icon: const Icon(Icons.calendar_today_outlined),
        label: Text(values['start_date'] ?? 'Choose start date'),
        onPressed: () async {
          final date = await showDatePicker(
            context: context,
            initialDate:
                DateTime.tryParse(values['start_date'] ?? '') ?? DateTime.now(),
            firstDate: DateTime(1),
            lastDate: DateTime(9999, 12, 31),
          );
          if (mounted && date != null) {
            setState(
              () => values['start_date'] = date
                  .toIso8601String()
                  .split('T')
                  .first,
            );
          }
        },
      ),
      field('term_months', 'Term in months', number: true),
      field('currency', 'Currency code'),
      field('rent_minor', 'Rent per cycle', number: true),
      choice('frequency', 'Rent cycle', leaseFrequencies),
      field('due_day', 'Due day (1–28)', number: true),
      choice('rent_collection', 'Rent collection', [
        'OFF_PLATFORM',
        'PLATFORM',
      ]),
      choice('deposit_handling', 'Deposit handling', [
        'NONE',
        'OFF_PLATFORM',
        'PLATFORM',
      ]),
      field('deposit_minor', 'Deposit amount', number: true),
      ExpansionTile(
        maintainState: true,
        title: const Text('Fees and adjustments'),
        children: [
          for (final e in const {
            'recurring_fees_minor': 'Recurring fees per cycle',
            'deposit_release_days': 'Deposit release days',
            'late_fee_minor': 'Late fee',
            'late_fee_grace_days': 'Grace period in days',
            'escalation_after_months': 'Adjust after months',
            'escalation_bps': 'Change in basis points',
            'rent_free_months': 'Rent-free months',
          }.entries)
            field(e.key, e.value, number: true),
        ],
      ),
      if (kind == 'COMMERCIAL_LEASE' || rev?.terms['commercial'] != null) ...[
        field('permitted_use', 'Permitted use'),
        field('fit_out_days', 'Fit-out days', number: true),
        field('break_after_months', 'Break after months', number: true),
        field('break_notice_days', 'Break notice days', number: true),
        field('parking_spaces', 'Parking spaces', number: true),
        for (final k in ['service_charge_by', 'insurance_by', 'repairs_by'])
          choice(k, displayWords(k), ['OWNER', 'TENANT', 'SHARED']),
        toggle('subletting_allowed', 'Allow subletting'),
        toggle('signage_allowed', 'Allow signage'),
      ],
      field('house_rules', 'House rules, one per line', multiline: true),
      field('special_conditions', 'Conditions, one per line', multiline: true),
      field('inventory_notes', 'Inventory notes', multiline: true),
      Text('Agreement document', style: Theme.of(context).textTheme.titleLarge),
      const Text(
        'Select a template for the property jurisdiction and upload the completed agreement before sharing.',
      ),
      field('country', 'Template country code'),
      TextButton(onPressed: load, child: const Text('Load templates')),
      if (templates?.isEmpty == true)
        const Text('No active template for this agreement and country.'),
      for (final option in templates ?? <_LeaseInput>[])
        ListTile(
          selected: template == option['id'],
          title: Text("${option['title']} · v${option['version_no']}"),
          trailing: Icon(
            template == option['id']
                ? Icons.radio_button_checked
                : Icons.radio_button_off,
          ),
          onTap: () => setState(() {
            if (template != option['id']) clauses.clear();
            template = option['id'];
          }),
        ),
      for (final c in options)
        CheckboxListTile(
          value: clauses.contains(c['code']),
          title: Text(
            "${c['title']}${c['required'] == true ? ' · Required' : ''}",
          ),
          onChanged: (v) => setState(() {
            if (v == true) {
              clauses.add(c['code']);
            } else {
              clauses.remove(c['code']);
            }
          }),
        ),
      if (document != null) const Text('Document attached'),
      _AgreementFile(
        parent: widget.parent,
        label: 'Completed agreement',
        ready: (v) => setState(() {
          replacing = true;
          document = v;
        }),
      ),
      if (row != null) field('change_note', 'Version note'),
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
        child: Text(
          row == null ? 'Create agreement draft' : 'Save agreement version',
        ),
      ),
    ],
  );
}

class _PartyEditor extends StatefulWidget {
  const _PartyEditor({required this.row, required this.save});
  final LeaseAgreement row;
  final ValueChanged<List<_LeaseInput>> save;
  @override
  State<_PartyEditor> createState() => _PartyState();
}

class _PartyState extends State<_PartyEditor> {
  late final people = widget.row.people
      .map(
        (p) => <String, dynamic>{
          'participant_id': p['id'],
          for (final key in [
            'role',
            'party_domain',
            'display_name',
            'sign_required',
            'signing_email',
            'party_ref_id',
          ])
            key: ?p[key],
        },
      )
      .toList();
  final form = GlobalKey<FormState>();
  @override
  Widget build(BuildContext context) => Form(
    key: form,
    child: Column(
      children: [
        const Text(
          'Keep an owner-side signer and the primary tenant. Use the existing account reference for platform parties.',
        ),
        for (final p in people)
          Card(
            key: ObjectKey(p),
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                children: [
                  _Choice(
                    label: 'Role',
                    choices: leaseRoles,
                    value: p['role'],
                    onChanged: (v) => setState(() => p['role'] = v),
                  ),
                  _Choice(
                    label: 'Party account',
                    choices: leaseParties,
                    value: p['party_domain'],
                    onChanged: (v) => setState(() {
                      p['party_domain'] = v;
                      p.remove('party_ref_id');
                    }),
                  ),
                  for (final field in [
                    'display_name',
                    'signing_email',
                    if (p['party_domain'] != 'external') 'party_ref_id',
                  ])
                    TextFormField(
                      key: ValueKey(field + p['party_domain'].toString()),
                      initialValue: p[field],
                      decoration: InputDecoration(
                        labelText: displayWords(field),
                      ),
                      validator: (v) =>
                          field == 'party_ref_id' &&
                              !uuidV7.hasMatch(v?.trim() ?? '')
                          ? 'Enter the account reference'
                          : field == 'display_name' && (v ?? '').trim().isEmpty
                          ? 'Enter a name'
                          : null,
                      onChanged: (v) {
                        if (v.trim().isEmpty) {
                          p.remove(field);
                        } else {
                          p[field] = v.trim();
                        }
                      },
                    ),
                  CheckboxListTile(
                    value: p['sign_required'],
                    title: const Text('Signature required'),
                    onChanged: (v) => setState(() => p['sign_required'] = v),
                  ),
                  if (people.length > 2)
                    TextButton(
                      onPressed: () => setState(() => people.remove(p)),
                      child: const Text('Remove party'),
                    ),
                ],
              ),
            ),
          ),
        if (people.length < 20)
          OutlinedButton(
            onPressed: () => setState(
              () => people.add({
                'role': 'WITNESS',
                'party_domain': 'external',
                'sign_required': true,
              }),
            ),
            child: const Text('Add party'),
          ),
        FilledButton(
          onPressed: () {
            if (form.currentState!.validate()) widget.save(people);
          },
          child: const Text('Save parties'),
        ),
      ],
    ),
  );
}
