part of 'owner_operations.dart';

class _NoticePanel extends StatefulWidget {
  const _NoticePanel({
    required this.host,
    required this.records,
    required this.send,
  });
  final _TenancyControls host;
  final List<TenancyNotice> records;
  final Future<void> Function(LeaseTask, _LeaseInput, String, String, String?)
  send;
  @override
  State<_NoticePanel> createState() => _NoticeState();
}

class _NoticeState extends State<_NoticePanel> {
  String kind = 'GENERAL', country = 'NG', summary = '';
  late String channel = channels.first;
  String? template, requested, file, error;
  List<NoticeTemplate>? templates;
  bool attaching = false;
  final fields = <String, String>{};
  final proof = <String, String?>{};
  List<String> get channels => [
    if (widget.host.lease.customer != null) 'PLATFORM',
    'EMAIL',
    'POST',
    'HAND_DELIVERY',
    'COURIER',
  ];
  void invalid(String message) => setState(() => error = message);
  void resetTemplates() {
    templates = null;
    template = null;
  }

  Future<void> load() async {
    if (!RegExp(r'^[A-Z]{2}$').hasMatch(country)) {
      return invalid('Enter the two-letter property country code.');
    }
    final list = await widget.host.run(
      (s) => widget.host.api.noticeTemplates(s, country, kind),
    );
    if (mounted) {
      setState(() {
        templates = list;
        template = error = null;
      });
    }
  }

  Future<void> date() async {
    final d = await showDatePicker(
      context: context,
      initialDate: DateTime.now(),
      firstDate: DateTime(1900),
      lastDate: DateTime(2200),
    );
    if (d != null && mounted) {
      setState(() => requested = d.toIso8601String().split('T').first);
    }
  }

  void draft() {
    if (summary.isEmpty || !RegExp(r'^[A-Z]{2}$').hasMatch(country)) {
      return invalid('Enter the notice summary and property country code.');
    }
    widget.send(
      LeaseTask.draftNotice,
      {
        'notice_type': kind,
        'summary': summary,
        'delivery_channel': channel,
        'template_id': ?template,
        'requested_effective_date': ?requested,
        'document_media_id': ?file,
      },
      'Save notice draft',
      '${displayWords(kind)} · ${displayWords(channel)}\n$summary',
      null,
    );
  }

  Widget input(String key, String label, int max) => TextField(
    key: ValueKey(key),
    maxLength: max,
    decoration: InputDecoration(labelText: label),
    onChanged: (v) => fields[key] = v.trim(),
  );
  Widget record(TenancyNotice n) {
    final detail =
        '${displayWords(n.kind)} · ${displayWords(n.channel)}\n${n.summary}';
    return ExpansionTile(
      key: ValueKey(n.id),
      title: Text('${displayWords(n.kind)} · ${displayWords(n.status)}'),
      subtitle: Text('${displayWords(n.issuer)} · ${displayWords(n.channel)}'),
      children: [
        SelectableText(n.id),
        Text(n.summary),
        for (final pair in {
          'Requested': n.requested,
          'Effective': n.effective,
          'Issued': n.issued,
          'Delivered': n.delivered,
          'Reference': n.ref,
          'Acknowledged': n.ack,
          'Dispute': n.dispute,
          'Delivery failure': n.failure,
          'Document': n.document,
        }.entries)
          if (pair.value.isNotEmpty)
            SelectableText('${pair.key} · ${pair.value}'),
        if (n.permits(LeaseTask.issueNotice))
          FilledButton(
            onPressed: () => widget.send(
              LeaseTask.issueNotice,
              {},
              'Issue notice',
              '$detail\nPolicy sets the effective date on issue. Delivery is recorded separately.${n.kind == "TERMINATION" ? " Issuing can close an open renewal and start termination." : ""}',
              n.id,
            ),
            child: const Text('Issue notice'),
          ),
        if (n.permits(LeaseTask.acknowledge))
          FilledButton(
            onPressed: () => widget.send(
              LeaseTask.acknowledge,
              {},
              'Acknowledge notice',
              'Confirm receipt of this tenant notice.\n$detail',
              n.id,
            ),
            child: const Text('Acknowledge notice'),
          ),
        if (n.channel == 'PLATFORM' && n.status == 'ISSUED')
          const Text(
            'Marketplace confirms delivery when the tenant views this notice.',
          ),
        if (n.permits(LeaseTask.delivery)) ...[
          input(n.id, 'Delivery reference', 200),
          _AgreementFile(
            parent: widget.host,
            label: 'Proof of service',
            ready: (v) => setState(() => proof[n.id] = v),
          ),
          if (proof.containsKey(n.id) && proof[n.id] == null)
            TextButton(
              onPressed: () => setState(() => proof.remove(n.id)),
              child: const Text('Use reference only'),
            ),
          FilledButton(
            onPressed: () {
              final ref = fields[n.id] ?? '', media = proof[n.id];
              if (media == null && (ref.isEmpty || proof.containsKey(n.id))) {
                return invalid(
                  'Provide proof of service or a delivery reference.',
                );
              }
              widget.send(
                LeaseTask.delivery,
                {
                  'outcome': 'DELIVERED',
                  if (ref.isNotEmpty) 'delivery_ref': ref,
                  'evidence_media_id': ?media,
                },
                'Record delivery',
                'Confirm this notice reached the tenant.\n$detail',
                n.id,
              );
            },
            child: const Text('Record delivery'),
          ),
          input('failure/${n.id}', 'Reason for failed delivery', 500),
          OutlinedButton(
            onPressed: () {
              final reason = fields['failure/${n.id}'] ?? '';
              if (reason.isEmpty) {
                return invalid('Describe why delivery failed.');
              }
              widget.send(
                LeaseTask.delivery,
                {'outcome': 'FAILED', 'failure_reason': reason},
                'Record delivery failure',
                '$detail\n$reason',
                n.id,
              );
            },
            child: const Text('Record delivery failure'),
          ),
        ],
      ],
    );
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      if (widget.records.isEmpty) const Text('No notices have been recorded.'),
      for (final n in widget.records) record(n),
      if (widget.host.lease.status != 'ENDED') ...[
        Text('Draft a notice', style: Theme.of(context).textTheme.titleMedium),
        _Choice(
          label: 'Notice type',
          choices: noticeTypes,
          value: kind,
          onChanged: (v) => setState(() {
            kind = v;
            resetTemplates();
          }),
        ),
        TextFormField(
          initialValue: 'NG',
          textCapitalization: TextCapitalization.characters,
          maxLength: 2,
          decoration: const InputDecoration(labelText: 'Property country code'),
          onChanged: (v) => setState(() {
            country = v.toUpperCase();
            resetTemplates();
          }),
        ),
        OutlinedButton(
          onPressed: load,
          child: const Text('Find legal templates'),
        ),
        if (templates?.isEmpty == true)
          const Text(
            'No active templates returned for this type and country. Policy may require a template.',
          ),
        for (final t in templates ?? <NoticeTemplate>[])
          CheckboxListTile(
            value: template == t.id,
            title: Text('${t.title} · v${t.version}'),
            subtitle: Text('Minimum ${t.days} days'),
            onChanged: (v) =>
                setState(() => template = v == true ? t.id : null),
          ),
        TextField(
          decoration: const InputDecoration(labelText: 'Notice summary'),
          maxLength: 2000,
          minLines: 2,
          maxLines: 6,
          onChanged: (v) => summary = v.trim(),
        ),
        TextButton(
          onPressed: date,
          child: Text(requested ?? 'Requested effective date'),
        ),
        if (requested != null)
          TextButton(
            onPressed: () => setState(() => requested = null),
            child: const Text('Clear date'),
          ),
        _Choice(
          label: 'Delivery channel',
          choices: channels,
          value: channel,
          onChanged: (v) => setState(() => channel = v),
        ),
        _AgreementFile(
          parent: widget.host,
          label: 'Notice document',
          ready: (v) => setState(() {
            attaching = true;
            file = v;
          }),
        ),
        if (attaching && file == null)
          TextButton(
            onPressed: () => setState(() => attaching = false),
            child: const Text('Continue without attachment'),
          ),
        FilledButton(
          onPressed: attaching && file == null ? null : draft,
          child: const Text('Save notice draft'),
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
    ],
  );
}
