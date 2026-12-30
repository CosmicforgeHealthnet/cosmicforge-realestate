part of 'main.dart';

class ManagerTotals extends StatelessWidget {
  const ManagerTotals(this.data, this.open, {super.key});
  final P056Result data;
  final void Function(int, String) open;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final dark = theme.brightness == Brightness.dark;
    final scale = MediaQuery.textScalerOf(context).scale(14) / 14;
    final metrics = [
      ('Mandates', data.mandates.total, Icons.apartment_outlined, 1, ''),
      ('Overdue', data.tasks.overdue, Icons.schedule_outlined, 2, 'overdue'),
      (
        'Approvals',
        data.approvals.pending,
        Icons.fact_check_outlined,
        3,
        'approvals',
      ),
      (
        'Sync issues',
        data.reconciliation.open,
        Icons.sync_problem_outlined,
        3,
        'sync',
      ),
    ];
    return LayoutBuilder(
      builder: (context, box) {
        final columns = box.maxWidth >= 680 * scale
            ? 4
            : box.maxWidth >= 260 * scale
            ? 2
            : 1;
        final width = (box.maxWidth - (columns - 1) * 10) / columns;
        return Padding(
          padding: const EdgeInsets.only(top: 16, bottom: 4),
          child: Wrap(
            spacing: 10,
            runSpacing: 10,
            children: [
              for (final (label, value, icon, tab, filter) in metrics)
                SizedBox(
                  width: width,
                  child: Builder(
                    builder: (context) {
                      final primary = tab == 1;
                      final alert =
                          value > 0 &&
                          (filter == 'overdue' || filter == 'sync');
                      final accent = primary
                          ? gold
                          : alert
                          ? (dark
                                ? const Color(0xffffb882)
                                : const Color(0xff9a430e))
                          : theme.colorScheme.primary;
                      final ink = primary ? ivory : theme.colorScheme.onSurface;
                      final amount = Text(
                        NumberFormat.decimalPattern().format(value),
                        style: TextStyle(
                          fontSize: 26,
                          fontWeight: FontWeight.w700,
                          color: ink,
                          height: 1.08,
                        ),
                      );
                      final text = Text(
                        label,
                        style: TextStyle(
                          color: ink,
                          fontWeight: FontWeight.w500,
                        ),
                      );
                      return Semantics(
                        button: true,
                        label: '$label, $value',
                        onTap: () => open(tab, filter),
                        excludeSemantics: true,
                        child: Card(
                          color: primary ? forest : theme.colorScheme.surface,
                          margin: EdgeInsets.zero,
                          clipBehavior: Clip.antiAlias,
                          child: InkWell(
                            onTap: () => open(tab, filter),
                            child: Padding(
                              padding: const EdgeInsets.symmetric(
                                horizontal: 14,
                                vertical: 12,
                              ),
                              child: columns == 1
                                  ? Wrap(
                                      alignment: WrapAlignment.spaceBetween,
                                      crossAxisAlignment:
                                          WrapCrossAlignment.center,
                                      spacing: 10,
                                      children: [text, amount],
                                    )
                                  : Column(
                                      crossAxisAlignment:
                                          CrossAxisAlignment.start,
                                      children: [
                                        Row(
                                          children: [
                                            Icon(icon, size: 22, color: accent),
                                            const Spacer(),
                                            Icon(
                                              Icons.north_east,
                                              size: 16,
                                              color: accent,
                                            ),
                                          ],
                                        ),
                                        const SizedBox(height: 8),
                                        amount,
                                        const SizedBox(height: 2),
                                        text,
                                      ],
                                    ),
                            ),
                          ),
                        ),
                      );
                    },
                  ),
                ),
            ],
          ),
        );
      },
    );
  }
}

const _homeLabels = {
  'MANDATES': 'Mandate health',
  'SCHEDULE': 'Schedule',
  'TASKS': 'Tasks by state',
  'WORKLOAD': 'Open work by assignee',
  'PERFORMANCE': 'Performance',
  'EARNINGS': 'Net earnings',
};
const _homeDefaults = P288Result({
  'sections': [
    'SCHEDULE',
    'MANDATES',
    'TASKS',
    'WORKLOAD',
    'PERFORMANCE',
    'EARNINGS',
  ],
  'density': 'COMFORTABLE',
  'compare': false,
  'days': 30,
  'revision': 0,
});

class _DashboardSections extends StatefulWidget {
  const _DashboardSections(
    this.sdk,
    this.firm,
    this.finance,
    this.panels, {
    super.key,
  });
  final ManagerClient sdk;
  final String? firm;
  final bool finance;
  final Map<String, Widget> Function(P288Result) panels;
  @override
  State<_DashboardSections> createState() => _DashboardSectionsState();
}

class _DashboardSectionsState extends State<_DashboardSections> {
  int epoch = 0;
  bool enabled(String k) =>
      widget.finance || !['PERFORMANCE', 'EARNINGS'].contains(k);
  @override
  Widget build(BuildContext context) => Load(
    () async {
      final data = await widget.sdk.p288(
        query: P288Query({'firm_id': ?widget.firm}),
      );
      if (data.sections == null || data.sections!.isEmpty) {
        throw const GatewayError(502, 'INVALID_PREFERENCES');
      }
      return data;
    },
    (pref) {
      final panels = widget.panels(pref);
      final dense = pref.density == 'COMPACT';
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Align(
            alignment: Alignment.centerLeft,
            child: TextButton.icon(
              onPressed: () async {
                final saved = await showModalBottomSheet<bool>(
                  context: context,
                  useSafeArea: true,
                  isScrollControlled: true,
                  showDragHandle: true,
                  builder: (context) => _DashboardSettings(
                    widget.sdk,
                    widget.firm,
                    pref,
                    enabled,
                  ),
                );
                if (saved == true && mounted) setState(() => epoch++);
              },
              icon: const Icon(Icons.tune),
              label: const Text('Customise dashboard'),
            ),
          ),
          ListTileTheme(
            data: ListTileTheme.of(context).copyWith(
              dense: dense,
              visualDensity: dense
                  ? VisualDensity.compact
                  : VisualDensity.standard,
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                for (final k in pref.sections!)
                  if (enabled(k) && panels[k] != null)
                    KeyedSubtree(key: ValueKey(k), child: panels[k]!),
              ],
            ),
          ),
        ],
      );
    },
    key: ValueKey(epoch),
  );
}

class _DashboardSettings extends StatefulWidget {
  const _DashboardSettings(this.sdk, this.firm, this.current, this.enabled);
  final ManagerClient sdk;
  final String? firm;
  final P288Result current;
  final bool Function(String) enabled;
  @override
  State<_DashboardSettings> createState() => _DashboardSettingsState();
}

class _DashboardSettingsState extends State<_DashboardSettings> {
  late List<String> order = widget.current.sections!;
  late bool compact = widget.current.density == 'COMPACT',
      compare = widget.current.compare;
  late int days = widget.current.days;
  String? error;
  String? last;
  String key = intent();
  bool busy = false;
  Future<void> save() async {
    if (busy || !order.any(widget.enabled)) return;
    setState(() {
      busy = true;
      error = null;
    });
    final body = {
      'revision': widget.current.revision,
      'density': compact ? 'COMPACT' : 'COMFORTABLE',
      'sections': order,
      'days': days,
      'compare': compare,
    };
    final fingerprint = body.toString();
    if (last != fingerprint) {
      key = intent();
      last = fingerprint;
    }
    try {
      await widget.sdk.p289(
        query: P289Query({'firm_id': ?widget.firm}),
        body: P289Body(body),
        key: key,
      );
      if (mounted) Navigator.pop(context, true);
    } catch (e) {
      if (mounted) {
        setState(() {
          busy = false;
          error = describe(e);
        });
      }
    }
  }

  void shift(String k, int delta) => setState(() {
    final list = order.where(widget.enabled).toList();
    final i = list.indexOf(k);
    list.insert(i + delta, list.removeAt(i));
    order = [...list, ...order.where((s) => !widget.enabled(s))];
  });
  @override
  Widget build(BuildContext context) {
    final visible = order.where(widget.enabled).toList();
    return SafeArea(
      child: AbsorbPointer(
        absorbing: busy,
        child: ListView(
          shrinkWrap: true,
          padding: const EdgeInsets.all(16),
          children: [
            Text(
              'Customise dashboard',
              style: Theme.of(context).textTheme.headlineSmall,
            ),
            const Text(
              'Alerts and totals stay visible. Choose at least one section.',
            ),
            for (final k in [
              ...visible,
              ..._homeLabels.keys.where(
                (v) => widget.enabled(v) && !order.contains(v),
              ),
            ])
              Row(
                children: [
                  Expanded(
                    child: CheckboxListTile(
                      contentPadding: EdgeInsets.zero,
                      controlAffinity: ListTileControlAffinity.leading,
                      title: Text(_homeLabels[k]!),
                      value: visible.contains(k),
                      onChanged: (v) => setState(() {
                        if (v == true) {
                          order.add(k);
                        } else {
                          order.remove(k);
                        }
                      }),
                    ),
                  ),
                  if (visible.contains(k)) ...[
                    IconButton(
                      tooltip: 'Move ${_homeLabels[k]} up',
                      onPressed: visible.first == k ? null : () => shift(k, -1),
                      icon: const Icon(Icons.arrow_upward),
                    ),
                    IconButton(
                      tooltip: 'Move ${_homeLabels[k]} down',
                      onPressed: visible.last == k ? null : () => shift(k, 1),
                      icon: const Icon(Icons.arrow_downward),
                    ),
                  ],
                ],
              ),
            SwitchListTile(
              title: const Text('Compact display'),
              value: compact,
              onChanged: (v) => setState(() => compact = v),
            ),
            if (widget.enabled('PERFORMANCE')) ...[
              const Text('Default reporting window'),
              Wrap(
                spacing: 6,
                children: [
                  for (final n in [7, 30, 90, 365])
                    ChoiceChip(
                      label: Text('$n days'),
                      selected: n == days,
                      onSelected: (_) => setState(() => days = n),
                    ),
                ],
              ),
              SwitchListTile(
                title: const Text('Compare periods by default'),
                value: compare,
                onChanged: (v) => setState(() => compare = v),
              ),
            ],
            if (error != null) Semantics(liveRegion: true, child: Text(error!)),
            FilledButton(
              onPressed: visible.isEmpty || busy ? null : save,
              child: Text(busy ? 'Saving…' : 'Save dashboard'),
            ),
            TextButton(
              onPressed: () => setState(() {
                order = _homeDefaults.sections!;
                compact = false;
                days = 30;
                compare = false;
              }),
              child: const Text('Restore defaults'),
            ),
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('Cancel'),
            ),
          ],
        ),
      ),
    );
  }
}

Widget _workCounts(
  String name,
  Json values,
  void Function(String) open, {
  String? user,
  Json names = const {},
}) {
  final rows = values.entries.where((v) => v.value is int).toList()
    ..sort((a, b) => (b.value as int).compareTo(a.value as int));
  final total = rows.fold<int>(0, (sum, v) => sum + (v.value as int));
  return Card(
    child: ExpansionTile(
      title: Text(name),
      children: [
        if (rows.isEmpty) const ListTile(title: Text('No recorded work.')),
        for (final row in rows)
          ListTile(
            title: Text(
              user == null
                  ? title(row.key)
                  : row.key == user
                  ? 'You'
                  : row.key == 'unassigned'
                  ? 'Unassigned'
                  : names[row.key] as String? ??
                        'Member · ${row.key.length > 6 ? row.key.substring(row.key.length - 6) : row.key}',
            ),
            trailing: Text('${row.value}'),
            subtitle: total == 0
                ? null
                : LinearProgressIndicator(value: row.value / total),
            onTap: () => open(row.key),
          ),
      ],
    ),
  );
}
