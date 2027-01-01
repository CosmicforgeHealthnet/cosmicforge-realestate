part of 'owner_operations.dart';

class _ManagementTerms extends StatefulWidget {
  const _ManagementTerms(this.parent, this.initial, this.exit);
  final _ManagerState parent;
  final String initial;
  final VoidCallback exit;
  @override
  State<_ManagementTerms> createState() => _ManagementTermsState();
}

class _ManagementTermsState extends State<_ManagementTerms> {
  _ManagerState get p => widget.parent;
  bool get busy => p.disabled;
  final scroll = ScrollController();
  final fields = <String, TextEditingController>{};
  TextEditingController input(String name) =>
      fields.putIfAbsent(name, () => TextEditingController());
  String value(String name) => input(name).text.trim();
  List<String> list(String name) =>
      value(name).split(RegExp(r'[\s,]+')).where((v) => v.isNotEmpty).toList();
  InboxRow? item, ended;
  List<dynamic> assignments = [];
  String? issue, key, last;
  AgreementChoice? decision;
  bool billing = false;
  bool confirmed = false;
  DateTime? effective;

  @override
  void initState() {
    super.initState();
    input('ref').text = widget.initial;
    if (widget.initial.isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) load();
      });
    }
  }

  @override
  void dispose() {
    for (final c in fields.values) {
      c.dispose();
    }
    scroll.dispose();
    super.dispose();
  }

  void reset() {
    decision = null;
    confirmed = false;
    effective = null;
    issue = null;
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  void display(InboxRow r) {
    reset();
    item = null;
    ended = null;
    assignments = [];
    if (r['pm_termination'] != null) {
      ended = r;
      input('change').clear();
      return;
    }
    item = r['agreement'] ?? r;
    assignments = r['assignment_ids'] ?? [];
    input('change').text = item!['agreement_id'] != null ? item!['id'] : '';
  }

  Future<void> load({String? change}) async {
    if (busy) return;
    final id = value('ref');
    final result = await p.request(
      (s) => p.api.managerTerms(s, p.finderWorkspace, id, change: change),
    );
    if (mounted && p.active && result != null) setState(() => display(result));
  }

  void select(AgreementChoice op) {
    final t = item!['terms'];
    setState(() {
      decision = op;
      confirmed = false;
      issue = null;
      effective = null;
      input('reason').clear();
      input('price').clear();
      input('months').text = t['term']['months'].toString();
      input('units').text = (t['scope']['items'] as List)
          .expand((s) => s['unit_ids'] as List)
          .join(', ');
      input('addons').text = (t['price']['addons'] ?? []).join(', ');
      if (scroll.hasClients) scroll.jumpTo(0);
    });
  }

  Future<void> submit() async {
    if (!confirmed || decision == null || busy || p.proof) return;
    final op = decision!, r = item!;
    final why = value('reason'),
        units = list('units'),
        extras = list('addons'),
        book = value('price'),
        months = int.tryParse(value('months'));
    if (op == AgreementChoice.propose &&
        (effective == null || months == null || months < 1 || months > 36)) {
      setState(
        () =>
            issue = 'Choose an effective date and a term from 1 to 36 months.',
      );
      return;
    }
    if (![AgreementChoice.sign, AgreementChoice.accept].contains(op) &&
        why.length < 3) {
      setState(() => issue = 'Give a reason with at least three characters.');
      return;
    }
    final fingerprint = jsonEncode([
      op.name,
      r['id'],
      r['digest'],
      r['version'],
      why,
      units,
      extras,
      book,
      months,
      effective?.toIso8601String(),
    ]);
    if (fingerprint != last) {
      last = fingerprint;
      key = p.api.newIntent();
    }
    setState(() => issue = null);
    final result = await p.request(
      (s) => p.api.decideTerms(
        s,
        p.finderWorkspace,
        r,
        op,
        key!,
        reason: why,
        units: units,
        extras: extras,
        months: months,
        effective: effective,
        book: book.isEmpty ? null : book,
      ),
    );
    if (!mounted || !p.active || result == null) return;
    key = last = null;
    setState(() => display(result));
  }

  Widget text(
    String label,
    String name, {
    int length = 36,
    bool number = false,
  }) => TextField(
    controller: input(name),
    enabled: !busy,
    maxLength: length,
    keyboardType: number ? TextInputType.number : TextInputType.text,
    decoration: InputDecoration(labelText: label),
  );
  String label(AgreementChoice op) => switch (op) {
    AgreementChoice.sign => 'Accept agreement',
    AgreementChoice.end => 'End agreement',
    AgreementChoice.propose => 'Propose amendment',
    AgreementChoice.accept => 'Accept amendment',
    AgreementChoice.decline => 'Decline amendment',
  };
  Widget action(AgreementChoice op) => p.button(label(op), () => select(op));
  Future<void> choose() async {
    final now = DateTime.now();
    final date = await showDatePicker(
      context: context,
      firstDate: now,
      lastDate: DateTime(now.year + 5),
    );
    if (mounted && date != null) setState(() => effective = date);
  }

  List<Widget> form(AgreementChoice op) => [
    p.title(label(op)),
    SelectableText('Reference · ${item!["id"]}\nVersion · ${item!["digest"]}'),
    if (op == AgreementChoice.propose) ...[
      const Text('Request a new quote. Review it before accepting a change.'),
      text(
        'Total term from the original start, in months',
        'months',
        length: 2,
        number: true,
      ),
      p.button(
        effective == null
            ? 'Choose effective date'
            : 'Effective · ${effective!.toIso8601String().substring(0, 10)}',
        choose,
      ),
      text('Replacement price book reference (optional)', 'price'),
      text('Unit references, separated by commas', 'units', length: 39000),
      const Text('Leave units empty to include all currently active units.'),
      text('Extra service keys, separated by commas', 'addons', length: 1800),
    ],
    if (![AgreementChoice.sign, AgreementChoice.accept].contains(op))
      text('Reason', 'reason', length: 500),
    if (op == AgreementChoice.end)
      const Text(
        'Access ends immediately. Handover and outstanding balances may remain open.',
      ),
    CheckboxListTile(
      value: confirmed,
      onChanged: busy ? null : (v) => setState(() => confirmed = v!),
      title: Text(
        op == AgreementChoice.sign
            ? 'I confirm this action for the exact version shown. I authorise the listed role permissions on activation.'
            : 'I confirm this action for the exact version shown.',
      ),
    ),
    FilledButton(
      onPressed: busy || !confirmed || p.proof ? null : submit,
      child: Text('Confirm ${label(op).toLowerCase()}'),
    ),
    p.button('Return to terms', () => setState(reset)),
  ];
  List<Widget> details(InboxRow r) {
    final t = r['terms'],
        service = t['service'],
        price = t['price'],
        term = t['term'],
        pr = r['proration'];
    final change = r['agreement_id'] != null,
        state = r['state'],
        owner = ownerSignedTerms(r);
    String fee(int amount) => formatAmount(price['currency'], amount);
    final role = serviceRoles[service["service_code"]];
    return [
      p.title('${service["name"]} · ${displayWords(state)}'),
      SelectableText(
        'Agreement · ${value("ref")}\n${change ? "Amendment · ${r["id"]}" : "Version · ${r["version_number"]}"}',
      ),
      Text(
        '${term["starts_on"]} to ${term["ends_on"]} · ${term["months"]} months\n${displayWords(term["renewal"])}',
      ),
      SelectableText(
        'Owner · ${t["parties"]["source_party_id"]}\nManager profile · ${t["parties"]["manager"]["profile_id"]}',
      ),
      for (final site in t['scope']['items'])
        ExpansionTile(
          title: Text('${site["region_code"]} · ${site["property_id"]}'),
          children: [SelectableText(site['unit_ids'].join(' · '))],
        ),
      p.title(
        '${price["estimated"] ? "Estimated fee" : "Fee"} · ${fee(price["total_minor"])} · ${displayWords(price["interval"])}',
      ),
      for (final l in price['lines'])
        Text(
          '${l["description"]} · ${l["quantity"]} × ${fee(l["unit_amount_minor"])}\n${fee(l["amount_minor"])}',
        ),
      Text(
        '${price["formula"]}\nGross · ${fee(price["gross_minor"])} · Tax · ${fee(price["tax_minor"])}',
      ),
      if ((price['addons'] ?? []).isNotEmpty)
        Text('Extras · ${price["addons"].join(", ")}'),
      if (change) ...[
        p.title('Change ${r["number"]} · ${r["effective_on"]}'),
        Text(
          '${r["reason"]} · ${r["requested_by_party"]}\n${(r["changes"] ?? []).join(", ")}\nExpires ${p.date(r["expires_at"])}\n${r["state_reason"] ?? ""}',
        ),
        Text(
          '${pr["method"]}\nCredit · ${fee(pr["credit_minor"])}\nCharge · ${fee(pr["charge_minor"])}\nAdjustment · ${fee(pr["adjustment_minor"])}',
        ),
        for (final k in ['outgoing', 'incoming'])
          Text(
            '${displayWords(k)} · ${fee(pr[k]["total_minor"])}\n${pr[k]["remaining_days"]} of ${pr[k]["period_days"]} days · ${fee(pr[k]["amount_minor"])}',
          ),
      ],
      p.title('Responsibilities and access'),
      Text(
        '${t["obligations"]["manager"]}\n${t["obligations"]["owner"]}\nReports · ${t["reporting"]}',
      ),
      Text(
        'Package requests · ${(t["permissions"]["requested_capabilities"] ?? []).join(" · ")}\nGranted by ${t["permissions"]["granted_by"]}',
      ),
      if (state == 'PENDING_SIGNATURES' && role != null) ...[
        p.title('Access granted at activation · ${displayWords(role)}'),
        const Text(
          'The role can grant more access than the package requests. Review every permission before signing.',
        ),
        for (final capability in initialGrants[role]!) Text(capability),
      ] else if (state == 'PENDING_SIGNATURES')
        const Text(
          'This service has no recognised assignment role. Acceptance is unavailable.',
        ),
      if ((service['inclusions'] ?? []).isNotEmpty)
        Text('Includes · ${service["inclusions"].join(", ")}'),
      if ((service['exclusions'] ?? []).isNotEmpty)
        Text('Excludes · ${service["exclusions"].join(", ")}'),
      Text(
        '${service["description"]}\n${service["terms"]}\n${t["fees"]}\n${t["cancellation"]}',
      ),
      Text(
        '${t["termination"]["notice_days"]} days’ notice · ${t["termination"]["handover"]}\n${t["signature"]}',
      ),
      for (final a in r['acceptances'] ?? [])
        Text('${a["party"]} accepted · ${p.date(a["accepted_at"])}'),
      ExpansionTile(
        title: const Text('Full terms and version references'),
        children: [
          SelectableText('Digest · ${r["digest"]}'),
          SelectableText(const JsonEncoder.withIndent('  ').convert(t)),
        ],
      ),
      for (final b in r['bindings'] ?? [])
        SelectableText(
          '${b["status"]} · Permission version ${b["permission_version"]}\nAssignment · ${b["source_assignment_id"]}\nProperty · ${b["property_id"]}',
        ),
      for (final a in assignments) SelectableText('Assigned · $a'),
      if (r['termination_requested_by'] != null)
        Text(
          'Termination requested by ${r["termination_requested_by"]} · ${r["termination_effective_on"] ?? ""}\n${r["termination_reason"] ?? ""}',
        ),
      if (r['handover_case_id'] != null)
        SelectableText('Handover · ${r["handover_case_id"]}'),
      if (r['open_amendment_id'] != null)
        p.button(
          'Review proposed change',
          () => load(change: r['open_amendment_id']),
        ),
      if (['SIGNED', 'ACTIVE', 'EXPIRED', 'TERMINATED'].contains(state))
        p.button(
          'Review management fees',
          () => setState(() => billing = true),
        ),
      if (!owner && state == 'PENDING_SIGNATURES' && role != null)
        action(AgreementChoice.sign),
      if (state == 'ACTIVE' &&
          r['open_amendment_id'] == null &&
          r['termination_effective_on'] == null)
        action(AgreementChoice.propose),
      if (['ACTIVE', 'SIGNED'].contains(state)) action(AgreementChoice.end),
      if (change && !owner && state == 'QUOTED') action(AgreementChoice.accept),
      if (change && ['QUOTED', 'PENDING_SOURCE'].contains(state))
        action(AgreementChoice.decline),
    ];
  }

  @override
  Widget build(BuildContext context) {
    if (billing) {
      return _ManagerOversight(p, () {
        setState(() => billing = false);
        load();
      }, agreement: item);
    }
    final children = <Widget>[
      Wrap(
        spacing: 8,
        children: [
          p.button('Back to manager requests', widget.exit),
          if ((item != null || ended != null) && decision == null)
            p.button('Refresh agreement', () => load()),
          if (item?['agreement_id'] != null && decision == null)
            p.button('Refresh change', () => load(change: item!['id'])),
        ],
      ),
      if (ended != null) ...[
        p.title('Termination · ${displayWords(ended!["pm_termination"])}'),
        SelectableText(
          'Agreement · ${ended!["agreement_id"]}\nAssignments revoked · ${ended!["revoked_assignment_ids"].length}',
        ),
        for (final id in ended!['revoked_assignment_ids']) SelectableText(id),
        if (ended!['pm_termination'] == 'PENDING')
          const Text(
            'Access on the listed assignments has ended. The manager service is still recording termination.',
          ),
      ] else if (item == null) ...[
        p.title('Review a management agreement'),
        text('Agreement reference', 'ref'),
        text('Amendment reference (optional)', 'change'),
        p.button(
          'Review terms',
          () => load(change: value('change').isEmpty ? null : value('change')),
        ),
      ] else if (decision == null)
        ...details(item!)
      else
        ...form(decision!),
      if (busy) const LinearProgressIndicator(),
      if (p.proof)
        SecurityProof(
          session: p.finderSession,
          api: p.api,
          busy: busy,
          confirm: p.confirm,
        ),
      if (issue != null || p.error != null || p.note != null)
        Semantics(liveRegion: true, child: Text(issue ?? p.error ?? p.note!)),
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
