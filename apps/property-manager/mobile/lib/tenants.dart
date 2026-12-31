part of 'main.dart';

Iterable<Json> tenancyItems(dynamic raw) =>
    raw is List ? raw.whereType<Json>() : const <Json>[];

List<String> departureSteps(Json r) {
  final d = r['move_out'];
  if (d is! Json ||
      r['status'] != 'MOVE_OUT_PENDING' ||
      d['version'] is! int ||
      r['version'] is! int) {
    return [];
  }
  if (['OPEN', 'INSPECTION_SCHEDULED'].contains(d['status'])) {
    return [
      'SCHEDULE_INSPECTION',
      if (tenancyItems(r['checklists']).any(
        (item) =>
            item['phase'] == 'MOVE_OUT' &&
            ['SUBMITTED', 'ACKNOWLEDGED'].contains(item['status']),
      ))
        'COMPLETE_INSPECTION',
    ];
  }
  if (['INSPECTED', 'SETTLEMENT_PENDING'].contains(d['status'])) {
    return [d['keys_returned'] == true ? 'COMPLETE' : 'KEYS_RETURNED'];
  }
  return [];
}

Json departureTarget(Json row, String step) {
  if (!departureSteps(row).contains(step)) {
    throw const GatewayError(409, 'REVIEW_AGAIN');
  }
  return {
    'tenancy_id': row['id'],
    'version': row['version'],
    'move_out_version': row['move_out']['version'],
    'action': step,
  };
}

Map<String, Json> tenantNoticeChoices(Json r) {
  final required = r['template_required'];
  if (required is! List ||
      r['customer_ref_id'] == null ||
      ![
        'ACTIVE',
        'RENEWAL_PENDING',
        'TERMINATION_PENDING',
      ].contains(r['status'])) {
    return {};
  }
  return {
    for (final kind in [
      'GENERAL',
      'RENT_REMINDER',
      'RENEWAL',
      'ENTRY',
      'BREACH',
      'ARREARS',
      'RENT_REVIEW',
      'TERMINATION',
    ])
      if (!required.contains(kind)) kind: {'notice_type': kind},
    for (final option in tenancyItems(r['notice_options']))
      if (option['id'] is String && option['notice_type'] is String)
        option['id']: {
          'template_id': option['id'],
          'notice_type': option['notice_type'],
        },
  };
}

class _TenantNotices extends StatefulWidget {
  const _TenantNotices(this.log, this.row, this.done, {super.key});
  final CommandJournal log;
  final Json row;
  final VoidCallback done;
  @override
  State<_TenantNotices> createState() => _TenantNoticesState();
}

class _TenantNoticesState extends State<_TenantNotices> {
  String? selection;
  @override
  Widget build(BuildContext context) {
    final r = widget.row,
        choices = tenantNoticeChoices(r),
        base = {'tenancy_id': r['id'], 'version': r['version']};
    final selected = choices[selection];
    return Column(
      children: [
        if (choices.isNotEmpty)
          ExpansionTile(
            title: const Text('Prepare notice'),
            children: [
              const Text(
                'A draft needs approval. Sending it requires a separate decision.',
              ),
              _choose('Type and template', {
                for (final item in choices.entries)
                  if (item.value['template_id'] == null)
                    item.key: title(item.key),
                for (final t in tenancyItems(r['notice_options']))
                  if (choices.containsKey(t['id']))
                    t['id']:
                        "${title(t['notice_type'])} · ${t['title']} v${t['version']} · ${t['min_notice_days']} days",
              }, (v) => setState(() => selection = v)),
              if (selected != null)
                _Proposal(
                  widget.log,
                  'TENANCY_NOTICE',
                  'Draft notice',
                  (v) => {
                    ...base,
                    ...selected,
                    'delivery_channel': 'PLATFORM',
                    'stage': 'DRAFT',
                    'summary': v['message'],
                  },
                  widget.done,
                  fields: const ['message'],
                  key: ValueKey(selection),
                ),
            ],
          ),
        for (final n in tenancyItems(r['recent_notices'])) ...[
          _fact(title(n['notice_type']), title(n['status'])),
          Text(n['summary']),
          if (n['effective_date'] != null)
            _fact('Effective', n['effective_date']),
          if (n['can_issue'] == true && choices.isNotEmpty)
            _Proposal(
              widget.log,
              'TENANCY_NOTICE',
              'Issue notice',
              (_) => {
                ...base,
                'stage': 'ISSUE',
                'notice_type': n['notice_type'],
                'notice_id': n['id'],
                'notice_version': n['version'],
                'summary': n['summary'],
                'template_id': ?n['template_id'],
              },
              widget.done,
              key: ValueKey(n['id']),
            ),
        ],
      ],
    );
  }
}

class _BusinessDeparture extends StatefulWidget {
  const _BusinessDeparture(
    this.log,
    this.row,
    this.done,
    this.record, {
    super.key,
  });
  final CommandJournal log;
  final Json row;
  final VoidCallback done;
  final ValueChanged<P059Result> record;
  @override
  State<_BusinessDeparture> createState() => _BusinessDepartureState();
}

class _BusinessDepartureState extends State<_BusinessDeparture> {
  bool busy = false;
  String status = '';
  String? file;
  Future<void> attach() async {
    setState(() {
      busy = true;
      file = null;
      status = '';
    });
    try {
      final bytes = await chooseProof(false);
      if (bytes == null || !mounted) return;
      file = await uploadMedia(widget.log.g, bytes, intent(), 'WORK_EVIDENCE', (
        s,
      ) {
        if (mounted) setState(() => status = s);
      });
      status = 'Security scan passed';
    } catch (e) {
      status = describe(e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final r = widget.row, notice = r['state'] == 'ACTIVE';
    final base = {
      'tenancy_id': r['id'],
      'version': r['version'],
      'evidence_refs': [file],
    };
    return ExpansionTile(
      title: Text(notice ? 'Propose termination notice' : 'End tenancy'),
      children: [
        OutlinedButton(
          onPressed: busy ? null : attach,
          child: Text(
            notice ? 'Upload signed notice' : 'Upload handover evidence',
          ),
        ),
        Text(status),
        if (file != null && !busy)
          if (notice)
            _Proposal(
              widget.log,
              'TENANCY_NOTICE',
              'Review notice',
              (v) => {
                ...base,
                'notice_type': 'TERMINATION',
                'summary': v['reason'],
                'reason': v['reason'],
              },
              widget.done,
              fields: const ['reason'],
              key: ValueKey(file),
            )
          else
            _CommandForm(
              'Record end of tenancy',
              const ['reason'],
              const {},
              (values, key) async {
                final result = await widget.log.perform('TENANCY_MOVE_OUT', {
                  ...base,
                  ...values,
                }, key);
                if (mounted) widget.record(result);
              },
              widget.done,
              key: ValueKey(file),
            ),
      ],
    );
  }
}
