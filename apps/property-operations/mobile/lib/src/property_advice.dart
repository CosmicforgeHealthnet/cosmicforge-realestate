part of 'professional_services.dart';

class _Advice extends StatefulWidget {
  const _Advice(this.area, this.card, this.back);
  final ProfessionalServices area;
  final Offering? card;
  final VoidCallback back;
  @override
  State<_Advice> createState() => _AdviceState();
}

class _AdviceState extends State<_Advice> {
  Gateway get api => widget.area.api;
  Workspace get w => widget.area.workspace;
  SessionController get session => widget.area.session;
  final scroll = ScrollController();
  final scope = TextEditingController(),
      note = TextEditingController(),
      reference = TextEditingController(),
      currency = TextEditingController(text: 'NGN');
  String? error,
      status,
      subject,
      purpose,
      due,
      choice,
      fee,
      reason,
      finding,
      previous,
      intent,
      next;
  String target = 'maintenance_request';
  int? days, rating;
  bool sale = false, busy = false, ack = false, checked = false, saved = false;
  final categories = <String>{};
  Practitioner? person;
  List<AdviceRecord>? items;
  AdviceRecord? selected;
  Map<String, String> places = {};
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  @override
  void dispose() {
    for (final c in [scope, note, reference, currency]) {
      c.dispose();
    }
    scroll.dispose();
    super.dispose();
  }

  void reset() {
    ack = checked = saved = false;
    choice = fee = reason = finding = error = null;
    days = rating = null;
    note.clear();
    reference.clear();
    categories.clear();
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  void invalid() => setState(
    () => error = 'Check the selections and complete the required details.',
  );
  Future<void> run(Future<void> Function() task) async {
    if (busy || !mounted) return;
    setState(() {
      busy = true;
      error = null;
    });
    try {
      await session.waitUntilIdle();
      if (!mounted || session.current != w) return;
      await task();
    } on Problem catch (e) {
      error = e.message;
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  T require<T>(T? value) {
    if (!mounted || session.current != w || value == null) {
      throw session.problem ?? Problem.conflict;
    }
    return value;
  }

  Future<void> load([String? after]) => run(() async {
    reset();
    selected = null;
    items = null;
    subject = null;
    places = {};
    next = null;
    if (widget.card == null) {
      items = require(
        await session.scopedRequest(w, (s) => api.adviceList(s, w, status)),
      );
    } else if (!sale) {
      final page = require(
        await session.scopedRequest(
          w,
          (s) => api.mappedProperties(s, w, after),
        ),
      );
      places = {
        for (final p in page.rows) p.id: '${displayWords(p.status)} · ${p.id}',
      };
      next = page.next;
    } else {
      final page = require(
        await session.workspaceRequest(
          (s) => api.salePage(s, w, cursor: after),
        ),
      );
      places = {
        for (final a in page.items)
          a.id:
              '${displayWords(a.raw["sale_kind"])} · ${displayWords(a.status)} · ${a.id}',
      };
      next = page.cursor;
    }
    top();
  });
  Future<void> read(AdviceRecord a) => run(() async {
    final r = require(
      await session.scopedRequest(w, (s) => api.adviceRead(s, w, a)),
    );
    reset();
    selected = r;
    top();
  });
  String keyFor(Object data) {
    final key = jsonEncode([w.id, data]);
    if (previous != key) {
      previous = key;
      intent = api.newRequestReference();
    }
    return intent!;
  }

  Future<void> submit() async {
    final a = selected;
    if (a == null) {
      final cur = currency.text.trim().toUpperCase();
      if (person == null ||
          subject == null ||
          purpose == null ||
          scope.text.trim().isEmpty ||
          !RegExp(r'^[A-Z]{3}$').hasMatch(cur)) {
        return invalid();
      }
      final key = keyFor([
        widget.card!.id,
        person!.id,
        subject,
        sale,
        purpose,
        scope.text,
        cur,
        due,
      ]);
      return run(() async {
        selected = require(
          await session.scopedRequest(
            w,
            (s) => api.requestAdvice(
              s,
              w,
              widget.card!,
              person!,
              property: sale ? null : subject,
              sale: sale ? subject : null,
              purpose: purpose!,
              scope: scope.text,
              currency: cur,
              due: due,
              intent: key,
            ),
            write: true,
          ),
        );
        reset();
        saved = true;
        previous = null;
        top();
      });
    }
    final text = note.text.trim();
    if (!checked ||
        choice == 'APPOINT' &&
            (fee == null || a.raw['conflict_declared'] == true && !ack) ||
        choice == 'CANCEL' && reason == null ||
        choice == 'RATE' && rating == null ||
        choice == 'GRANT_DATA_ROOM' && (categories.isEmpty || days == null) ||
        choice == 'DISPUTE_REPORT' && text.isEmpty ||
        finding != null && !uuidV7.hasMatch(reference.text.trim())) {
      return invalid();
    }
    final data = <String, dynamic>{
      if (finding == null) 'action': choice,
      if (choice == 'APPOINT') ...{
        'fee_collection': fee,
        'acknowledge_conflict': ack,
      },
      if (choice == 'CANCEL') 'reason_code': reason,
      if (choice == 'RATE') 'rating': rating,
      if (choice == 'GRANT_DATA_ROOM') ...{
        'categories': categories.toList(),
        'expires_in_days': days,
      },
      if (text.isNotEmpty) 'note': text,
      if (finding != null) ...{
        'target_type': target,
        'target_id': reference.text.trim(),
      },
    };
    final key = keyFor([a.id, a.version, finding, data]);
    return run(() async {
      selected = require(
        await session.scopedRequest(
          w,
          (s) => api.changeAdvice(s, w, a, key, data, finding: finding),
          write: true,
        ),
      );
      reset();
      saved = true;
      previous = null;
      top();
    });
  }

  Widget picker<T extends Object>(
    String label,
    T? value,
    Map<T, String> values,
    ValueChanged<T> change,
  ) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 8),
    child: DropdownButtonFormField<T>(
      key: ValueKey([label, value].join(':')),
      initialValue: value,
      isExpanded: true,
      decoration: InputDecoration(labelText: label),
      items: [
        for (final e in values.entries)
          DropdownMenuItem(
            value: e.key,
            child: Text(e.value, overflow: TextOverflow.ellipsis),
          ),
      ],
      onChanged: (v) {
        if (v != null) {
          setState(() {
            checked = false;
            change(v);
          });
        }
      },
    ),
  );
  Map<String, String> options(List<String> codes) => {
    for (final c in codes) c: displayWords(c),
  };
  List<Widget> create(Offering card) => [
    Text(card.title, style: Theme.of(context).textTheme.titleLarge),
    const Text(
      'Send your scope to a named practitioner. Decide on the quote later.',
    ),
    picker('Practitioner', person, {
      for (final p in card.people) p: '${p.name} · ${p.region} · ${p.issuer}',
    }, (v) => person = v),
    picker(
      'Advice for',
      sale,
      {false: 'Registered property', true: 'Sale due diligence'},
      (v) {
        sale = v;
        load();
      },
    ),
    if (places.isNotEmpty)
      picker(
        sale ? 'Sale record' : 'Property record',
        subject,
        places,
        (v) => subject = v,
      )
    else if (!busy)
      const Text('No records available. Check the workspace register.'),
    if (subject != null) SelectableText(subject!),
    if (next != null)
      TextButton(
        onPressed: () => load(next),
        child: const Text('More records'),
      ),
    TextButton(
      onPressed: () => load(),
      child: const Text('Reload first records'),
    ),
    picker(
      'Reason for advice',
      purpose,
      options(advicePurposes),
      (v) => purpose = v,
    ),
    TextField(
      controller: scope,
      decoration: const InputDecoration(labelText: 'Scope of advice'),
      minLines: 3,
      maxLines: 8,
      maxLength: 4000,
    ),
    TextField(
      controller: currency,
      textCapitalization: TextCapitalization.characters,
      decoration: const InputDecoration(labelText: 'Quote currency'),
      maxLength: 3,
    ),
    TextButton(
      onPressed: () async {
        final d = await showDatePicker(
          context: context,
          firstDate: DateTime.now(),
          lastDate: DateTime(2100),
        );
        if (d != null && mounted) {
          setState(() => due = d.toIso8601String().split('T').first);
        }
      },
      child: Text(due ?? 'Set a due date (optional)'),
    ),
    if (due != null)
      TextButton(
        onPressed: () => setState(() => due = null),
        child: const Text('Remove due date'),
      ),
    FilledButton(
      onPressed: subject == null ? null : submit,
      child: const Text('Send advice request'),
    ),
  ];
  List<Widget> detail(AdviceRecord a) {
    final r = a.raw;
    return [
      Text(a.name, style: Theme.of(context).textTheme.titleLarge),
      Text('${displayWords(a.purpose)} · ${displayWords(a.state)}'),
      Text(a.scope),
      SelectableText('Appointment · ${a.id}'),
      SelectableText(
        r['sale_id'] == null
            ? 'Property · ${r["property_id"]}'
            : 'Sale · ${r["sale_id"]}',
      ),
      if (r['due_by'] != null) Text('Due ${r["due_by"]}'),
      if (r['quote_amount_minor'] != null) ...[
        const Divider(height: 28),
        Text(
          'Quoted fee · ${formatAmount(a.currency, r["quote_amount_minor"])}',
        ),
        Text('Paid · ${formatAmount(a.currency, r["paid_minor"])}'),
        if (r['payment_status'] != null)
          Text(displayWords(r['payment_status'])),
        if (r['fee_collection'] != null)
          Text(displayWords(r['fee_collection'])),
        if (r['quote_valid_until'] != null)
          Text(
            'Quote expires ${DateTime.parse(r["quote_valid_until"]).toLocal()}',
          ),
        Text(
          r['licence_ref'] == null
              ? 'Licence confirmation pending'
              : 'Licence reference · ${r["licence_ref"]}',
        ),
      ],
      if (a.state == 'QUOTING' && !a.choices.contains('APPOINT'))
        const Text(
          'A current quote and confirmed licence are needed to appoint.',
        ),
      if (r['conflict_declared'] == true)
        Text(
          'Declared conflict · ${r["conflict_note"] ?? "Ask for details before appointing."}',
        ),
      if (r['report_media_id'] != null)
        SelectableText(
          '${r["report_signed"] ? "Signed report" : "Report"} · ${r["report_media_id"]}',
        ),
      if (r['data_room_grant_id'] != null)
        SelectableText('Data room grant · ${r["data_room_grant_id"]}'),
      if (r['rating'] != null)
        Text('Rating · ${r["rating"]}/5 ${r["feedback"] ?? ""}'),
      if (r['cancel_reason'] != null) Text(displayWords(r['cancel_reason'])),
      for (final f in a.findings)
        Card(
          child: ListTile(
            title: Text(
              '${displayWords(f["category"])} · ${displayWords(f["severity"])}',
            ),
            subtitle: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(f['summary']),
                if (f['used_in_id'] != null)
                  SelectableText(
                    '${displayWords(f["used_in_type"])} · ${f["used_in_id"]}',
                  )
                else if (['ACCEPTED', 'REPORT_SUBMITTED'].contains(a.state))
                  TextButton(
                    onPressed: () => setState(() {
                      reset();
                      finding = f['id'];
                    }),
                    child: const Text('Link finding'),
                  ),
              ],
            ),
          ),
        ),
      TextButton(
        onPressed: () => read(a),
        child: const Text('Refresh appointment'),
      ),
      Wrap(
        spacing: 8,
        children: [
          for (final act in a.choices)
            OutlinedButton(
              onPressed: () => setState(() {
                reset();
                choice = act;
              }),
              child: Text(displayWords(act)),
            ),
        ],
      ),
      if (choice != null || finding != null) ...[
        const Divider(height: 32),
        Text(
          choice == null ? 'Link finding' : displayWords(choice!),
          style: Theme.of(context).textTheme.titleMedium,
        ),
        if (finding != null) ...[
          Text(a.findings.firstWhere((v) => v['id'] == finding)['summary']),
          picker(
            'Apply to',
            target,
            options(['maintenance_request', 'due_diligence_item']),
            (v) => target = v,
          ),
          TextField(
            controller: reference,
            onChanged: (_) => setState(() => checked = false),
            decoration: const InputDecoration(
              labelText: 'Record reference on this property',
            ),
          ),
        ],
        if (choice == 'APPOINT') ...[
          picker('Fee collection', fee, {
            'PLATFORM': 'Payment Service',
            'OFF_PLATFORM': 'Off platform',
          }, (v) => fee = v),
          const Text(
            'Appointing accepts the quoted fee. Payment requires separate authorisation.',
          ),
          if (r['conflict_declared'] == true)
            CheckboxListTile(
              value: ack,
              onChanged: (v) => setState(() => ack = v!),
              title: const Text('I acknowledge the declared conflict'),
            ),
        ],
        if (choice == 'CANCEL')
          picker(
            'Cancellation reason',
            reason,
            options(['NO_LONGER_NEEDED', 'SCOPE_CHANGED', 'OTHER']),
            (v) => reason = v,
          ),
        if (choice == 'GRANT_DATA_ROOM') ...[
          const Text(
            'Replace any existing access. Choose only the document categories this practitioner needs.',
          ),
          for (final c in adviceCategories)
            CheckboxListTile(
              value: categories.contains(c),
              title: Text(displayWords(c)),
              onChanged: (v) => setState(() {
                checked = false;
                v! ? categories.add(c) : categories.remove(c);
              }),
            ),
          picker('Days of access', days, {
            for (int i = 1; i <= 30; i++) i: '$i',
          }, (v) => days = v),
        ],
        if (choice == 'RATE')
          picker('Rating out of five', rating, {
            for (int i = 1; i <= 5; i++) i: '$i',
          }, (v) => rating = v),
        if (['RATE', 'DISPUTE_REPORT'].contains(choice))
          TextField(
            controller: note,
            maxLines: 4,
            maxLength: 2000,
            onChanged: (_) => setState(() => checked = false),
            decoration: InputDecoration(
              labelText: choice == 'RATE'
                  ? 'Feedback (optional)'
                  : 'Explain the dispute',
            ),
          ),
        CheckboxListTile(
          value: checked,
          title: Text('I have reviewed this action for ${a.name}'),
          onChanged: (v) => setState(() => checked = v!),
        ),
        FilledButton(
          onPressed: checked ? submit : null,
          child: Text(
            'Confirm ${choice == null ? "link" : displayWords(choice!).toLowerCase()}',
          ),
        ),
        TextButton(
          onPressed: () => setState(reset),
          child: const Text('Go back'),
        ),
      ],
    ];
  }

  @override
  Widget build(BuildContext context) {
    final rows = items ?? <AdviceRecord>[];
    final list = widget.card == null && selected == null;
    final header = <Widget>[
      TextButton(
        onPressed: !list && widget.card == null ? () => load() : widget.back,
        child: Text(
          !list && widget.card == null
              ? 'Back to advice'
              : widget.card != null
              ? 'Back to service'
              : 'Back to professionals',
        ),
      ),
      Text(
        'Property and sale advice',
        style: Theme.of(context).textTheme.headlineSmall,
      ),
      Text(w.title),
      if (busy) const LinearProgressIndicator(),
      if (saved)
        Semantics(
          liveRegion: true,
          child: Text('Recorded · ${displayWords(selected!.state)}'),
        ),
      if (selected != null)
        ...detail(selected!)
      else if (widget.card != null)
        ...create(widget.card!)
      else ...[
        const Text(
          'Choose a directory service to request a named practitioner. Review their quote and report here.',
        ),
        picker(
          'Appointment status',
          status ?? '',
          {'': 'All recent appointments', ...options(adviceStates)},
          (v) {
            status = v.isEmpty ? null : v;
            load();
          },
        ),
        TextButton(
          onPressed: () => load(),
          child: const Text('Reload appointments'),
        ),
        if (items != null && rows.isEmpty)
          const Text('No appointments in this view.'),
        if (rows.length == 200)
          const Text(
            'Latest 200 matches. Choose a status to narrow the results.',
          ),
      ],
      if (error != null) Semantics(liveRegion: true, child: Text(error!)),
    ];
    return AbsorbPointer(
      absorbing: busy,
      child: ListView.builder(
        controller: scroll,
        padding: const EdgeInsets.all(20),
        itemCount: header.length + (list ? rows.length : 0),
        itemBuilder: (context, index) {
          if (index < header.length) {
            return Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: header[index],
            );
          }
          final a = rows[index - header.length];
          return ListTile(
            title: Text(a.name),
            subtitle: Text(
              '${displayWords(a.purpose)} · ${displayWords(a.state)}',
            ),
            trailing: const Icon(Icons.chevron_right),
            onTap: () => read(a),
          );
        },
      ),
    );
  }
}
