import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'gateway.dart';
import 'portfolio_home.dart' show formatAmount;
import 'session_controller.dart';

class RegisteredRecords extends StatefulWidget {
  const RegisteredRecords({
    super.key,
    required this.api,
    required this.scope,
    required this.session,
    required this.close,
  });
  final Gateway api;
  final PassportScope scope;
  final SessionController session;
  final VoidCallback close;
  @override
  State<RegisteredRecords> createState() => _RegisteredRecordsState();
}

class _RegisteredRecordsState extends State<RegisteredRecords> {
  RegisterSection section = RegisterSection.ownership;
  bool busy = false, archived = false;
  String? account;
  final pages = <String>[];
  RegisteredPage? data;
  final scroll = ScrollController();
  @override
  void dispose() {
    scroll.dispose();
    super.dispose();
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  Future<void> load() async {
    if (busy) return;
    final w = widget.scope.access.workspace;
    setState(() {
      busy = true;
      data = null;
    });
    await widget.session.waitUntilIdle();
    if (!mounted || widget.session.current != w) return;
    final result = await widget.session.scopedRequest(
      w,
      (s) => widget.api.registerRows(
        s,
        widget.scope,
        section,
        archived: archived,
        account: account,
        cursor: pages.lastOrNull,
      ),
    );
    if (!mounted || widget.session.current != w) return;
    setState(() {
      busy = false;
      data = result;
    });
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  void show(RegisterSection v, [String? id]) {
    if (busy) return;
    section = v;
    account = id;
    archived = false;
    pages.clear();
    load();
  }

  String date(dynamic time) {
    final v = DateTime.tryParse('$time');
    return v == null ? '' : DateFormat.yMMMd().add_jm().format(v.toLocal());
  }

  Widget tile(InboxRow r) {
    final id = r['id'] as String;
    String name = r[section.nameKey];
    final state = r[section.statusKey]
        .toString()
        .replaceAll('_', ' ')
        .toLowerCase();
    if (section == RegisterSection.ownership) {
      name = '${r["current"] ? "Primary" : "Previous"} · $name';
    }
    if (section == RegisterSection.readings) name = '${r["value"]} $name';
    if (section == RegisterSection.bills) name = '$name – ${r["period_end"]}';
    final notes = switch (section) {
      RegisterSection.ownership => [
        if (r['verified_at'] != null) 'Reviewed ${date(r["verified_at"])}',
        if (r['expires_at'] != null) 'Expires ${date(r["expires_at"])}',
      ],
      RegisterSection.history => [date(r['occurred_at'])],
      RegisterSection.parcels => [
        r['title_type'],
        r['zoning'],
        if (r['area_sqm'] != null) '${r["area_sqm"]} m²',
      ],
      RegisterSection.assets => [
        r['asset_type'],
        if (r['next_service_due'] != null)
          'Service due ${r["next_service_due"]}',
        if (r['warranty_until'] != null) 'Warranty to ${r["warranty_until"]}',
      ],
      RegisterSection.units => [
        r['unit_type'],
        if (r['floor_number'] != null) 'Floor ${r["floor_number"]}',
        if (r['floor_area_sqm'] != null) '${r["floor_area_sqm"]} m²',
      ],
      RegisterSection.observations => [
        r['kind'],
        r['category'],
        date(r['created_at']),
      ],
      RegisterSection.utilities => [
        r['utility_type'],
        r['meter_type'],
        r['responsibility'],
      ],
      RegisterSection.schedules => [
        r['priority'],
        'Due ${r["next_due_on"]}',
        'Every ${r["interval_days"]} days',
      ],
      RegisterSection.readings => [
        date(r['read_at']),
        'Account …${r["utility_account_id"].substring(28)}',
      ],
      RegisterSection.bills => [
        formatAmount(r['currency'], r['amount_minor']),
        'Account …${r["utility_account_id"].substring(28)}',
      ],
    };
    return ExpansionTile(
      key: ValueKey(id),
      tilePadding: EdgeInsets.zero,
      title: Text(name),
      subtitle: Text([state, ...notes.whereType<String>()].join(' · ')),
      children: [
        SelectableText('Record reference · $id'),
        if (section == RegisterSection.utilities)
          Wrap(
            children: [
              TextButton(
                onPressed: () => show(RegisterSection.readings, id),
                child: Text('Readings for $name'),
              ),
              TextButton(
                onPressed: () => show(RegisterSection.bills, id),
                child: Text('Bills for $name'),
              ),
            ],
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final row = data;
    return RefreshIndicator(
      onRefresh: load,
      child: ListView.builder(
        controller: scroll,
        padding: const EdgeInsets.fromLTRB(20, 12, 20, 60),
        physics: const AlwaysScrollableScrollPhysics(),
        itemCount: (row?.items.length ?? 0) + 2,
        itemBuilder: (context, index) {
          if (index == 0) {
            return Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                TextButton.icon(
                  onPressed: busy ? null : widget.close,
                  icon: const Icon(Icons.arrow_back),
                  label: const Text('Back to passport'),
                ),
                Text(
                  widget.scope.place.label,
                  style: Theme.of(context).textTheme.headlineSmall,
                ),
                SelectableText(
                  'Workspace reference · ${widget.scope.place.canonical}',
                ),
                const SizedBox(height: 16),
                DropdownButtonFormField<RegisterSection>(
                  key: ValueKey(section),
                  initialValue: section,
                  isExpanded: true,
                  decoration: const InputDecoration(
                    labelText: 'Registered property records',
                  ),
                  items: [
                    for (final s in RegisterSection.values)
                      DropdownMenuItem(value: s, child: Text(s.title)),
                  ],
                  onChanged: busy
                      ? null
                      : (s) {
                          if (s != null) show(s);
                        },
                ),
                if (section == RegisterSection.ownership)
                  const Text(
                    'Reviews apply to the evidence submitted and do not guarantee legal title.',
                  ),
                if (account != null)
                  TextButton(
                    onPressed: busy ? null : () => show(section),
                    child: const Text('All accounts'),
                  ),
                if (section == RegisterSection.units ||
                    section == RegisterSection.assets)
                  CheckboxListTile(
                    value: archived,
                    title: Text(
                      section == RegisterSection.units
                          ? 'Include archived units'
                          : 'Include retired assets',
                    ),
                    onChanged: busy
                        ? null
                        : (v) {
                            archived = v == true;
                            load();
                          },
                  ),
                if (busy)
                  const LinearProgressIndicator()
                else if (row == null) ...[
                  Semantics(
                    liveRegion: true,
                    child: Text(
                      widget.session.problem?.message ??
                          'These records are unavailable.',
                    ),
                  ),
                  OutlinedButton(
                    onPressed: load,
                    child: const Text('Try again'),
                  ),
                ] else if (row.items.isEmpty)
                  Text('No ${section.title.toLowerCase()} to display.'),
              ],
            );
          }
          if (row != null && index <= row.items.length) {
            return tile(row.items[index - 1]);
          }
          return Wrap(
            children: [
              if (!busy && pages.isNotEmpty)
                TextButton(
                  onPressed: () {
                    pages.removeLast();
                    load();
                  },
                  child: const Text('Newer events'),
                ),
              if (row?.next != null)
                TextButton(
                  onPressed: () {
                    pages.add(row!.next!);
                    load();
                  },
                  child: const Text('Older events'),
                ),
            ],
          );
        },
      ),
    );
  }
}
