part of 'property_register.dart';

class _Facilities extends StatefulWidget {
  const _Facilities({required this.host});
  final _RegisterState host;
  @override
  State<_Facilities> createState() => _FacilityState();
}

class _FacilityState extends State<_Facilities> {
  _RegisterState get host => widget.host;
  FacilityArea area = FacilityArea.equipment;
  List<FacilityRecord>? rows;
  List<OwnerUnit> units = [];
  List<FacilityRecord> assets = [];
  FacilityRecord? current;
  bool editing = false;
  int limit = 15;
  String filter = '';
  String? message;
  final values = <String, String>{};
  final form = GlobalKey<FormState>();
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load(area);
    });
  }

  Future<void> load(FacilityArea tab, {String? result}) async {
    setState(() {
      area = tab;
      editing = false;
      current = null;
      limit = 15;
      rows = null;
      filter = '';
      message = result;
    });
    final list = await host.action((s) => host.api.facilities(s, host.id, tab));
    if (mounted) setState(() => rows = list);
  }

  Future<void> edit({FacilityRecord? row, FacilityRecord? link}) async {
    final section = link == null ? area : FacilityArea.schedules;
    if (section == FacilityArea.equipment) {
      final list = await host.action((s) => host.api.units(s, host.id, false));
      if (!mounted || list == null) return;
      units = list;
    } else if (section == FacilityArea.schedules && row == null) {
      final list = await host.action(
        (s) => host.api.facilities(s, host.id, FacilityArea.equipment),
      );
      if (!mounted || list == null) return;
      assets = list.where((e) => e.status == 'ACTIVE').toList();
      if (link != null && !assets.any((v) => v.id == link.id)) {
        setState(() => message = 'This asset changed. Reload the register.');
        return;
      }
    }
    setState(() {
      area = section;
      current = row;
      editing = true;
      message = null;
      values.clear();
      values.addAll({
        'status': 'ACTIVE',
        'priority': 'NORMAL',
        'interval_days': link?.raw['service_interval_days']?.toString() ?? '90',
        'lead_days': '7',
      });
      if (link != null) {
        values.addAll({
          'asset_id': link.id,
          'category': link.category,
          'title': 'Service ${link.label}',
        });
      }
      if (row != null) {
        for (final e in row.raw.entries) {
          if (e.value != null) values[e.key] = e.value.toString();
        }
      }
      if (area == FacilityArea.reports) values['status'] = '';
    });
  }

  String val(String name) => values[name] ?? '';
  Widget input(
    String name,
    String label, {
    bool optional = false,
    bool code = false,
    int max = 80,
    int? minDay,
    int maxDay = 3650,
  }) => TextFormField(
    key: ValueKey(name),
    initialValue: val(name),
    maxLength: minDay == null ? max : 4,
    decoration: InputDecoration(labelText: label),
    keyboardType: minDay == null ? TextInputType.text : TextInputType.number,
    onChanged: (s) => values[name] = s.trim(),
    validator: (s) {
      final v = (s ?? '').trim();
      if (v.isEmpty) return optional ? null : 'Enter $label';
      if (code && !RegExp(r'^[A-Z][A-Z0-9_]{1,39}$').hasMatch(normalize(v))) {
        return 'Use a category such as WATER_PUMP.';
      }
      if (minDay != null) {
        final n = int.tryParse(v);
        if (n == null || n < minDay || n > maxDay) {
          return 'Enter $minDay to $maxDay days.';
        }
      }
      return null;
    },
  );
  String normalize(String s) => s.toUpperCase().replaceAll(RegExp(' +'), '_');
  Widget choices(String name, String label, Map<String, String> opts) =>
      DropdownButtonFormField<String>(
        key: ValueKey(name),
        isExpanded: true,
        initialValue: opts.containsKey(val(name)) ? val(name) : null,
        decoration: InputDecoration(labelText: label),
        items: [
          for (final option in opts.entries)
            DropdownMenuItem(
              value: option.key,
              child: Text(option.value, overflow: TextOverflow.ellipsis),
            ),
        ],
        onChanged: (s) => setState(() => values[name] = s ?? ''),
        validator: (v) => v == null ? 'Choose $label' : null,
      );
  Widget date(String name, String label, {bool optional = true}) => Row(
    children: [
      Expanded(
        child: OutlinedButton(
          onPressed: () async {
            final d = await showDatePicker(
              context: context,
              initialDate: DateTime.tryParse(val(name)) ?? DateTime.now(),
              firstDate: DateTime(1),
              lastDate: DateTime(9999, 12, 31),
            );
            if (mounted && d != null) {
              setState(
                () => values[name] = d.toIso8601String().substring(0, 10),
              );
            }
          },
          child: Text(
            val(name).isEmpty ? 'Set $label' : '$label · ${val(name)}',
          ),
        ),
      ),
      if (optional && val(name).isNotEmpty)
        IconButton(
          tooltip: 'Clear $label',
          onPressed: () => setState(() => values.remove(name)),
          icon: const Icon(Icons.clear),
        ),
    ],
  );
  Future<void> submit() async {
    final old = current;
    if (!form.currentState!.validate()) return;
    if (area == FacilityArea.schedules && val('next_due_on').isEmpty) {
      setState(() => message = 'Choose a due date.');
      return;
    }
    final data = <String, dynamic>{};
    switch (area) {
      case FacilityArea.equipment:
        data.addAll({
          'name': val('name'),
          'asset_type': normalize(val('asset_type')),
          'status': val('status'),
          for (final k in [
            'make',
            'model',
            'serial_number',
            'installed_on',
            'warranty_until',
            'last_serviced_on',
            'unit_id',
          ])
            if (val(k).isNotEmpty) k: val(k),
          if (val('service_interval_days').isNotEmpty)
            'service_interval_days': int.parse(val('service_interval_days')),
        });
      case FacilityArea.schedules:
        data.addAll({
          'title': val('title'),
          'interval_days': int.parse(val('interval_days')),
          'lead_days': int.parse(val('lead_days')),
          'priority': val('priority'),
          if (old == null) ...{
            'first_due_on': val('next_due_on'),
            'category': normalize(val('category')),
            if (val('asset_id').isNotEmpty) 'asset_id': val('asset_id'),
          } else ...{
            'next_due_on': val('next_due_on'),
            'status': val('status'),
          },
        });
      case FacilityArea.reports:
        data['status'] = val('status');
    }
    if (old != null) {
      final ok = await showDialog<bool>(
        context: context,
        builder: (ctx) => AlertDialog(
          title: Text('Update ${old.label}?'),
          content: SingleChildScrollView(
            child: Text(
              area == FacilityArea.schedules && val('status') == 'RETIRED'
                  ? 'Retiring this schedule is permanent.'
                  : 'Save changes with status ${displayWords(val("status"))}?',
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx, false),
              child: const Text('Go back'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Confirm changes'),
            ),
          ],
        ),
      );
      if (ok != true || !mounted) return;
    }
    final result = await host.action(
      (s) => host.api.saveFacility(
        s,
        host.id,
        area,
        data,
        intent: old == null ? host.keyFor([area.name, data]) : null,
        before: old,
      ),
    );
    if (!mounted || result == null) return;
    host.fingerprint = null;
    await load(area, result: 'Saved · ${result.label}');
  }

  List<Widget> fields() => [
    if (area == FacilityArea.equipment) ...[
      input('name', 'Asset name', max: 120),
      input('asset_type', 'Asset type', code: true, max: 40),
      choices('unit_id', 'Location', {
        '': 'Whole property',
        if (val('unit_id').isNotEmpty)
          val('unit_id'): 'Current unit · ${val("unit_id")}',
        for (final u in units) u.id: u.label,
      }),
      input('make', 'Manufacturer', optional: true),
      input('model', 'Model', optional: true),
      input('serial_number', 'Serial number', optional: true),
      date('installed_on', 'Installation date'),
      date('last_serviced_on', 'Last service'),
      date('warranty_until', 'Warranty until'),
      input(
        'service_interval_days',
        'Service interval in days',
        optional: true,
        minDay: 1,
      ),
      choices('status', 'Asset status', {
        'ACTIVE': 'Active',
        'RETIRED': 'Retired',
      }),
    ] else if (area == FacilityArea.schedules) ...[
      input('title', 'Task title', max: 120),
      if (current == null) ...[
        choices('asset_id', 'Scheduled asset', {
          '': 'Whole property',
          for (final a in assets) a.id: a.label,
        }),
        input('category', 'Maintenance category', max: 40, code: true),
      ],
      date('next_due_on', 'Next due date', optional: false),
      input('interval_days', 'Repeat every (days)', minDay: 1),
      input(
        'lead_days',
        'Days of notice',
        minDay: current == null ? 1 : 0,
        maxDay: 90,
      ),
      choices('priority', 'Task priority', {
        'NORMAL': 'Normal',
        'HIGH': 'High',
        'LOW': 'Low',
      }),
      if (current != null)
        choices('status', 'Schedule status', {
          'ACTIVE': 'Active',
          'PAUSED': 'Paused',
          'RETIRED': 'Retire permanently',
        }),
    ] else ...[
      Text(current!.label),
      Text(val('note')),
      choices('status', 'Report decision', {
        if (current!.status != 'ACKNOWLEDGED') 'ACKNOWLEDGED': 'Acknowledge',
        'CLOSED': 'Close report',
      }),
    ],
    if (message != null) Semantics(liveRegion: true, child: Text(message!)),
    FilledButton(
      onPressed: submit,
      child: Text(switch (area) {
        FacilityArea.equipment => 'Save asset',
        FacilityArea.schedules => 'Save schedule',
        FacilityArea.reports => 'Save decision',
      }),
    ),
    TextButton(onPressed: () => load(area), child: const Text('Cancel')),
  ];
  Widget entry(FacilityRecord row) {
    final data = row.raw;
    return ExpansionTile(
      key: ValueKey(row.id),
      tilePadding: EdgeInsets.zero,
      title: Text(row.label),
      subtitle: Text(
        '${displayWords(row.category)} · ${displayWords(row.status)}',
      ),
      expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (area == FacilityArea.equipment) ...[
          for (final k in [
            'unit_id',
            'make',
            'model',
            'serial_number',
            'installed_on',
            'last_serviced_on',
            'next_service_due',
            'warranty_until',
            'service_interval_days',
          ])
            if (data[k] != null)
              Text('${displayWords(k.toUpperCase())} · ${data[k]}'),
          if (host.editable && row.status == 'ACTIVE')
            FilledButton(
              onPressed: () => edit(link: row),
              child: const Text('Schedule service'),
            ),
        ] else if (area == FacilityArea.schedules) ...[
          Text(
            'Next due ${data["next_due_on"]} · Every ${data["interval_days"]} days',
          ),
          Text(
            '${displayWords(data["priority"])} priority · ${data["lead_days"]} days’ notice',
          ),
          if (data['asset_id'] != null) Text('Asset · ${data["asset_id"]}'),
          if (data['last_generated_on'] != null)
            Text('Last request · ${data["last_generated_on"]}'),
        ] else ...[
          Text(
            '${displayWords(data["kind"])} · ${displayWords(data["reported_via"])}',
          ),
          Text(
            '${data["created_at"]} · ${data["evidence_media_ids"]?.length ?? 0} evidence files',
          ),
        ],
        if (host.editable && row.canChange)
          OutlinedButton(
            onPressed: () => edit(row: row),
            child: Text(switch (area) {
              FacilityArea.equipment => 'Edit asset',
              FacilityArea.schedules => 'Edit schedule',
              FacilityArea.reports => 'Review report',
            }),
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final visible = rows
        ?.where(
          (v) => '${v.label} ${v.category}'.toLowerCase().contains(filter),
        )
        .toList();
    return Form(
      key: form,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(area.label, style: Theme.of(context).textTheme.titleLarge),
          if (editing)
            ...fields()
          else ...[
            Wrap(
              spacing: 8,
              children: [
                for (final a in FacilityArea.values)
                  ChoiceChip(
                    label: Text(a.label),
                    selected: a == area,
                    onSelected: (_) => load(a),
                  ),
              ],
            ),
            if (message != null)
              Semantics(liveRegion: true, child: Text(message!)),
            if (area == FacilityArea.schedules)
              const Text(
                'Schedules create requests without authorising work or payment.',
              ),
            if (area == FacilityArea.reports)
              const Text(
                'Reports do not establish ownership, boundaries or lease terms.',
              ),
            if (host.editable && area != FacilityArea.reports)
              FilledButton(
                onPressed: () => edit(),
                child: Text(
                  area == FacilityArea.equipment
                      ? 'Register asset'
                      : 'New schedule',
                ),
              ),
            if (rows == null && !host.busy)
              OutlinedButton(
                onPressed: () => load(area),
                child: const Text('Reload records'),
              ),
            if (rows?.isNotEmpty == true)
              TextField(
                key: ValueKey(area),
                decoration: const InputDecoration(
                  labelText: 'Filter these records',
                  prefixIcon: Icon(Icons.search),
                ),
                onChanged: (s) => setState(() {
                  filter = s.toLowerCase().trim();
                  limit = 15;
                }),
              ),
            if (visible != null) ...[
              if (visible.isEmpty)
                Text(
                  filter.isEmpty
                      ? 'No records for this property yet.'
                      : 'No matching records.',
                ),
              for (final row in visible.take(limit)) entry(row),
              if (visible.length > limit)
                TextButton(
                  onPressed: () => setState(() => limit += 15),
                  child: const Text('Show more records'),
                ),
            ],
          ],
        ],
      ),
    );
  }
}
