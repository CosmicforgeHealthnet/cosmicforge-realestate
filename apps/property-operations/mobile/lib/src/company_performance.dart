import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'gateway.dart';
import 'models.dart';
import 'session_controller.dart';
import 'portfolio_home.dart';

class CompanyPerformancePanel extends StatefulWidget {
  const CompanyPerformancePanel({
    super.key,
    required this.api,
    required this.session,
    required this.workspace,
  });
  final Workspace workspace;
  final Gateway api;
  final SessionController session;
  @override
  State<CompanyPerformancePanel> createState() => _PanelState();
}

class _PanelState extends State<CompanyPerformancePanel> {
  final today = DateUtils.dateOnly(DateTime.now());
  late DateTimeRange dates = DateTimeRange(
    start: DateTime(today.year, today.month, today.day - 29),
    end: today,
  );
  String get from => DateFormat('yyyy-MM-dd', 'en').format(dates.start);
  String get to => DateFormat('yyyy-MM-dd', 'en').format(dates.end);
  OwnerPage<PropertySummary>? choices;
  String? selection;
  CompanyPerformance? result;
  bool busy = false;
  bool get valid => mounted && widget.session.current == widget.workspace;
  Future<void> properties([String? after]) async {
    if (busy || !valid) return;
    setState(() {
      busy = true;
      result = null;
      choices = null;
      selection = null;
    });
    final page = await widget.session.scopedRequest(
      widget.workspace,
      (s) => widget.api.mappedProperties(s, widget.workspace, after),
    );
    if (valid) {
      setState(() {
        choices = page;
        busy = false;
      });
    }
  }

  Future<void> period() async {
    final choice = await showDateRangePicker(
      context: context,
      initialDateRange: dates,
      firstDate: DateTime(1900),
      lastDate: today,
    );
    if (choice != null && valid) {
      setState(() {
        dates = choice;
        result = null;
      });
    }
  }

  Future<void> load() async {
    final id = selection;
    if (id == null || busy || !valid) return;
    setState(() {
      busy = true;
      result = null;
    });
    final record = await widget.session.scopedRequest(
      widget.workspace,
      (s) => widget.api.details(s, WorkspaceKind.business, id),
    );
    if (!valid) return;
    final data = record == null
        ? null
        : await widget.session.canonicalRequest(
            (s) =>
                widget.api.performance(s, widget.workspace, record, from, to),
          );
    if (valid) {
      setState(() {
        busy = false;
        result = data;
      });
    }
  }

  Widget metric(String name, int? value) {
    final rate = name.endsWith('_bps');
    final label = displayWords(name.replaceFirst('_bps', ''));
    final text = value == null
        ? 'Unavailable'
        : rate
        ? '${(value / 100).toStringAsFixed(2)}%'
        : NumberFormat.decimalPattern('en_NG').format(value);
    return ListTile(
      contentPadding: EdgeInsets.zero,
      title: Text(label),
      trailing: Text(text),
      subtitle: rate && value != null
          ? ExcludeSemantics(
              child: LinearProgressIndicator(
                value: (value / 10000).clamp(0, 1),
              ),
            )
          : null,
    );
  }

  @override
  Widget build(BuildContext context) => ExpansionTile(
    tilePadding: EdgeInsets.zero,
    leading: const Icon(Icons.insert_chart_outlined),
    title: const Text('Property performance'),
    subtitle: const Text('Occupancy, cancellations and no-shows'),
    onExpansionChanged: (expanded) {
      if (expanded && choices == null && !widget.session.busy) {
        properties();
      }
    },
    children: [
      if (busy) const LinearProgressIndicator(),
      if (choices case final page?) ...[
        if (page.rows.isEmpty)
          const Text('No property records available on this page.')
        else ...[
          DropdownButtonFormField<String>(
            key: ValueKey(page.rows.first.id),
            initialValue: selection,
            isExpanded: true,
            decoration: const InputDecoration(labelText: 'Property record'),
            items: [
              for (final item in page.rows)
                DropdownMenuItem(
                  value: item.id,
                  child: Text(item.id, overflow: TextOverflow.ellipsis),
                ),
            ],
            onChanged: busy
                ? null
                : (v) => setState(() {
                    selection = v;
                    result = null;
                  }),
          ),
          OutlinedButton.icon(
            onPressed: busy ? null : period,
            icon: const Icon(Icons.date_range_outlined),
            label: Text('$from – $to'),
          ),
          FilledButton(
            onPressed: busy || selection == null ? null : load,
            child: const Text('Apply period'),
          ),
        ],
        if (page.next != null)
          TextButton(
            onPressed: busy ? null : () => properties(page.next),
            child: const Text('More properties'),
          ),
      ],
      if (!busy)
        TextButton(
          onPressed: () => properties(),
          child: const Text('Reload first page'),
        ),
      if (result case final data?) ...[
        Text(data.title, style: Theme.of(context).textTheme.titleLarge),
        Text('$from – $to'),
        for (final entry in data.values.entries) metric(entry.key, entry.value),
      ],
    ],
  );
}
