part of 'main.dart';

class ReportPanel extends StatefulWidget {
  const ReportPanel(this.g, this.firm, {super.key});
  final Gateway g;
  final String? firm;
  @override
  State<ReportPanel> createState() => _ReportState();
}

class _ReportState extends State<ReportPanel> {
  int offset = 0, properties = 0, epoch = 0;
  String? id;
  ManagerClient get sdk => widget.g.sdk;
  void refresh([String? next]) => setState(() {
    epoch++;
    id = next;
  });
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Management reports'),
    children: [
      if (id != null) ...[
        TextButton(
          onPressed: () => refresh(),
          child: const Text('All reports'),
        ),
        Load(
          key: ValueKey('report-$epoch'),
          () => sdk.p241(path: P241Path({'report_id': id})),
          detail,
        ),
      ] else ...[
        ExpansionTile(
          title: const Text('Generate a draft'),
          children: [
            Load(
              key: ValueKey('properties-$properties'),
              () => sdk.p167(
                query: P167Query({
                  'firm_id': ?widget.firm,
                  'limit': 20,
                  'offset': properties,
                }),
              ),
              (d) => Column(
                children: [
                  records(
                    d.items.map(
                      (x) => _NewReport(
                        sdk,
                        x,
                        refresh,
                        key: ValueKey(x.mandate_id),
                      ),
                    ),
                  ),
                  if (properties > 0)
                    TextButton(
                      onPressed: () => setState(() => properties -= 20),
                      child: const Text('Previous properties'),
                    ),
                  if (d.has_more)
                    TextButton(
                      onPressed: () => setState(() => properties += 20),
                      child: const Text('Next properties'),
                    ),
                ],
              ),
            ),
          ],
        ),
        Load(
          key: ValueKey('reports-$offset-$epoch'),
          () => sdk.p239(
            query: P239Query({
              'firm_id': ?widget.firm,
              'limit': 20,
              'offset': offset,
            }),
          ),
          (d) => Column(
            children: [
              records(
                d.items.map(
                  (x) => ListTile(
                    title: Text(
                      '${title(x.kind)} · ${x.property_id.substring(28)}',
                    ),
                    subtitle: Text('${title(x.state)} · ${when(x.created_at)}'),
                    onTap: () => refresh(x.id),
                  ),
                ),
              ),
              if (offset > 0)
                TextButton(
                  onPressed: () => setState(() => offset -= 20),
                  child: const Text('Previous reports'),
                ),
              if (d.has_more)
                TextButton(
                  onPressed: () => setState(() => offset += 20),
                  child: const Text('Next reports'),
                ),
            ],
          ),
        ),
      ],
    ],
  );
  Widget detail(P241Result r) {
    final c = r.content;
    final path = {'report_id': r.id};
    void again() => refresh(r.id);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          '${title(r.kind)} · ${title(r.state)}',
          style: Theme.of(context).textTheme.titleLarge,
        ),
        Text('${when(r.window_start)} – ${when(r.window_end)}'),
        Text('Source version ${r.source_version} · ${title(r.freshness)}'),
        Text(r.summary),
        SelectableText('Report reference · ${r.id}'),
        for (final group in [
          ('Tasks', c.tasks_by_kind_state),
          ('Delegated work', c.source_commands),
        ]) ...[
          Text(group.$1, style: Theme.of(context).textTheme.titleMedium),
          for (final item in group.$2.entries)
            ListTile(
              title: Text(item.key.split(':').map(title).join(' · ')),
              trailing: Text(item.value.toString()),
            ),
        ],
        for (final i in c.inspections)
          ExpansionTile(
            title: Text(i.title),
            subtitle: Text(when(i.finished_at)),
            children: [
              for (final f in i.failed_items)
                ListTile(
                  title: Text(f.item),
                  subtitle: Text(f.note ?? title(f.severity ?? 'Failed')),
                ),
            ],
          ),
        for (final a in c.approvals)
          ListTile(
            title: Text(a.summary),
            subtitle: Text(
              '${title(a.state)} ${a.amount_minor != null && a.currency != null ? minorAmount(a.amount_minor!, a.currency!) : ''}',
            ),
          ),
        for (final k in c.keys ?? <P241ResultContentKeysItem>[])
          ListTile(title: Text(k.title), subtitle: Text(title(k.state))),
        for (final t in c.open_tasks ?? <P241ResultContentOpenTasksItem>[])
          ListTile(title: Text(t.title), subtitle: Text(title(t.state))),
        Text('${r.evidence_media?.length ?? 0} supporting files'),
        Text(c.not_held_by_pm_note),
        if (r.state == 'DRAFT') ...[
          NativeDecision('Regenerate snapshot', (key) async {
            await sdk.p244(
              path: P244Path(path),
              key: key,
              body: P244Body({'version': r.version}),
            );
          }, again),
          if (r.freshness == 'FRESH' || r.kind == 'END_OF_ASSIGNMENT')
            NativeDecision('Lock and share this report with the owner', (
              key,
            ) async {
              await sdk.p245(
                path: P245Path(path),
                key: key,
                body: P245Body({'version': r.version}),
              );
            }, again)
          else
            const Text('Refresh your authority and regenerate the snapshot.'),
        ] else ...[
          NativeDecision('Save a private PDF', (_) async {
            final t = await sdk.p243(path: P243Path(path));
            if (mounted) {
              await savePrivatePdf(
                widget.g,
                t.download.data,
                t.media_id,
                'ownesto-report',
              );
            }
          }, () {}),
          for (final x in r.comments ?? <P241ResultCommentsItem>[])
            ListTile(
              title: Text(x.body),
              subtitle: Text(
                '${title(x.author_party)} · ${when(x.created_at)}',
              ),
            ),
          _Reason(
            'Post reply',
            (s, key) => sdk.p242(
              path: P242Path(path),
              key: key,
              body: P242Body({'body': s}),
            ),
            again,
          ),
        ],
      ],
    );
  }
}

class _NewReport extends StatefulWidget {
  const _NewReport(this.sdk, this.unit, this.open, {super.key});
  final ManagerClient sdk;
  final P167ResultItemsItem unit;
  final ValueChanged<String> open;
  @override
  State<_NewReport> createState() => _NewReportState();
}

class _NewReportState extends State<_NewReport> {
  late String kind = widget.unit.freshness == 'NOT_LIVE'
      ? 'END_OF_ASSIGNMENT'
      : 'MONTHLY';
  String summary = '', currency = '';
  DateTimeRange? range;
  @override
  Widget build(BuildContext context) {
    final x = widget.unit;
    return ExpansionTile(
      title: Text(
        '${title(x.mandate_source)} · ${x.property_id.substring(28)}',
      ),
      subtitle: Text(title(x.freshness)),
      children: [
        DropdownButtonFormField<String>(
          initialValue: kind,
          items: [
            for (final k in [
              'DAILY',
              'WEEKLY',
              'MONTHLY',
              'QUARTERLY',
              'INCIDENT',
              'INSPECTION',
              'MAINTENANCE',
              'BOOKING',
              'FINANCIAL',
              'HOSPITALITY',
              'END_OF_ASSIGNMENT',
            ])
              if (x.freshness != 'NOT_LIVE' || k == 'END_OF_ASSIGNMENT')
                DropdownMenuItem(value: k, child: Text(title(k))),
          ],
          onChanged: (v) => setState(() => kind = v!),
        ),
        OutlinedButton(
          onPressed: () async {
            final now = DateTime.now();
            final r = await showDateRangePicker(
              context: context,
              firstDate: DateTime(now.year - 15),
              lastDate: now,
              initialDateRange: range,
            );
            if (mounted && r != null) setState(() => range = r);
          },
          child: Text(
            range == null
                ? 'Choose report dates'
                : '${DateFormat.yMMMd().format(range!.start)} – ${DateFormat.yMMMd().format(range!.end)}',
          ),
        ),
        TextField(
          maxLength: 3,
          onChanged: (s) => currency = s.trim().toUpperCase(),
          decoration: const InputDecoration(labelText: 'Optional currency'),
        ),
        TextField(
          maxLines: 3,
          maxLength: 4000,
          onChanged: (s) => summary = s.trim(),
          decoration: const InputDecoration(labelText: 'Summary'),
        ),
        if (range != null)
          NativeDecision('Generate draft', (key) async {
            final end = range!.end;
            final r = await widget.sdk.p240(
              key: key,
              body: P240Body({
                'mandate_source': x.mandate_source,
                'mandate_id': x.mandate_id,
                'kind': kind,
                'window_start': range!.start.toUtc().toIso8601String(),
                'window_end': DateTime(end.year, end.month, end.day + 1)
                    .subtract(const Duration(microseconds: 1))
                    .toUtc()
                    .toIso8601String(),
                'summary': summary,
                if (currency.isNotEmpty) 'currency': currency,
              }),
            );
            if (mounted) widget.open(r.id);
          }, () {}),
      ],
    );
  }
}
