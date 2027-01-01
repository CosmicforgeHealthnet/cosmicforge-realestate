part of 'professional_services.dart';

class _CompanyAdvice extends StatefulWidget {
  const _CompanyAdvice(this.area, this.card, this.close);
  final ProfessionalServices area;
  final Offering? card;
  final VoidCallback close;
  @override
  State<_CompanyAdvice> createState() => _CompanyAdviceState();
}

class _CompanyAdviceState extends State<_CompanyAdvice> {
  Workspace get w => widget.area.workspace;
  Gateway get api => widget.area.api;
  SessionController get session => widget.area.session;
  final title = TextEditingController(),
      purpose = TextEditingController(),
      reason = TextEditingController(),
      ref = TextEditingController(),
      approval = TextEditingController(),
      evidence = TextEditingController();
  final scroll = ScrollController();
  static const labels = {
    'professional_appointment': 'Request appointment',
    'data_room': 'Open data room',
    'data_room_grant': 'Grant document access',
    'professional_finding': 'Record finding',
    'due_diligence_item': 'Add condition',
  };
  InboxAccess? member;
  InboxPage? places;
  InboxProperty? place;
  CompanyRecord? parent, record;
  List<CompanyRecord>? rows;
  List<InboxRow> history = [];
  String family = 'professional_appointment';
  String? status, action, kind, notice, error, previous, key;
  bool busy = false, checked = false, proof = false;
  int offset = 0;
  bool requesting = false;
  CompanyApprovalTerms? policy;
  String? roomName;
  void edited() {
    checked = false;
    policy = null;
    roomName = null;
  }

  DateTime? ends;
  Practitioner? person;
  Map<String, dynamic> get rule => companyRules[family]!;
  bool get creating => action == 'CREATE';
  Map<String, dynamic>? get move => rule['moves'][action];
  bool get write =>
      place != null && member!.permits(rule['write'], place!.source);
  bool get eligible =>
      write &&
      switch (family) {
        'professional_appointment' => widget.card != null,
        'data_room_grant' => [
          'ACCEPTED',
          'IN_PROGRESS',
          'REPORT_SUBMITTED',
        ].contains(parent?.state),
        'professional_finding' => [
          'IN_PROGRESS',
          'REPORT_SUBMITTED',
        ].contains(parent?.state),
        _ => true,
      };
  List<String> groups(InboxProperty p) => [
    for (final e in companyRules.entries)
      if (e.value['nested'] == false &&
          member!.permits(e.value['read'], p.source))
        e.key,
  ];
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) loadPlaces();
    });
  }

  @override
  void dispose() {
    for (final c in [title, purpose, reason, ref, approval, evidence]) {
      c.dispose();
    }
    scroll.dispose();
    super.dispose();
  }

  void reset() {
    for (final c in [title, purpose, reason, ref, approval, evidence]) {
      c.clear();
    }
    requesting = proof = false;
    edited();
    person = null;
    ends = null;
    action = kind = notice = error = null;
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  T requiredResult<T>(T? value) {
    if (!mounted || session.current != w || value == null) {
      throw session.problem ?? Problem.conflict;
    }
    return value;
  }

  Future<void> run(Future<void> Function() task) async {
    if (!mounted || busy) return;
    setState(() {
      busy = true;
      error = notice = null;
    });
    try {
      await session.waitUntilIdle();
      if (!mounted || session.current != w) return;
      final user = requiredResult(
        await session.canonicalRequest((s) => api.myAuthority(s, w)),
      );
      member = InboxAccess(w, user);
      await task();
    } on Problem catch (e) {
      if (e == Problem.stepUp) proof = true;
      if (e == Problem.denied) {
        place = null;
        record = null;
        rows = null;
        places = null;
        parent = null;
        reset();
      }
      error = e.message;
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  CompanyWork get work =>
      CompanyWork(member!, place!, family, parent: parent?.id);
  Future<void> loadPlaces([String? after]) => run(() async {
    reset();
    places = null;
    place = null;
    parent = null;
    record = null;
    rows = null;
    places = requiredResult(
      await session.scopedRequest(
        w,
        (s) => api.casePlaces(s, member!, after: after),
      ),
    );
    top();
  });
  Future<void> load(
    String familyKey, {
    CompanyRecord? appointment,
    int start = 0,
    String? state,
  }) => run(() async {
    reset();
    parent = appointment;
    record = null;
    family = familyKey;
    rows = null;
    status = state;
    offset = start;
    rows = requiredResult(
      await session.scopedRequest(
        w,
        (s) => api.caseList(s, work, offset, status),
      ),
    );
    top();
  });
  Future<void> read(String id) async {
    final r = requiredResult(
      await session.scopedRequest(w, (s) => api.caseRead(s, work, id)),
    );
    reset();
    record = r.record;
    history = r.history;
    top();
  }

  void choose(String code) {
    setState(() {
      reset();
      action = code;
      proof = creating ? rule['secure'] == true : move?['mfa'] == true;
    });
    top();
  }

  Future<void> save() async {
    final files = evidence.text
        .trim()
        .split(RegExp(r'[\s,]+'))
        .where((v) => v.isNotEmpty)
        .toList();
    final subject =
        creating && ['data_room_grant', 'due_diligence_item'].contains(family)
        ? ref.text.trim()
        : null;
    if (!checked ||
        proof ||
        reason.text.trim().length < 3 ||
        creating && (title.text.trim().length < 3 || kind == null) ||
        !files.every(uuidV7.hasMatch) ||
        files.length > 20 ||
        creating &&
            family == 'data_room_grant' &&
            (ends == null || !uuidV7.hasMatch(approval.text.trim())) ||
        subject != null && !uuidV7.hasMatch(subject) ||
        (move?['evidence'] == true ||
                creating && family == 'professional_finding') &&
            files.isEmpty ||
        move?['reference'] == true && ref.text.trim().length < 3 ||
        creating &&
            ['professional_appointment', 'data_room_grant'].contains(family) &&
            purpose.text.trim().length < 5) {
      setState(
        () => error =
            'Check the required references, selections, purpose and audit reason.',
      );
      return;
    }
    final signature = jsonEncode([
      w.id,
      place!.source,
      family,
      parent?.id,
      record?.id,
      record?.version,
      action,
      title.text,
      purpose.text,
      reason.text,
      ref.text,
      approval.text,
      files,
      ends?.toIso8601String(),
      person?.id,
      kind,
    ]);
    if (signature != previous) {
      previous = signature;
      key = api.newRequestReference();
    }
    return run(() async {
      final result = requiredResult(
        await session.scopedRequest(
          w,
          (s) => api.changeCase(
            s,
            work,
            intent: key!,
            reason: reason.text.trim(),
            evidence: files,
            original: record,
            action: action,
            reference: ref.text.trim(),
            title: title.text,
            kind: kind,
            purpose: purpose.text,
            subject: subject,
            approval: approval.text.isEmpty ? null : approval.text.trim(),
            ends: ends,
            person: person,
            card: widget.card,
          ),
          write: true,
        ),
      );
      previous = null;
      reset();
      record = result;
      history = [];
      rows = null;
      await read(result.id);
      notice = '${result.title} · ${displayWords(result.state)}';
    });
  }

  Future<void> security(String method, String code, String? challenge) =>
      run(() async {
        if (requiredResult(
          await session.canonicalRequest(
            (s) =>
                api.confirmAccountProof(s, method, code, challenge: challenge),
          ),
        )) {
          proof = false;
          notice = 'Security confirmed. Check this decision before submitting.';
        }
      });
  Future<void> expiry() async {
    final now = DateTime.now();
    final day = await showDatePicker(
      context: context,
      firstDate: now,
      lastDate: now.add(const Duration(days: 90)),
    );
    if (day == null || !mounted) return;
    final clock = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.now(),
    );
    if (clock != null && mounted) {
      setState(() {
        edited();
        ends = DateTime(day.year, day.month, day.day, clock.hour, clock.minute);
      });
    }
  }

  void back() {
    if (place == null) {
      widget.close();
      return;
    }
    if (action != null) {
      if (creating && rows == null) {
        loadPlaces();
      } else {
        setState(reset);
      }
      return;
    }
    if (record != null) {
      load(family, appointment: parent);
      return;
    }
    if (parent != null) {
      final a = parent!;
      run(() async {
        parent = null;
        family = 'professional_appointment';
        rows = null;
        await read(a.id);
      });
      return;
    }
    loadPlaces();
  }

  Widget field(String label, TextEditingController controller, int length) =>
      TextField(
        controller: controller,
        maxLength: length,
        maxLines: length > 300 ? 3 : 1,
        onChanged: (_) => setState(edited),
        decoration: InputDecoration(labelText: label),
      );
  Future<void> checkApproval() async {
    if (!checked ||
        !requesting ||
        ends == null ||
        kind == null ||
        !uuidV7.hasMatch(ref.text.trim()) ||
        title.text.trim().length < 3 ||
        purpose.text.trim().length < 5 ||
        reason.text.trim().length < 3) {
      setState(
        () => error =
            'Check the room, purpose, access level, expiry, title and audit reason.',
      );
      return;
    }
    final signature = jsonEncode([
      w.id,
      place!.source,
      parent!.id,
      kind,
      ref.text,
      ends!.toIso8601String(),
      reason.text,
    ]);
    if (previous != signature) {
      previous = signature;
      key = api.newRequestReference();
    }
    await run(() async {
      final result = requiredResult(
        await session.scopedRequest(
          w,
          (s) => api.roomApproval(
            s,
            work,
            roomId: ref.text.trim(),
            kind: kind!,
            ends: ends!,
            reason: reason.text,
            key: key!,
            preview: policy,
          ),
          write: policy != null,
        ),
      );
      policy = result.terms;
      roomName = result.room;
      checked = false;
      if (policy!.request != null) {
        approval.text = policy!.request!;
        proof = true;
        requesting = false;
        previous = null;
      }
    });
  }

  List<Widget> editForm() => [
    Text(
      requesting
          ? 'Request access approval'
          : creating
          ? labels[family]!
          : displayWords(action!),
      style: Theme.of(context).textTheme.titleLarge,
    ),
    if (record != null)
      Text(
        '${record!.title} · ${displayWords(record!.state)} · Revision ${record!.version}',
      ),
    if (creating) ...[
      if (family == 'professional_appointment') ...[
        const Text('Choose the named practitioner to receive the appointment.'),
        for (final p in widget.card!.people)
          if (rule['kinds'].contains(p.profession))
            ListTile(
              title: Text(p.name),
              subtitle: Text(
                '${displayWords(p.profession)} · ${p.region} · ${p.issuer}',
              ),
              selected: person == p,
              leading: Icon(
                person == p
                    ? Icons.radio_button_checked
                    : Icons.radio_button_unchecked,
              ),
              onTap: () => setState(() {
                person = p;
                kind = p.profession;
                checked = false;
              }),
            ),
        if (!widget.card!.people.any(
          (p) => rule['kinds'].contains(p.profession),
        ))
          const Text('No practitioner has a supported appointment category.'),
      ] else
        DropdownButtonFormField<String>(
          initialValue: kind,
          isExpanded: true,
          decoration: const InputDecoration(labelText: 'Category'),
          items: [
            for (final k in rule['kinds'])
              DropdownMenuItem(
                value: k as String,
                child: Text(displayWords(k)),
              ),
          ],
          onChanged: (v) => setState(() {
            kind = v;
            edited();
          }),
        ),
      field('Record title', title, 200),
      if (['professional_appointment', 'data_room_grant'].contains(family))
        field('Purpose (at least five characters)', purpose, 300),
      if (family == 'due_diligence_item')
        field('Open sale, land or commercial deal reference', ref, 36),
      if (family == 'data_room_grant') ...[
        const Text(
          'Use an open room for this property. Access must expire within 90 days. The appointment, access level and exact expiry need a matching company approval.',
        ),
        field('Open data room reference', ref, 36),
        OutlinedButton(
          onPressed: expiry,
          child: Text(
            ends == null ? 'Choose expiry (local time)' : 'Expires $ends',
          ),
        ),
        if (member!.permits('approvals:create', place!.source))
          OutlinedButton(
            onPressed: () => setState(() {
              requesting = !requesting;
              proof = !requesting;
              approval.clear();
              edited();
            }),
            child: Text(
              requesting ? 'Use existing approval' : 'Request a new approval',
            ),
          ),
        if (!requesting) field('Company approval reference', approval, 36),
      ],
    ],
    if (move?['reference'] == true)
      field(
        action == 'LINK_CONDITION'
            ? 'Open condition reference'
            : 'Review reference',
        ref,
        300,
      ),
    if (move?['evidence'] == true ||
        creating && family == 'professional_finding')
      field('Media evidence references, separated by commas', evidence, 800),
    field('Reason for the audit record', reason, 2000),
    if (policy != null) ...[
      Text(
        '$roomName · Policy revision ${policy!.version}',
        style: Theme.of(context).textTheme.titleMedium,
      ),
      for (final entry in policy!.levels.indexed)
        Text(
          'Level ${entry.$1 + 1} · ${entry.$2['count']} × ${entry.$2['capability']} · MFA required',
        ),
      if (policy!.request == null)
        const Text(
          'A colleague must approve this request before you can grant access.',
        )
      else
        SelectableText(
          'Pending approval · ${policy!.request} · Decision due ${policy!.deadline!.toLocal()}. Access remains closed. After independent approval, confirm your identity and grant access separately.',
        ),
    ],
    if (proof)
      SecurityProof(session: session, api: api, busy: busy, confirm: security),
    CheckboxListTile(
      value: checked,
      title: Text('I checked this decision for ${place!.label}'),
      onChanged: (v) => setState(() => checked = v!),
    ),
    FilledButton(
      onPressed: checked && !proof ? (requesting ? checkApproval : save) : null,
      child: Text(
        requesting
            ? (policy == null
                  ? 'Check approval policy'
                  : 'Send approval request')
            : creating
            ? labels[family]!
            : 'Confirm ${displayWords(action!).toLowerCase()}',
      ),
    ),
  ];
  List<Widget> review(CompanyRecord r) => [
    Text(r.title, style: Theme.of(context).textTheme.titleLarge),
    Text(
      '${displayWords(r.kind)} · ${displayWords(r.state)} · Revision ${r.version}',
    ),
    SelectableText('Record · ${r.id}'),
    if (r.raw['attributes']?['purpose'] != null)
      Text(r.raw['attributes']['purpose']),
    if (r.raw['ends_at'] != null)
      Text('Expires ${DateTime.parse(r.raw["ends_at"]).toLocal()}'),
    for (final f in [
      'subject_id',
      'counterparty_reference',
      'external_reference',
      'approval_id',
    ])
      if ((r.raw[f] ?? '') != '')
        SelectableText('${displayWords(f)} · ${r.raw[f]}'),
    for (final id in r.raw['evidence_refs'] ?? [])
      SelectableText('Evidence · $id'),
    ExpansionTile(
      title: const Text('Action history'),
      children: [
        for (final h in history)
          ListTile(
            title: Text(
              '${displayWords(h["action"])} · ${displayWords(h["to_state"])}',
            ),
            subtitle: Text(
              DateTime.parse(h['created_at']).toLocal().toString(),
            ),
          ),
        if (history.isEmpty) const Text('No history returned.'),
      ],
    ),
    if (r.separated)
      const Text(
        'An independent colleague must make the next approval decision.',
      ),
    if (family == 'professional_appointment')
      for (final e in companyRules.entries)
        if (e.value['nested'] == true &&
            member!.permits(e.value['read'], place!.source))
          OutlinedButton(
            onPressed: () => load(e.key, appointment: r),
            child: Text(e.value['title']),
          ),
    for (final a in r.actions)
      OutlinedButton(onPressed: () => choose(a), child: Text(displayWords(a))),
    TextButton(
      onPressed: () => run(() => read(r.id)),
      child: const Text('Refresh record'),
    ),
  ];
  List<Widget> list() => [
    if (parent == null)
      Wrap(
        spacing: 8,
        children: [
          for (final k in groups(place!))
            ChoiceChip(
              label: Text(companyRules[k]!['title']),
              selected: k == family,
              onSelected: (_) => load(k),
            ),
        ],
      ),
    if (family == 'professional_appointment' && widget.card == null && write)
      const Text(
        'Request a named practitioner from an available directory service.',
      ),
    DropdownButtonFormField<String>(
      key: ValueKey([family, status].join(':')),
      initialValue: status ?? '',
      isExpanded: true,
      decoration: const InputDecoration(labelText: 'Record status'),
      items: [
        const DropdownMenuItem(value: '', child: Text('All statuses')),
        for (final s in rule['states'])
          DropdownMenuItem(value: s as String, child: Text(displayWords(s))),
      ],
      onChanged: (v) =>
          load(family, appointment: parent, state: v == '' ? null : v),
    ),
    if (eligible)
      FilledButton(
        onPressed: () => choose('CREATE'),
        child: Text(labels[family]!),
      ),
    if (rows?.isEmpty == true) const Text('No matching records on this page.'),
    for (final row in rows ?? <CompanyRecord>[])
      ListTile(
        title: Text(row.title),
        subtitle: Text(
          '${displayWords(row.kind)} · ${displayWords(row.state)}',
        ),
        trailing: const Icon(Icons.chevron_right),
        onTap: () => run(() => read(row.id)),
      ),
    if (offset > 0)
      TextButton(
        onPressed: () => load(
          family,
          appointment: parent,
          state: status,
          start: offset - 20,
        ),
        child: const Text('Previous records'),
      ),
    if (rows?.length == 20)
      TextButton(
        onPressed: () => load(
          family,
          appointment: parent,
          state: status,
          start: offset + 20,
        ),
        child: const Text('Next records'),
      ),
    if (!busy && rows == null)
      TextButton(
        onPressed: () =>
            load(family, appointment: parent, state: status, start: offset),
        child: const Text('Retry records'),
      ),
  ];
  @override
  Widget build(BuildContext context) {
    final available =
        places?.items
            .where(
              (p) =>
                  p.canonical != null &&
                  groups(p).isNotEmpty &&
                  (widget.card == null ||
                      member!.permits('professional:write', p.source) &&
                          member!.permits('professional:read', p.source)),
            )
            .toList() ??
        [];
    final children = <Widget>[
      TextButton(
        onPressed: back,
        child: Text(
          action != null
              ? 'Discard changes'
              : place == null
              ? 'Back to professionals'
              : record != null
              ? 'Back to records'
              : parent != null
              ? 'Back to appointment'
              : 'Change property',
        ),
      ),
      Text(
        place == null ? 'Company advice and diligence' : rule['title'],
        style: Theme.of(context).textTheme.headlineSmall,
      ),
      Text([w.title, ?place?.label, ?parent?.title].join(' · ')),
      if (busy) const LinearProgressIndicator(),
      if (notice != null) Semantics(liveRegion: true, child: Text(notice!)),
      if (place == null) ...[
        if (available.isEmpty && !busy)
          const Text('No accessible properties on this page.'),
        for (final p in available)
          OutlinedButton(
            onPressed: () {
              place = p;
              if (widget.card != null) {
                family = 'professional_appointment';
                choose('CREATE');
              } else {
                load(groups(p).first);
              }
            },
            child: Text('Open records for ${p.label}'),
          ),
        if (places?.next != null)
          TextButton(
            onPressed: () => loadPlaces(places!.next),
            child: const Text('More properties'),
          ),
        TextButton(
          onPressed: () => loadPlaces(),
          child: const Text('Reload first properties'),
        ),
      ] else if (action != null)
        ...editForm()
      else if (record != null)
        ...review(record!)
      else
        ...list(),
      if (error != null) Semantics(liveRegion: true, child: Text(error!)),
    ];
    return AbsorbPointer(
      absorbing: busy,
      child: ListView(
        controller: scroll,
        padding: const EdgeInsets.all(20),
        children: [
          for (final child in children)
            Padding(padding: const EdgeInsets.only(bottom: 12), child: child),
        ],
      ),
    );
  }
}
