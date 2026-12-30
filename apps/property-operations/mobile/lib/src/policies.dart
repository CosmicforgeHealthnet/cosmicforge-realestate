part of 'my_authority.dart';

class _Policies extends StatefulWidget {
  const _Policies(this.area, this.member, this.back);
  final MyAuthority area;
  final MemberAuthority member;
  final VoidCallback back;
  @override
  State<_Policies> createState() => _PoliciesState();
}

class _PoliciesState extends State<_Policies> {
  MyAuthority get area => widget.area;
  Gateway get api => area.api;
  SessionController get session => area.session;
  bool get active => mounted && session.current == area.workspace;
  final scroll = ScrollController();
  final fields = <String, TextEditingController>{};
  final levels = <int>[];
  late MemberAuthority member = widget.member;
  List<ApprovalPolicy>? list;
  ApprovalPolicy? row;
  String? error, message, intent, last;
  int offset = 0, nextLevel = 0;
  bool busy = false,
      edit = false,
      toggle = false,
      consent = false,
      proof = false;
  String action = 'COMMERCIAL_EXPENSE_APPROVAL',
      kind = 'COMPANY',
      risk = 'HIGH';
  DateTime? start, expires;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load();
    });
  }

  @override
  void dispose() {
    scroll.dispose();
    for (final c in fields.values) {
      c.dispose();
    }
    super.dispose();
  }

  void reset() {
    if (scroll.hasClients) scroll.jumpTo(0);
    error = message = null;
    edit = consent = proof = toggle = false;
    start = expires = null;
    for (final c in fields.values) {
      c.clear();
    }
  }

  Future<T> scoped<T>(Future<T> Function(Session) action) async {
    if (!active) throw Problem.denied;
    final result = await session.scopedRequest(area.workspace, action);
    if (!active || result == null) throw session.problem ?? Problem.denied;
    return result;
  }

  Future<void> run(Future<void> Function(String) action) async {
    if (!active || busy) return;
    setState(() {
      busy = true;
      message = error = null;
    });
    try {
      await session.waitUntilIdle();
      if (!active) return;
      final access = await session.canonicalRequest(
        (s) => api.policyAccess(s, area.workspace),
      );
      if (!active) return;
      if (access == null) throw session.problem ?? Problem.denied;
      if (!access.me.readPolicies || access.me.org != member.org) {
        throw Problem.denied;
      }
      member = access.me;
      await action(access.bearer);
    } catch (e) {
      if (!active) return;
      if (e == Problem.denied || e == Problem.revoked) {
        reset();
        row = null;
        list = null;
      }
      if (e == Problem.stepUp) proof = true;
      error = e is Problem
          ? e.message
          : 'Could not check the policy. Refresh and retry.';
    } finally {
      if (active) {
        setState(() => busy = false);
        if (scroll.hasClients) scroll.jumpTo(0);
      }
    }
  }

  Future<void> load({int? page, String? reference}) => run((_) async {
    reset();
    offset = page ?? offset;
    list = null;
    row = null;
    if (reference == null) {
      list = await scoped((s) => api.policies(s, member, offset));
    } else {
      row = await scoped((s) => api.policy(s, member, reference));
    }
  });
  TextEditingController input(String name) =>
      fields.putIfAbsent(name, () => TextEditingController());
  String value(String name) => input(name).text.trim();
  void begin() {
    setState(() {
      reset();
      edit = true;
      final previous = row, record = previous?.data;
      action = previous?.action ?? 'COMMERCIAL_EXPENSE_APPROVAL';
      kind = previous?.kind ?? 'COMPANY';
      risk = previous?.risk == 'CRITICAL' ? 'CRITICAL' : 'HIGH';
      input('scope').text = previous?.target ?? '';
      for (final name in [
        'actor_role_key',
        'channel',
        'threshold_minor',
        'currency',
      ]) {
        input(name).text = record?[name]?.toString() ?? '';
      }
      expires = DateTime.tryParse(record?['expires_at'] ?? '')?.toLocal();
      levels.clear();
      nextLevel = 0;
      for (final l in previous?.levels ?? <InboxRow>[]) {
        levels.add(nextLevel);
        input('cap$nextLevel').text = l['capability'];
        input('count$nextLevel').text = l['count'].toString();
        nextLevel++;
      }
      if (levels.isEmpty) addLevel();
    });
  }

  void addLevel() {
    input('cap$nextLevel').text = levels.isEmpty
        ? policyActions[action] ?? ''
        : '';
    input('count$nextLevel').text = '1';
    levels.add(nextLevel++);
    consent = false;
  }

  Future<void> chooseDate(bool first) async {
    final now = DateTime.now(), old = first ? start : expires;
    final initial = old != null && old.isAfter(now) ? old : now;
    final day = await showDatePicker(
      context: context,
      initialDate: initial,
      firstDate: now,
      lastDate: DateTime(initial.year >= 2100 ? initial.year + 1 : 2100),
    );
    if (!mounted || !active || day == null) return;
    final time = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(initial),
    );
    if (!active || time == null) return;
    final selected = DateTime(
      day.year,
      day.month,
      day.day,
      time.hour,
      time.minute,
    );
    setState(() {
      consent = false;
      if (first) {
        start = selected;
      } else {
        expires = selected;
      }
    });
  }

  InboxRow command() {
    final currency = value('currency').toUpperCase(),
        limit = value('threshold_minor');
    final role = value('actor_role_key'),
        target = kind == 'COMPANY' ? member.org : value('scope');
    if (!uuidV7.hasMatch(target) ||
        role.isNotEmpty && !uuidV7.hasMatch(role) ||
        limit.isEmpty != currency.isEmpty ||
        limit.isNotEmpty &&
            (!RegExp(r'^[A-Z]{3}$').hasMatch(currency) ||
                !RegExp(r'^[0-9]{1,16}$').hasMatch(limit) ||
                int.parse(limit) > 9007199254740991) ||
        expires != null && !expires!.isAfter(start ?? DateTime.now()) ||
        utf8.encode(value('channel')).length > 64) {
      throw Problem.invalid;
    }
    final steps = <InboxRow>[];
    for (final n in levels) {
      final cap = value('cap$n'), count = int.tryParse(value('count$n'));
      if (!RegExp(r'^[a-z][a-z0-9_]*:[a-z0-9_]+$').hasMatch(cap) ||
          count == null ||
          count < 1 ||
          count > 20) {
        throw Problem.invalid;
      }
      steps.add({'capability': cap, 'count': count, 'require_mfa': true});
    }
    return {
      'action': action,
      'risk': risk,
      'scope_kind': kind,
      'scope_id': target,
      'levels': steps,
      if (role.isNotEmpty) 'actor_role_key': role,
      if (value('channel').isNotEmpty) 'channel': value('channel'),
      if (limit.isNotEmpty) ...{
        'currency': currency,
        'threshold_minor': int.parse(limit),
      },
      'effective_at': ?start?.toUtc().toIso8601String(),
      'expires_at': ?expires?.toUtc().toIso8601String(),
    };
  }

  Future<void> save() => run((bearer) async {
    if (!consent || proof || !edit && !toggle) throw Problem.invalid;
    final data = edit ? command() : null;
    final fingerprint = jsonEncode([
      member.org,
      row?.id,
      row?.version,
      row?.active,
      data,
    ]);
    if (last != fingerprint) {
      intent = api.newIntent();
      last = fingerprint;
    }
    final result = await scoped(
      (s) => data == null
          ? api.changePolicy(s, member, row!, intent!)
          : api.savePolicy(
              s,
              member,
              data,
              intent!,
              previous: row,
              originBearer: bearer,
            ),
    );
    reset();
    row = result;
    last = intent = null;
  });
  Future<void> confirm(String method, String code, String? challenge) => run((
    _,
  ) async {
    final ok = await session.canonicalRequest(
      (s) => api.confirmAccountProof(s, method, code, challenge: challenge),
    );
    if (!active) return;
    if (ok != true) throw session.problem ?? Problem.invalid;
    proof = consent = false;
    message = 'Security confirmed. Check the policy before submitting again.';
  });
  Widget field(String name, String label, {bool number = false}) => TextField(
    key: ValueKey(name),
    controller: input(name),
    enabled: !busy,
    decoration: InputDecoration(labelText: label),
    keyboardType: number ? TextInputType.number : TextInputType.text,
    onChanged: (_) {
      if (consent) setState(() => consent = false);
    },
  );
  Widget button(String label, VoidCallback onTap) =>
      OutlinedButton(onPressed: busy ? null : onTap, child: Text(label));
  Widget title(String text) =>
      Text(text, style: Theme.of(context).textTheme.titleLarge);
  Widget pick(
    String label,
    String current,
    Iterable<String> values,
    ValueChanged<String> change, {
    bool locked = false,
  }) => DropdownButtonFormField<String>(
    key: ValueKey(label),
    decoration: InputDecoration(labelText: label),
    initialValue: current,
    isExpanded: true,
    items: [
      for (final v in values)
        DropdownMenuItem(
          value: v,
          child: Text(
            _title(v.replaceFirst('COMMERCIAL_', '')),
            overflow: TextOverflow.ellipsis,
          ),
        ),
    ],
    onChanged: busy || locked
        ? null
        : (v) => setState(() {
            consent = false;
            change(v!);
          }),
  );
  List<Widget> decision(String text, String buttonText) => [
    CheckboxListTile(
      value: consent,
      title: Text(text),
      onChanged: busy ? null : (s) => setState(() => consent = s ?? false),
    ),
    FilledButton(
      onPressed: busy || proof || !consent ? null : save,
      child: Text(buttonText),
    ),
  ];
  List<Widget> form() => [
    title(
      row == null
          ? 'New approval policy'
          : 'Create revision ${row!.version + 1}',
    ),
    const Text(
      'Every level requires recent MFA and different approvers. Requesters cannot approve their own requests.',
    ),
    pick('Governed action', action, policyActions.keys, (v) {
      action = v;
      if (levels.length == 1) {
        input('cap${levels.first}').text = policyActions[v]!;
      }
    }, locked: row != null),
    pick('Risk', risk, ['HIGH', 'CRITICAL'], (v) => risk = v),
    pick('Applies to', kind, companyScopes, (v) {
      kind = v;
      input('scope').clear();
    }, locked: row != null),
    if (kind != 'COMPANY')
      if (row == null)
        field('scope', 'Company record reference')
      else
        Text(row!.target),
    field('channel', 'Channel (optional)'),
    field('actor_role_key', 'Requester role key (optional)'),
    field('threshold_minor', 'Threshold in minor units', number: true),
    field('currency', 'Currency code'),
    for (final first in [true, false]) ...[
      button(
        '${first ? "Effective from" : "Expires"} · ${(first ? start : expires) == null ? (first ? "Now" : "No expiry") : _time((first ? start : expires)!)}',
        () => chooseDate(first),
      ),
      if ((first ? start : expires) != null)
        button(
          first ? 'Use current time' : 'Clear expiry',
          () => setState(() {
            if (first) {
              start = null;
            } else {
              expires = null;
            }
            consent = false;
          }),
        ),
    ],
    if (policyActions[action]!.isNotEmpty)
      Text('Required approval · ${policyActions[action]}'),
    for (final n in levels) ...[
      const Divider(),
      title('Approval level ${levels.indexOf(n) + 1}'),
      field('cap$n', 'Approver permission'),
      field('count$n', 'Approvers required (1 to 20)', number: true),
      if (levels.length > 1)
        button(
          'Remove level ${levels.indexOf(n) + 1}',
          () => setState(() {
            levels.remove(n);
            consent = false;
          }),
        ),
    ],
    if (levels.length < 10)
      button('Add approval level', () => setState(addLevel)),
    ...decision(
      'I reviewed the scope and requirements. Saving activates this version and retires earlier versions immediately.',
      row == null ? 'Save and activate policy' : 'Activate new revision',
    ),
  ];
  List<Widget> detail(ApprovalPolicy p) => [
    title(_title(p.action)),
    Text(
      '${p.active ? "Active" : "Inactive"} · Revision ${p.version} · ${_title(p.risk)} risk',
    ),
    Text('${_title(p.kind)} · ${p.target}'),
    Text('Effective ${_time(DateTime.parse(p.data["effective_at"]))}'),
    if (p.data['expires_at'] != null)
      Text('Expires ${_time(DateTime.parse(p.data["expires_at"]))}'),
    if (p.data['threshold_minor'] != null)
      Text(
        'Threshold · ${formatAmount(p.data["currency"], p.data["threshold_minor"])} · ${p.data["threshold_minor"]} minor units',
      ),
    if (p.data['actor_role_key'] != null)
      Text('Requester role · ${p.data["actor_role_key"]}'),
    if (p.data['channel'] != null) Text('Channel · ${p.data["channel"]}'),
    for (final (i, step) in p.levels.indexed)
      ListTile(
        title: Text('Level ${i + 1} · ${step["capability"]}'),
        subtitle: Text(
          '${step["count"]} required ${step["require_mfa"] ? "· Recent MFA required" : ""}',
        ),
      ),
    SelectableText('Version reference · ${p.id}'),
    if (toggle)
      ...decision(
        'I reviewed this version and want to ${p.active ? "deactivate" : "activate"} it for future decisions.',
        'Confirm policy change',
      )
    else ...[
      button('Refresh policy', () => load(reference: p.id)),
      if (member.writePolicy(p.kind, p.target) &&
          policyActions.containsKey(p.action))
        button('Revise policy', begin),
      if (member.writePolicy('COMPANY', member.org))
        button(
          p.active ? 'Deactivate policy' : 'Activate policy',
          () => setState(() {
            reset();
            toggle = true;
          }),
        ),
    ],
  ];
  @override
  Widget build(BuildContext context) {
    final children = <Widget>[
      Text(area.workspace.title),
      title('Approval policies'),
      if (edit || toggle)
        button('Cancel changes', () => setState(reset))
      else if (row != null)
        button('All policies', () => load())
      else
        button('Back to my authority', widget.back),
      if (busy) const LinearProgressIndicator(),
      if (error != null || message != null)
        Semantics(liveRegion: true, child: Text(error ?? message!)),
      if (proof)
        SecurityProof(session: session, api: api, busy: busy, confirm: confirm),
      if (edit)
        ...form()
      else if (row != null)
        ...detail(row!)
      else ...[
        const Text(
          'Review approvers, spending thresholds and effective dates.',
        ),
        if (member.authorPolicies) button('New policy', begin),
        button('Refresh policies', () => load()),
        if (list?.isEmpty == true)
          const Text('No visible policies on this page.'),
        for (final p in list ?? <ApprovalPolicy>[])
          ListTile(
            title: Text(_title(p.action)),
            subtitle: Text(
              '${p.active ? "Active" : "Inactive"} · Revision ${p.version} · ${_title(p.kind)} · ${_title(p.risk)} risk',
            ),
            onTap: busy ? null : () => load(reference: p.id),
          ),
        if (offset > 0)
          button('Previous policies', () => load(page: offset - 25)),
        if (list?.isNotEmpty == true)
          button('Next policies', () => load(page: offset + 25)),
      ],
    ];
    return ListView.separated(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      itemCount: children.length,
      itemBuilder: (_, index) => children[index],
      separatorBuilder: (_, _) => const SizedBox(height: 12),
    );
  }
}
