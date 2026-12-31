part of 'owner_operations.dart';

class ClosingPanel extends StatefulWidget {
  const ClosingPanel({
    super.key,
    required this.api,
    required this.money,
    required this.saved,
    required this.session,
    required this.workspace,
    required this.sale,
    required this.picking,
    required this.disabled,
  });
  final SessionController session;
  final String Function(int) money;
  final ValueChanged<PersonalSale> saved;
  final Gateway api;
  final Workspace workspace;
  final PersonalSale sale;
  final bool disabled;
  final ValueChanged<bool> picking;
  @override
  State<ClosingPanel> createState() => _ClosingState();
}

class _ClosingState extends State<ClosingPanel>
    with AutomaticKeepAliveClientMixin
    implements _DocumentHost {
  bool busy = false, checked = false, proof = false;
  final fields = <String, TextEditingController>{};

  String? error, note, last, key;
  InboxRow? reference;

  CloseCommand? command;

  VoidCallback? stop;
  @override
  Gateway get api => widget.api;
  @override
  ValueChanged<bool> get picking => widget.picking;
  @override
  ValueChanged<VoidCallback?> get cancel => (f) {
    if (mounted) {
      setState(() => stop = f);
    }
  };
  @override
  _RunLease get run => request;
  bool get active =>
      mounted &&
      widget.session.signedIn &&
      widget.session.current == widget.workspace;
  bool get disabled => busy || widget.disabled || stop != null;
  @override
  void dispose() {
    stop?.call();
    for (final c in fields.values) {
      c.dispose();
    }
    super.dispose();
  }

  TextEditingController input(String name) =>
      fields.putIfAbsent(name, () => TextEditingController());
  String value(String name) => input(name).text.trim();
  Future<T?> request<T>(Future<T> Function(Session) action) async {
    if (!active || busy || widget.disabled) {
      return null;
    }
    setState(() {
      busy = true;
      error = note = null;
    });
    try {
      await widget.session.waitUntilIdle();
      if (!active) {
        return null;
      }
      final result = await widget.session.canonicalRequest(action);
      if (!active) {
        return null;
      }
      if (result == null) {
        throw widget.session.problem ?? Problem.unavailable;
      }
      return result;
    } catch (e) {
      if (!active) {
        return null;
      }
      if (e == Problem.stepUp) {
        proof = true;
      }
      if (e == Problem.denied ||
          e == Problem.revoked ||
          e == Problem.conflict) {
        reset();
      }
      error = e is Problem ? e.message : 'Check the sale details and retry.';
      return null;
    } finally {
      if (active) {
        setState(() => busy = false);
      }
    }
  }

  Future<void> confirm(String method, String code, String? challenge) async {
    final ok = await request(
      (s) => api.confirmAccountProof(s, method, code, challenge: challenge),
    );
    if (ok == true && active) {
      setState(() {
        proof = false;
        note = 'Security confirmed. Check the details before submitting again.';
      });
    }
  }

  Widget button(String text, VoidCallback action) =>
      OutlinedButton(onPressed: disabled ? null : action, child: Text(text));
  Widget menu(
    String label,
    List<String> items,
    String current,
    ValueChanged<String> change,
  ) => DropdownButtonFormField<String>(
    decoration: InputDecoration(labelText: label),
    isExpanded: true,
    initialValue: current,
    items: [
      for (final v in items)
        DropdownMenuItem(value: v, child: Text(displayWords(v))),
    ],
    onChanged: disabled ? null : (v) => setState(() => change(v!)),
  );
  final evidence = <String?>[null];
  String kind = 'DOCUMENT', attestation = 'OWNER', settlement = '';
  bool mandatory = false;
  SaleTransfer? transfer;
  PersonalSale get sale => widget.sale;
  static const labels = {
    CloseCommand.accept: 'Accept offer',
    CloseCommand.counter: 'Make counter-offer',
    CloseCommand.decline: 'Decline offer',
    CloseCommand.add: 'Add milestone',
    CloseCommand.waive: 'Waive milestone',
    CloseCommand.evidence: 'Record evidence',
    CloseCommand.advance: 'Advance sale',
    CloseCommand.transfer: 'Open ownership transfer',
  };
  void reset([CloseCommand? action, InboxRow? row]) {
    for (final c in fields.values) {
      c.clear();
    }
    command = action;
    reference = row;
    kind = 'DOCUMENT';
    attestation = 'OWNER';
    settlement = '';
    proof = checked = mandatory = false;
    note = error = null;
    evidence
      ..clear()
      ..add(null);
  }

  void report(String text) => setState(() => error = text);
  bool validCode(String key) =>
      RegExp(r'^[A-Z][A-Z0-9_]{1,63}$').hasMatch(value(key));
  int? amount(String key) {
    if (!RegExp(r'^[1-9][0-9]*$').hasMatch(value(key))) return null;
    final parsed = int.tryParse(value(key));
    return parsed != null && parsed <= 9007199254740991 ? parsed : null;
  }

  Future<void> submit() async {
    final action = command;
    if (action == null || !checked || proof || disabled) return;
    final data = <String, dynamic>{};
    switch (action) {
      case CloseCommand.accept:
        if (settlement.isEmpty) {
          report('Choose how the buyer will settle this purchase.');
          return;
        }
        if (value('reservation').isNotEmpty) {
          final n = amount('reservation');
          if (n == null || n >= reference!['amount_minor']) {
            report('Enter a positive deposit below the offered price.');
            return;
          }
          data['reservation_minor'] = n;
        }
        data['decision'] = 'ACCEPT';
        data['settlement'] = settlement;
        if (value('date').isNotEmpty) {
          data['target_closing_date'] = value('date');
        }
      case CloseCommand.counter:
        final terms = value(
          'terms',
        ).split('\n').map((v) => v.trim()).where((v) => v.isNotEmpty).toList();
        if (amount('price') == null ||
            terms.length > 10 ||
            terms.any((v) => v.length > 200)) {
          report(
            'Check the amount and enter up to ten conditions of 200 characters each.',
          );
          return;
        }
        data.addAll({
          'decision': 'COUNTER',
          'counter_amount_minor': amount('price'),
          'counter_conditions': terms,
        });
      case CloseCommand.decline:
      case CloseCommand.waive:
        if (action == CloseCommand.waive || value('reason').isNotEmpty) {
          if (!validCode('reason')) {
            report(
              'Enter a reason code with 2 to 64 uppercase letters, digits or underscores starting with a letter.',
            );
            return;
          }
          data['reason_code'] = value('reason');
        }
        if (action == CloseCommand.waive) {
          data.addAll({'action': 'WAIVE', 'code': reference!['code']});
        } else {
          data['decision'] = 'DECLINE';
        }
      case CloseCommand.advance:
        data['to'] = sale.nextStage;
      case CloseCommand.add:
        if (!validCode('code') || value('title').isEmpty) {
          report('Enter a title and a unique code such as HANDOVER_KEYS.');
          return;
        }
        data.addAll({
          'action': 'ADD',
          'code': value('code'),
          'title': value('title'),
          'kind': kind,
          'required_for_completion': mandatory,
        });
      case CloseCommand.evidence:
        if (evidence.contains(null) ||
            evidence.toSet().length != evidence.length) {
          report('Wait for each distinct document to pass scanning.');
          return;
        }
        data.addAll({
          'action': 'EVIDENCE',
          'code': reference!['code'],
          'evidence_media_ids': evidence.toList(),
          'attestation': attestation,
        });
      case CloseCommand.transfer:
        if (value('email').isEmpty ||
            value('email').toLowerCase() != value('repeat').toLowerCase()) {
          report('Enter the same buyer email address twice.');
          return;
        }
        data.addAll({'to_email': value('email'), 'reason': value('reason')});
    }
    final digest = jsonEncode([
      sale.id,
      sale.version,
      reference?['id'],
      action.name,
      data,
    ]);
    if (last != digest) {
      last = digest;
      key = api.newIntent();
    }
    if (action == CloseCommand.transfer) {
      final result = await request(
        (s) => api.saleTransfer(
          s,
          widget.workspace,
          sale,
          data['to_email'],
          data['reason'],
          key!,
        ),
      );
      if (active && result != null) {
        setState(() {
          reset();
          transfer = result;
        });
      }
    } else {
      final result = await request(
        (s) => api.changeClosing(
          s,
          widget.workspace,
          sale,
          action,
          data,
          key!,
          target: reference,
        ),
      );
      if (active && result != null) {
        setState(() {
          reset();
          last = key = null;
        });
        widget.saved(result);
      }
    }
  }

  Widget field(String name, String label, int max, {bool number = false}) =>
      TextField(
        controller: input(name),
        enabled: !disabled,
        maxLength: max,
        maxLines: name == 'terms' ? 4 : 1,
        keyboardType: number
            ? TextInputType.number
            : name == 'terms'
            ? TextInputType.multiline
            : ['email', 'repeat'].contains(name)
            ? TextInputType.emailAddress
            : TextInputType.text,
        decoration: InputDecoration(labelText: label),
      );
  Future<void> date() async {
    final now = DateTime.now();
    final selected = await showDatePicker(
      context: context,
      firstDate: now,
      lastDate: DateTime(now.year + 100),
    );
    if (active && selected != null) {
      setState(
        () => input('date').text = selected.toIso8601String().split('T').first,
      );
    }
  }

  Widget action(CloseCommand a, [InboxRow? row]) => OutlinedButton(
    onPressed: disabled ? null : () => setState(() => reset(a, row)),
    child: Text(labels[a]!),
  );
  List<Widget> form(CloseCommand a) => [
    Text(labels[a]!, style: Theme.of(context).textTheme.titleLarge),
    Text('Property · ${sale.property}'),
    if (reference?['buyer_display_name'] != null) ...[
      Text(
        '${reference!["buyer_display_name"]} · ${widget.money(reference!["amount_minor"])}',
      ),
      for (final term in reference!['conditions']) Text('• $term'),
      if (a != CloseCommand.decline)
        const Text(
          'Review all buyer conditions and co-owner consents. This decision can bind you.',
        ),
    ],
    if (reference?['title'] != null) Text(reference!['title']),
    if (a == CloseCommand.accept) ...[
      const Text(
        'Accepting supersedes other offers and may pause a listing. No funds are transferred here.',
      ),
      DropdownButtonFormField<String>(
        decoration: const InputDecoration(labelText: 'Settlement method'),
        isExpanded: true,
        items: const [
          DropdownMenuItem(value: 'PLATFORM', child: Text('Payment Service')),
          DropdownMenuItem(
            value: 'OFF_PLATFORM',
            child: Text('External with buyer confirmation'),
          ),
        ],
        onChanged: disabled ? null : (v) => setState(() => settlement = v!),
      ),
      field(
        'reservation',
        'Optional deposit · ${sale.currency} minor units',
        16,
        number: true,
      ),
      OutlinedButton.icon(
        onPressed: disabled ? null : date,
        icon: const Icon(Icons.calendar_today_outlined),
        label: Text(
          value('date').isEmpty
              ? 'Target closing date'
              : 'Target · ${value("date")}',
        ),
      ),
      if (value('date').isNotEmpty)
        TextButton(
          onPressed: disabled ? null : () => setState(input('date').clear),
          child: const Text('Remove date'),
        ),
    ],
    if (a == CloseCommand.counter) ...[
      field(
        'price',
        'Counter · ${sale.currency} minor units',
        16,
        number: true,
      ),
      field('terms', 'Conditions, one per line', 2010),
    ],
    if (a == CloseCommand.decline || a == CloseCommand.waive)
      field(
        'reason',
        a == CloseCommand.waive
            ? 'Waiver reason code'
            : 'Reason code (optional)',
        64,
      ),
    if (a == CloseCommand.add) ...[
      field('code', 'Milestone code', 64),
      field('title', 'Milestone title', 200),
      menu('Milestone type', saleKinds, kind, (v) => kind = v),
      CheckboxListTile(
        value: mandatory,
        title: const Text('Require this milestone for completion'),
        onChanged: disabled ? null : (v) => setState(() => mandatory = v!),
      ),
    ],
    if (a == CloseCommand.evidence) ...[
      if (reference!['kind'] == 'PAYMENT')
        const Text(
          'External settlement stays pending until the buyer confirms payment.',
        )
      else
        menu(
          'Evidence provided by',
          const ['OWNER', 'PROFESSIONAL', 'PROVIDER'],
          attestation,
          (v) => attestation = v,
        ),
      for (var i = 0; i < evidence.length; i++)
        IgnorePointer(
          ignoring: disabled,
          child: _AgreementFile(
            parent: this,
            kind: 'SALE_EVIDENCE',
            label: 'Milestone document ${i + 1}',
            ready: (v) {
              if (active &&
                  command == CloseCommand.evidence &&
                  i < evidence.length) {
                setState(() => evidence[i] = v);
              }
            },
          ),
        ),
      if (evidence.length < 20)
        button('Attach another file', () => setState(() => evidence.add(null))),
      if (evidence.length > 1)
        button('Remove last file', () => setState(() => evidence.removeLast())),
    ],
    if (a == CloseCommand.advance) ...[
      Text(
        'Move from ${displayWords(sale.status)} to ${displayWords(sale.nextStage!)}.',
      ),
      if (sale.nextStage == 'COMPLETED')
        const Text(
          'Completing the sale can mark a listing sold and close the data room. Ownership requires a separate transfer.',
        ),
    ],
    if (a == CloseCommand.transfer) ...[
      const Text(
        'Opening a case puts the whole property on hold, restricts new work and can pause listings. Confirm the buyer’s owner account email. Buyer acceptance, supporting evidence and review are required.',
      ),
      field('email', 'Buyer email address', 254),
      field('repeat', 'Confirm buyer address', 254),
      field('reason', 'Transfer note', 2000),
    ],
    CheckboxListTile(
      value: checked,
      title: const Text(
        'I have checked the sale terms and confirm this decision',
      ),
      onChanged: disabled ? null : (v) => setState(() => checked = v!),
    ),
    if (proof)
      SecurityProof(
        session: widget.session,
        api: api,
        busy: busy,
        confirm: confirm,
      ),
    FilledButton(
      onPressed: !checked || proof || disabled ? null : submit,
      child: Text('Confirm ${labels[a]!.toLowerCase()}'),
    ),
    button('Go back without changes', () => setState(reset)),
  ];
  Widget heading(String text) =>
      Text(text, style: Theme.of(context).textTheme.titleLarge);
  List<Widget> overview() => [
    heading('Offers'),
    if (sale.offers.isEmpty) const Text('No offers received.'),
    for (final o in sale.offers) ...[
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text(
          '${widget.money(o["amount_minor"])} · ${displayWords(o["status"])}',
        ),
        subtitle: Text(
          [
            '${o["buyer_display_name"]} · ${displayWords(o["made_by"])} · ${displayWords(o["financing"])}',
            ...o["conditions"],
            'Expiry · ${DateTime.parse(o["expires_at"]).toLocal()}',
          ].join('\n'),
        ),
      ),
      if (sale.status == 'OFFERING' &&
          o['status'] == 'SUBMITTED' &&
          o['made_by'] == 'BUYER' &&
          DateTime.parse(o['expires_at']).isAfter(DateTime.now()))
        Wrap(
          spacing: 8,
          children: [
            action(CloseCommand.accept, o),
            action(CloseCommand.counter, o),
            action(CloseCommand.decline, o),
          ],
        ),
      const Divider(),
    ],
    if (sale.raw['accepted_offer_id'] != null || sale.milestones.isNotEmpty)
      heading('Closing checklist'),
    if (sale.canChange && sale.raw['accepted_offer_id'] != null)
      action(CloseCommand.add),
    for (final m in sale.milestones) ...[
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text(m['title']),
        subtitle: Text(
          [
            displayWords(m['status']),
            m['required_for_completion'] ? 'Required' : 'Optional',
            displayWords(m['kind']),
            if (m['amount_minor'] != null) widget.money(m['amount_minor']),
            if (m['settlement'] == 'PLATFORM')
              'Payment Service · ${widget.money(m["paid_minor"])}',
            if (m['settlement'] == 'OFF_PLATFORM') 'External settlement',
            if (m['due_date'] != null) 'Due ${m["due_date"]}',
            if (m['waived_reason'] != null)
              'Waiver · ${displayWords(m["waived_reason"])}',
            if (m['evidence_media_ids'].isNotEmpty)
              'Evidence files · ${m["evidence_media_ids"].length}',
          ].join(' · '),
        ),
      ),
      if (sale.canChange &&
          pendingMilestones.contains(m['status']) &&
          m['settlement'] != 'PLATFORM')
        Wrap(
          spacing: 8,
          children: [
            action(CloseCommand.evidence, m),
            if (m['kind'] != 'PAYMENT') action(CloseCommand.waive, m),
          ],
        ),
      const Divider(),
    ],
    if (sale.nextStage != null) ...[
      Text('Next stage · ${displayWords(sale.nextStage!)}'),
      if (sale.blockedBy != null)
        Text(sale.blockedBy!)
      else
        action(CloseCommand.advance),
    ],
    if (sale.status == 'COMPLETED')
      if (sale.raw['unit_id'] != null)
        const Text(
          'A unit sale cannot transfer ownership of the entire property.',
        )
      else if (transfer != null)
        Text(
          'Ownership case ${transfer!.id} · ${displayWords(transfer!.status)}. Buyer acceptance and platform review are separate steps.',
        )
      else
        action(CloseCommand.transfer),
  ];
  @override
  bool get wantKeepAlive => true;
  @override
  Widget build(BuildContext context) {
    super.build(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      spacing: 12,
      children: [
        if (command == null) ...overview() else ...form(command!),
        if (busy) const LinearProgressIndicator(),
        if (error != null || note != null)
          Semantics(liveRegion: true, child: Text(error ?? note!)),
      ],
    );
  }
}
