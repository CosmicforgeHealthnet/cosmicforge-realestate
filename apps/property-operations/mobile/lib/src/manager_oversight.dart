part of 'owner_operations.dart';

class _ManagerOversight extends StatefulWidget {
  const _ManagerOversight(
    this.parent,
    this.back, {
    this.property,
    this.assignment,
    this.agreement,
  });
  final _ManagerState parent;
  final VoidCallback back;
  final OwnerRecord? property;
  final InboxRow? assignment, agreement;
  @override
  State<_ManagerOversight> createState() => _ManagerOversightState();
}

class _ManagerOversightState extends State<_ManagerOversight> {
  _ManagerState get p => widget.parent;
  Gateway get api => p.api;
  Workspace get w => p.finderWorkspace;
  bool get busy => p.disabled;
  bool get reports => widget.property != null;
  bool get fees => widget.agreement != null;
  final scroll = ScrollController();
  final message = TextEditingController();
  List<InboxRow>? records;
  InboxRow? current, result, download;
  String? task, choice, note, key, last;
  bool confirmed = false, unknown = false;

  @override
  void initState() {
    super.initState();
    if (fees || reports) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) load();
      });
    }
  }

  @override
  void dispose() {
    scroll.dispose();
    message.dispose();
    super.dispose();
  }

  void clear() {
    task = choice = note = null;
    confirmed = false;
    message.clear();
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  Future<void> load([String? id]) async {
    if (busy) return;
    setState(() {
      clear();
      records = null;
      result = download = current = null;
    });
    if (id == null) {
      final r = await p.request(
        (s) => fees
            ? api.managerFees(s, w, widget.agreement!['id'])
            : api.managerReports(s, w, widget.property!.id),
      );
      if (mounted && p.active && r != null) {
        setState(() => records = r);
      }
    } else {
      final r = await p.request(
        (s) => fees
            ? api.managerInvoice(s, w, widget.agreement!['id'], id)
            : api.reportForOwner(s, w, widget.property!.id, id),
      );
      if (mounted && p.active && r != null) {
        setState(() {
          current = r;
          unknown = false;
        });
      }
    }
  }

  Future<void> launch(String url, {String? expiry}) async {
    if (busy) return;
    if (expiry != null && !DateTime.parse(expiry).isAfter(DateTime.now())) {
      setState(() {
        download = null;
        note = 'Request the PDF again. This link expired.';
      });
      return;
    }
    try {
      if (await launchUrl(
        managerURL(url),
        mode: LaunchMode.externalApplication,
      )) {
        return;
      }
    } catch (_) {
      /* Keep the reference available for retry. */
    }
    if (mounted) {
      setState(() => note = 'The link could not be opened. Refresh and retry.');
    }
  }

  Future<void> pdf() async {
    final row = current!;
    final d = await p.request((s) => api.managerReportAction(s, w, row));
    if (mounted && p.active && d != null) {
      setState(() => download = d);
    }
  }

  Future<void> submit() async {
    if (busy || !confirmed || task == null || p.proof) return;
    final op = task!, input = message.text.trim(), row = current;
    final selected = choice;
    if ([
          'Publish rating',
          'File complaint',
          'Respond to report',
          'Review additional service',
        ].contains(op) &&
        selected == null) {
      setState(() => note = 'Choose an option to continue.');
      return;
    }
    if (op == 'File complaint' && input.length < 10 ||
        op == 'Respond to report' && input.isEmpty ||
        op == 'Dispute fee' && input.length < 3 ||
        op == 'Authorise checkout' &&
            !RegExp(r'^[^\s@]+@[^\s@]+\.[^\s@]+$').hasMatch(input)) {
      setState(() => note = 'Check the required details before submitting.');
      return;
    }
    final fingerprint = jsonEncode([
      op,
      row?['id'],
      row?['version'],
      row?['obligation']?['id'],
      row?['obligation']?['version'],
      selected,
      input,
    ]);
    if (last != fingerprint) {
      last = fingerprint;
      key = api.newIntent();
    }
    setState(() => note = null);
    final r = await p.request((s) {
      if (reports) {
        return api.managerReportAction(
          s,
          w,
          row!,
          key: key,
          kind: selected,
          body: input,
        );
      }
      if (fees) {
        final decision = switch (op) {
          'Dispute fee' => ManagerFeeChoice.dispute,
          'Authorise checkout' => ManagerFeeChoice.checkout,
          _ =>
            selected == 'APPROVE'
                ? ManagerFeeChoice.approve
                : ManagerFeeChoice.reject,
        };
        return api.managerFeeDecision(s, w, row!, decision, key!, input);
      }
      return api.managerFeedback(
        s,
        w,
        widget.assignment!['id'],
        key!,
        score: op == 'Publish rating' ? int.parse(selected!) : null,
        category: op == 'File complaint' ? selected : null,
        body: input,
      );
    });
    if (!mounted || !p.active) return;
    if (r == null) {
      if (op == 'Authorise checkout' && !p.proof) {
        setState(() {
          clear();
          unknown = true;
        });
      }
      return;
    }
    setState(() {
      clear();
      key = last = null;
      if (reports) {
        current = r;
        note = 'Report response recorded.';
      } else {
        result = r;
      }
    });
  }

  Widget action(String label) => p.button(
    label,
    () => setState(() {
      clear();
      task = label;
    }),
  );
  Widget options(String label, List<String> items) =>
      DropdownButtonFormField<String>(
        decoration: InputDecoration(labelText: label),
        isExpanded: true,
        initialValue: choice,
        items: [
          for (final v in items)
            DropdownMenuItem(value: v, child: Text(displayWords(v))),
        ],
        onChanged: busy ? null : (v) => setState(() => choice = v),
      );
  Widget text(String label, int length) => TextField(
    controller: message,
    enabled: !busy,
    maxLength: length,
    minLines: 1,
    maxLines: 4,
    keyboardType: task == 'Authorise checkout'
        ? TextInputType.emailAddress
        : TextInputType.multiline,
    decoration: InputDecoration(labelText: label),
  );
  List<Widget> form(String op) => [
    p.title(op),
    if (op == 'Publish rating') ...[
      const Text(
        'One public rating per verified relationship. Keep personal details out of the review.',
      ),
      options('Score out of five', ['1', '2', '3', '4', '5']),
      text('Public comment', 2000),
    ] else if (op == 'File complaint') ...[
      const Text('An administrator reviews this complaint.'),
      options('Issue', managerIssues),
      text('What happened? At least 10 characters', 4000),
    ] else if (op == 'Respond to report') ...[
      options('Response', reportResponses),
      text('Message', 4000),
    ] else if (op == 'Review additional service') ...[
      const Text(
        'Approval makes the fee due. Payment needs a separate authorisation.',
      ),
      options('Decision', ['APPROVE', 'REJECT']),
      text('Reason code (optional)', 64),
    ] else if (op == 'Authorise checkout') ...[
      Text('Total payable · ${feeAmount(current!["obligation"])}'),
      const Text(
        'Use your owner authority to open CosmicForge Pay. Refresh the invoice after checkout to confirm collection.',
      ),
      text('Payer email', 254),
    ] else ...[
      const Text('Only this fee will be held for review.'),
      text('Reason', 500),
    ],
    CheckboxListTile(
      value: confirmed,
      title: const Text('I confirm this action in my personal workspace.'),
      onChanged: busy ? null : (v) => setState(() => confirmed = v!),
    ),
    FilledButton(
      onPressed: busy || !confirmed || p.proof ? null : submit,
      child: Text('Confirm ${op.toLowerCase()}'),
    ),
    p.button('Cancel', () => setState(clear)),
  ];
  String feeAmount(InboxRow f) =>
      formatAmount(f['currency'], f['amount_minor']);
  Widget payment(InboxRow r) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      SelectableText(
        '${displayWords(r["state"])} · ${feeAmount(r)}\n${p.date(r["created_at"])} · ${r["intent_id"]}',
      ),
      if (r['state'] == 'CHECKOUT_PENDING' && r['checkout_url'] != null)
        p.button(
          'Continue on ${managerURL(r["checkout_url"]).host}',
          () => launch(r['checkout_url']),
        ),
    ],
  );
  List<Widget> invoice(InboxRow i) {
    final f = i['obligation'],
        recipient = i['beneficiary'],
        terms = widget.agreement!['terms'];
    return [
      p.title('${displayWords(f["charge_type"])} · ${feeAmount(f)}'),
      Text(
        '${displayWords(f["state"])} · ${f["period_start"]} to ${f["period_end"]}\nDue ${f["due_on"]}',
      ),
      if (f['description'] != null) Text(f['description']),
      SelectableText(
        'Personal workspace · Agreement ${f["agreement_id"]}\nInvoice · ${f["id"]}\nPayer · ${terms["parties"]["source_party_id"]}',
      ),
      for (final site in terms['scope']['items'])
        SelectableText('Property · ${site["property_id"]}'),
      if (recipient != null)
        SelectableText(
          'Beneficiary · ${recipient["role"]} · ${recipient["account_id"]}\nWallet · ${recipient["wallet_id"]}',
        ),
      SelectableText('Reference · ${i["component_ref"]}'),
      if (i['reason'] != null) Text(displayWords(i['reason'])),
      for (final r in i['payments'] ?? []) payment(r),
      if (unknown)
        const Text(
          'Payment status is unknown. Refresh the invoice and check for a pending collection before trying again.',
        ),
      if (task == null && result == null && !unknown) ...[
        if (f['state'] == 'AWAITING_APPROVAL')
          action('Review additional service'),
        if (canDisputeManagerFee(f['state'])) action('Dispute fee'),
        if (canPayManagerFee(i)) action('Authorise checkout'),
      ],
    ];
  }

  Widget evidence(dynamic data) {
    if (data is List) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [for (final v in data) evidence(v)],
      );
    }
    if (data is Map) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          for (final e in data.entries)
            Padding(
              padding: const EdgeInsets.only(top: 8),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    displayWords(e.key),
                    style: Theme.of(context).textTheme.labelLarge,
                  ),
                  evidence(e.value),
                ],
              ),
            ),
        ],
      );
    }
    return SelectableText(data?.toString() ?? 'Unavailable');
  }

  List<Widget> report(InboxRow r) => [
    p.title('${displayWords(r["kind"])} · ${displayWords(r["state"])}'),
    Text(
      '${p.date(r["window_start"])} to ${p.date(r["window_end"])}\n${r["freshness"]} · ${r["currency"] ?? ""}',
    ),
    GuideSpot('pm-summary', Text(r['summary'])),
    evidence(r['content']),
    ExpansionTile(
      title: const Text('Evidence and version'),
      children: [
        SelectableText(r['content_digest']),
        for (final e in r['evidence_media'] ?? []) SelectableText(e),
      ],
    ),
    p.button('Request report PDF', pdf),
    if (download != null)
      p.button(
        'Open PDF · Expires ${p.date(download!["expires_at"])}',
        () => launch(download!['url'], expiry: download!['expires_at']),
      ),
    for (final c in r['comments'] ?? [])
      ListTile(
        title: Text(
          '${displayWords(c["author_party"])} · ${displayWords(c["kind"])} · ${p.date(c["created_at"])}',
        ),
        subtitle: Text(c['body']),
      ),
    if (task == null) action('Respond to report'),
  ];
  @override
  Widget build(BuildContext context) {
    final children = <Widget>[
      Wrap(
        spacing: 8,
        children: [
          p.button('Back', widget.back),
          if (current != null)
            p.button(fees ? 'All fees' : 'All reports', () => load()),
          if (fees || reports)
            p.button(
              fees ? 'Refresh fees' : 'Refresh reports',
              () => load(fees ? current?['obligation']?['id'] : current?['id']),
            ),
        ],
      ),
      if (widget.assignment != null) ...[
        p.title('${widget.assignment!["manager_display_name"]} · Feedback'),
        SelectableText('Assignment · ${widget.assignment!["id"]}'),
        if (task == null && result == null) ...[
          action('Publish rating'),
          action('File complaint'),
        ],
      ] else if (current == null) ...[
        p.title(
          fees
              ? 'Management fees'
              : '${widget.property!.title} · Manager reports',
        ),
        Text(
          fees
              ? 'Up to 500 recent obligations. A charge can remain open during handover.'
              : 'Up to 200 recent submitted reports.',
        ),
        if (records != null && records!.isEmpty)
          const Text('No records available.'),
        for (final r in records ?? <InboxRow>[])
          guideFirst(
            reports && r == records!.first,
            'pm-read',
            ListTile(
              title: Text(
                fees
                    ? '${displayWords(r["charge_type"])} · ${feeAmount(r)}'
                    : displayWords(r['kind']),
              ),
              subtitle: Text(
                fees
                    ? '${r["period_start"]} to ${r["period_end"]} · Due ${r["due_on"]}\n${displayWords(r["state"])}'
                    : '${displayWords(r["state"])} · ${p.date(r["submitted_at"])}\n${r["summary"]}',
              ),
              trailing: const Icon(Icons.chevron_right),
              onTap: busy ? null : () => load(r['id']),
            ),
          ),
      ] else if (fees)
        ...invoice(current!)
      else
        ...report(current!),
      if (task != null) ...form(task!),
      if (result != null) ...[
        Semantics(
          liveRegion: true,
          child: SelectableText(
            '${displayWords(result!["state"])} · ${result!["id"]}',
          ),
        ),
        if (result!['intent_id'] != null) ...[
          const Text('Refresh the invoice to verify collection.'),
          payment(result!),
        ],
      ],
      if (busy) const LinearProgressIndicator(),
      if (p.proof)
        SecurityProof(
          session: p.finderSession,
          api: api,
          busy: busy,
          confirm: p.confirm,
        ),
      if (note != null || p.error != null || p.note != null)
        Semantics(liveRegion: true, child: Text(note ?? p.error ?? p.note!)),
    ];
    return ListView.separated(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      itemCount: children.length,
      itemBuilder: (_, i) => children[i],
      separatorBuilder: (_, _) => const SizedBox(height: 12),
    );
  }
}
