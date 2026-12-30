import 'package:flutter/material.dart';
import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'package:intl/intl.dart';
import 'gateway.dart';
import 'models.dart';
import 'session_controller.dart';
import 'portfolio_home.dart';

class OwnerReports extends StatefulWidget {
  const OwnerReports({
    super.key,
    required this.session,
    required this.api,
    required this.picking,
  });
  final SessionController session;
  final Gateway api;
  final ValueChanged<bool> picking;
  @override
  State<OwnerReports> createState() => _OwnerReportsState();
}

class _OwnerReportsState extends State<OwnerReports> {
  final scroll = ScrollController();
  void showRecord() {
    if (scroll.hasClients) {
      scroll.jumpTo(0);
    }
  }

  final today = DateUtils.dateOnly(DateTime.now());
  late DateTimeRange period = DateTimeRange(
    start: DateTime(today.year, today.month),
    end: today,
  );
  String get from => DateFormat('yyyy-MM-dd', 'en').format(period.start);
  String get to => DateFormat('yyyy-MM-dd', 'en').format(period.end);
  ReportKind kind = ReportKind.portfolio;
  PortfolioFigures? figures;
  SavedReport? current;
  List<SavedReport>? saved;
  String? notice;
  final keys = <String, String>{};
  bool busy = false, hide = true;
  CancelToken? transfer;
  @override
  void dispose() {
    scroll.dispose();
    transfer?.cancel();
    super.dispose();
  }

  Future<T?> run<T>(Future<T> Function(Session) action) async {
    if (busy || !mounted) return null;
    setState(() {
      busy = true;
      notice = null;
    });
    await widget.session.waitUntilIdle();
    if (!mounted) return null;
    final value = await widget.session.workspaceRequest(action);
    if (!mounted) return null;
    setState(() => busy = false);
    return value;
  }

  Future<void> choose() async {
    final selected = await showDateRangePicker(
      context: context,
      firstDate: DateTime(1900),
      lastDate: today,
      initialDateRange: period,
      helpText: 'Select reporting dates',
    );
    if (mounted && selected != null) {
      setState(() {
        period = selected;
        figures = null;
        notice = null;
      });
    }
  }

  Future<void> load() async {
    final result = await run((s) => widget.api.figures(s, from, to));
    if (result != null) {
      setState(() => figures = result);
    }
  }

  Future<void> history() async {
    final result = await run(widget.api.savedReports);
    if (result != null) {
      setState(() => saved = result);
    }
  }

  Future<void> export() async {
    final identity = '$from/$to/${kind.value}';
    final result = await run(
      (s) => widget.api.exportReport(
        s,
        from,
        to,
        kind,
        keys.putIfAbsent(identity, widget.api.newIntent),
      ),
    );
    if (result != null) {
      setState(() {
        keys.remove(identity);
        showRecord();
        current = result;
        saved = null;
        notice = 'Export request received · ${displayWords(result.status)}';
      });
    }
  }

  Future<void> check(SavedReport report) async {
    final result = await run((s) => widget.api.reportStatus(s, report));
    if (result != null) {
      setState(() => current = result);
      showRecord();
    }
  }

  Future<void> download(SavedReport report) async {
    final token = CancelToken();
    transfer = token;
    final bytes = await run((s) => widget.api.reportFile(s, report, token));
    transfer = null;
    if (bytes == null || !mounted || token.isCancelled) return;
    widget.picking(true);
    try {
      final uri = await FilePicker.saveFile(
        fileName: 'Ownesto-${report.type}-${report.from}.pdf',
        bytes: bytes,
        mimeType: 'application/pdf',
      );
      if (mounted) {
        setState(
          () => notice = uri == null
              ? 'Save cancelled.'
              : 'PDF saved to the selected location.',
        );
      }
    } catch (_) {
      if (mounted) {
        setState(
          () => notice =
              'The PDF could not be saved. Check storage access and try again.',
        );
      }
    } finally {
      widget.picking(false);
    }
  }

  String measure(String name, int value) {
    if (name == 'occupancy_bps') {
      if (figures!.counts['rentable_units'] == 0) return 'Unavailable';
      return '${(value / 100).toStringAsFixed(2)}%';
    }
    return NumberFormat.decimalPattern('en_NG').format(value);
  }

  List<Widget> summary(PortfolioFigures data) => [
    Text(
      'Portfolio performance',
      style: Theme.of(context).textTheme.titleLarge,
    ),
    if (data.counts['rentable_units']! > 0)
      LinearProgressIndicator(
        value: (data.counts['occupancy_bps']! / 10000).clamp(0, 1),
        semanticsLabel: 'Occupancy',
      ),
    for (final item in data.counts.entries)
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text(
          item.key == 'occupancy_bps' ? 'Occupancy' : displayWords(item.key),
        ),
        trailing: Text(measure(item.key, item.value)),
      ),
    TextButton.icon(
      onPressed: () => setState(() => hide = !hide),
      icon: Icon(
        hide ? Icons.visibility_outlined : Icons.visibility_off_outlined,
      ),
      label: Text(hide ? 'Show amounts' : 'Hide amounts'),
    ),
    for (final group in data.balances.entries)
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text(displayWords(group.key)),
        subtitle: Text(
          group.value.isEmpty
              ? 'No amount reported'
              : hide
              ? 'Amounts hidden'
              : group.value.entries
                    .map((entry) => formatAmount(entry.key, entry.value))
                    .join('\n'),
        ),
      ),
    Text(data.source),
    const Divider(height: 28),
    DropdownButtonFormField<ReportKind>(
      initialValue: kind,
      decoration: const InputDecoration(labelText: 'PDF report type'),
      items: [
        for (final option in ReportKind.values)
          DropdownMenuItem(
            value: option,
            child: Text(displayWords(option.value)),
          ),
      ],
      onChanged: busy
          ? null
          : (v) {
              if (v != null) {
                setState(() => kind = v);
              }
            },
    ),
    OutlinedButton(
      onPressed: busy ? null : export,
      child: const Text('Generate PDF'),
    ),
  ];
  @override
  Widget build(BuildContext context) => ListView.builder(
    controller: scroll,
    padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 16),
    itemCount: 1 + (saved?.length ?? 0),
    itemBuilder: (context, index) {
      if (index > 0) {
        final report = saved![index - 1];
        return ListTile(
          title: Text(displayWords(report.type)),
          subtitle: Text(
            '${report.from} – ${report.to} · ${displayWords(report.status)}',
          ),
          trailing: const Icon(Icons.chevron_right),
          onTap: busy ? null : () => check(report),
        );
      }
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text('Reports', style: Theme.of(context).textTheme.displaySmall),
          Text(widget.session.current?.title ?? ''),
          if (notice != null) Semantics(liveRegion: true, child: Text(notice!)),
          if (busy) const LinearProgressIndicator(),
          if (transfer != null)
            TextButton(
              onPressed: () => transfer?.cancel(),
              child: const Text('Cancel download'),
            ),
          if (current case final record?)
            Card(
              child: Padding(
                padding: const EdgeInsets.all(14),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      '${displayWords(record.type)} · ${displayWords(record.status)}',
                      style: Theme.of(context).textTheme.titleMedium,
                    ),
                    Text('${record.from} – ${record.to}'),
                    SelectableText(record.id),
                    if (record.property != null)
                      Text('Property · ${record.property}'),
                    if (record.failure.isNotEmpty)
                      const Text(
                        'The service could not generate this report. Review the period and request a new export.',
                      ),
                    TextButton(
                      onPressed: busy ? null : () => check(record),
                      child: const Text('Refresh report'),
                    ),
                    if (record.available) ...[
                      const Text(
                        'Only save this private report to a location you trust.',
                      ),
                      FilledButton(
                        onPressed: busy ? null : () => download(record),
                        child: const Text('Save PDF'),
                      ),
                    ],
                  ],
                ),
              ),
            ),
          const SizedBox(height: 12),
          OutlinedButton.icon(
            onPressed: busy ? null : choose,
            icon: const Icon(Icons.date_range_outlined),
            label: Text('$from – $to'),
          ),
          FilledButton(
            onPressed: busy ? null : load,
            child: const Text('Run report'),
          ),
          if (figures case final data?) ...summary(data),
          const Divider(height: 24),
          OutlinedButton(
            onPressed: busy ? null : history,
            child: Text(
              saved == null ? 'Saved reports' : 'Reload saved reports',
            ),
          ),
          if (saved?.isEmpty == true)
            const Text('No saved reports were returned.'),
        ],
      );
    },
  );
}
