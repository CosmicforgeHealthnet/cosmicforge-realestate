part of 'owner_operations.dart';

class PartyRightsPanel extends StatefulWidget {
  const PartyRightsPanel({
    super.key,
    required this.api,
    required this.session,
    required this.workspace,

    required this.picking,
  });
  final SessionController session;
  final Gateway api;
  final Workspace workspace;

  final ValueChanged<bool> picking;
  @override
  State<PartyRightsPanel> createState() => _RightsState();
}

class _RightsState extends State<PartyRightsPanel> implements _DocumentHost {
  bool busy = false, loaded = false, checked = false, proof = false;
  final fields = <String, TextEditingController>{};

  String? error, note, last, key;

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
  bool get disabled => busy || stop != null;
  @override
  void dispose() {
    stop?.call();
    scroll.dispose();
    for (final c in fields.values) {
      c.dispose();
    }
    super.dispose();
  }

  TextEditingController input(String name) =>
      fields.putIfAbsent(name, () => TextEditingController());
  String value(String name) => input(name).text.trim();
  Future<T?> request<T>(Future<T> Function(Session) action) async {
    if (!active || busy) {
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
        selected = null;
        sites = [];
        rows = [];
        loaded = false;
      }
      error = e is Problem
          ? e.message
          : 'Check the authority details and retry.';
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
  final scroll = ScrollController();
  String view = 'invites',
      role = authorityRoles.first,
      target = 'property',
      purpose = consentActions.first;
  String? next, claim, media;
  bool mediaSelected = false;
  int revision = 0;
  DateTime? expiry;
  List<OwnerRecord> sites = [];
  List<String> pages = [];
  List<InboxRow> rows = [];
  OwnerRecord? site;
  RightsTask? task;
  InboxRow? selected;
  final permissions = <String>{};
  static const labels = {
    RightsTask.add: 'Add a party',
    RightsTask.remove: 'Remove party',
    RightsTask.accept: 'Accept role',
    RightsTask.decline: 'Decline role',
    RightsTask.ask: 'Request consent',
    RightsTask.approve: 'Approve request',
    RightsTask.reject: 'Reject request',
  };
  bool get rep =>
      role == 'AUTHORIZED_REPRESENTATIVE' || role == 'ESTATE_EXECUTOR';
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load('invites');
    });
  }

  void reset([RightsTask? next, InboxRow? row]) {
    for (final c in fields.values) {
      c.clear();
    }
    task = next;
    selected = row;
    error = note = null;
    checked = proof = false;
    role = authorityRoles.first;
    permissions.clear();
    target = 'property';
    purpose = consentActions.first;
    media = null;
    mediaSelected = false;
    expiry = null;
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  Future<void> load(
    String screen, {
    OwnerRecord? place,
    List<String> path = const [],
  }) async {
    if (!active || disabled) return;
    setState(() {
      view = screen;
      site = place;
      reset();
      claim = next = null;
      pages = path;
      rows = [];
      sites = [];
      loaded = false;
    });
    if (screen == 'sites' && place == null) {
      final result = await request(
        (s) => api.ownerProperties(s, cursor: path.lastOrNull),
      );
      if (active && result != null) {
        setState(() {
          sites = result.items;
          next = result.cursor;
          loaded = true;
        });
      }
    } else if (screen == 'sites') {
      final result = await request(
        (s) => api.partiesFor(s, widget.workspace, place!.id),
      );
      if (active && result != null) {
        setState(() {
          rows = result.parties;
          claim = result.status;
          loaded = true;
        });
      }
    } else {
      final result = await request(
        (s) => screen == 'invites'
            ? api.roleInvitations(s, widget.workspace)
            : api.consentsFor(s, widget.workspace, property: place?.id),
      );
      if (active && result != null) {
        setState(() {
          rows = result;
          loaded = true;
        });
      }
    }
  }

  Future<void> refresh() => load(view, place: site, path: pages);
  Future<void> chooseExpiry() async {
    final today = DateTime.now();
    final d = await showDatePicker(
      context: context,
      firstDate: today,
      lastDate: DateTime(today.year + 100),
    );
    if (!mounted || !active || d == null) return;
    final t = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.now(),
    );
    if (active && t != null) {
      setState(
        () => expiry = DateTime(d.year, d.month, d.day, t.hour, t.minute),
      );
    }
  }

  void report(String text) => setState(() => error = text);
  Future<void> submit() async {
    final action = task, row = selected;
    if (action == null || !checked || proof || disabled) return;
    final id = site?.id ?? row!['property_id'];
    final data = <String, dynamic>{};
    if (action == RightsTask.add) {
      final email = value('email'),
          name = value('name'),
          share = value('share');
      if (name.isEmpty ||
          (role != 'BENEFICIAL_OWNER' || email.isNotEmpty) &&
              !RegExp(r'^[^\s@]+@[^\s@]+\.[^\s@]+$').hasMatch(email)) {
        report('Provide a full name and valid invitation email.');
        return;
      }
      if ((role == 'AUTHORIZED_REPRESENTATIVE' && expiry == null) ||
          expiry != null && !expiry!.isAfter(DateTime.now())) {
        report('Choose a future expiry.');
        return;
      }
      if (!rep && share.isNotEmpty) {
        if (!RegExp(r'^[0-9]{1,2}(\.[0-9]{1,2})?$').hasMatch(share) ||
            double.parse(share) <= 0) {
          report('Enter a share from 0.01% to 99.99%.');
          return;
        }
        data['share_bps'] = (double.parse(share) * 100).round();
      }
      data.addAll({
        'party_role': role,
        'display_name': name,
        if (email.isNotEmpty) 'email': email,
        'capabilities': permissions.toList(),
        if (expiry != null) 'valid_until': expiry!.toUtc().toIso8601String(),
        if (media != null) 'evidence_media_id': media,
      });
    } else if (action == RightsTask.ask) {
      final reference = target == 'property' ? id : value('target');
      if (!uuidV7.hasMatch(reference)) {
        report('Enter the exact record reference.');
        return;
      }
      data.addAll({
        'action_type': purpose,
        'target_type': target,
        'target_id': reference,
      });
    } else if (action == RightsTask.approve || action == RightsTask.reject) {
      data.addAll({
        'decision': action == RightsTask.approve ? 'APPROVED' : 'REJECTED',
        if (value('reason').isNotEmpty) 'note': value('reason'),
      });
    }
    final digest = jsonEncode([
      id,
      action.name,
      row?['id'],
      row?['party_id'],
      claim,
      data,
    ]);
    if (last != digest) {
      last = digest;
      key = api.newIntent();
    }
    final result = await request(
      (s) => api.updateRights(
        s,
        widget.workspace,
        id,
        action,
        data,
        key!,
        row: row,
        status: claim,
      ),
    );
    if (active && result != null) {
      key = last = null;
      await refresh();
      if (active) setState(() => note = result);
    }
  }

  Widget field(String name, String label, int max) => TextField(
    controller: input(name),
    enabled: !disabled,
    maxLength: max,
    keyboardType: name == 'email'
        ? TextInputType.emailAddress
        : name == 'share'
        ? const TextInputType.numberWithOptions(decimal: true)
        : TextInputType.text,
    decoration: InputDecoration(labelText: label),
  );
  Widget heading(String text) =>
      Text(text, style: Theme.of(context).textTheme.titleLarge);
  Widget choose(RightsTask a, [InboxRow? row]) =>
      button(labels[a]!, () => setState(() => reset(a, row)));
  List<Widget> party(InboxRow p) => [
    heading(p['property_title'] ?? p['display_name']),
    if (p['property_id'] != null) Text(p['property_id']),
    Text(displayWords(p['party_role'])),
    if (p['status'] != null) Text(displayWords(p['status'])),
    if (p['id'] != null) Text('Party · ${p["id"]}'),
    if (p['invite_email'] != null) Text(p['invite_email']),
    if (p['share_bps'] != null)
      Text('Share · ${(p["share_bps"] / 100).toStringAsFixed(2)}%'),
    if (p['capabilities'].isNotEmpty)
      Text('Permissions · ${p["capabilities"].join(", ")}'),
    if (p['valid_until'] != null)
      Text('Valid until ${DateTime.parse(p["valid_until"]).toLocal()}'),
  ];
  List<Widget> consent(InboxRow c) => [
    heading(displayWords(c['action_type'])),
    Text(displayWords(c['decision'])),
    if (c['property_title'] != null) Text(c['property_title']),
    Text('Property · ${c["property_id"]}'),
    Text('${displayWords(c["target_type"])} · ${c["target_id"]}'),
    Text('Party · ${c["party_id"]}'),
    Text('Expires · ${DateTime.parse(c["expires_at"]).toLocal()}'),
    if (c['decision_note'] != null) Text(c['decision_note']),
  ];
  List<Widget> overview() => [
    if (site == null)
      Wrap(
        spacing: 8,
        children: [
          for (final entry in const {
            'invites': 'Role invitations',
            'mine': 'My decisions',
            'sites': 'Property parties',
          }.entries)
            ChoiceChip(
              label: Text(entry.value),
              selected: view == entry.key,
              onSelected: disabled ? null : (_) => load(entry.key),
            ),
        ],
      )
    else ...[
      button('Back to properties', () => load('sites', path: pages)),
      button(
        view == 'sites' ? 'Consent history' : 'View parties',
        () => load(
          view == 'sites' ? 'history' : 'sites',
          path: pages,
          place: site,
        ),
      ),
    ],
    button('Refresh rights', refresh),
    if (loaded) ...[
      if (view == 'sites' && site == null) ...[
        heading('Select a property'),
        if (sites.isEmpty) const Text('No properties on this page.'),
        for (final item in sites)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(item.title),
            subtitle: Text(item.id),
            trailing: const Icon(Icons.chevron_right),
            onTap: disabled
                ? null
                : () => load('sites', place: item, path: pages),
          ),
        if (pages.isNotEmpty)
          button(
            'Previous properties',
            () => load('sites', path: pages.sublist(0, pages.length - 1)),
          ),
        if (next != null)
          button(
            'More properties',
            () => load('sites', path: [...pages, next!]),
          ),
      ] else if (view == 'sites') ...[
        heading('Authority · ${displayWords(claim!)}'),
        if ({'ACTIVE', 'DRAFT'}.contains(site!.status) &&
            !{
              'UNDER_VERIFICATION',
              'TRANSFER_PENDING',
              'TRANSFERRED',
              'REJECTED',
            }.contains(claim))
          choose(RightsTask.add)
        else
          const Text('The property or claim status prevents new invitations.'),
        for (final p in rows) ...[
          ...party(p),
          if (p['party_role'] != 'OWNER' &&
              {'ACTIVE', 'INVITED'}.contains(p['status']))
            choose(RightsTask.remove, p),
          const Divider(),
        ],
      ] else if (view == 'invites') ...[
        heading('Invitations to your verified email'),
        if (rows.isEmpty) const Text('No pending role invitations.'),
        for (final p in rows) ...[
          ...party(p),
          Wrap(
            spacing: 8,
            children: [
              choose(RightsTask.accept, p),
              choose(RightsTask.decline, p),
            ],
          ),
          const Divider(),
        ],
      ] else ...[
        heading(
          view == 'mine'
              ? 'Consent requests awaiting your decision'
              : 'Consent history',
        ),
        if (view == 'history') choose(RightsTask.ask),
        if (rows.isEmpty) const Text('No consent requests here.'),
        for (final c in rows) ...[
          ...consent(c),
          if (view == 'mine' &&
              c['decision'] == 'PENDING' &&
              DateTime.parse(c['expires_at']).isAfter(DateTime.now()))
            Wrap(
              spacing: 8,
              children: [
                choose(RightsTask.approve, c),
                choose(RightsTask.reject, c),
              ],
            ),
          const Divider(),
        ],
      ],
    ],
  ];
  List<Widget> form(RightsTask action) => [
    heading(labels[action]!),
    if (action == RightsTask.add) ...[
      const Text(
        'Changes to co-owners or beneficial owners can trigger re-verification of your authority.',
      ),
      menu('Role on property', authorityRoles, role, (v) {
        role = v;
        permissions.clear();
        media = null;
        mediaSelected = false;
      }),
      field('name', 'Full name', 160),
      field(
        'email',
        role == 'BENEFICIAL_OWNER'
            ? 'Email for invitation (optional)'
            : 'Invitee email',
        254,
      ),
      if (rep)
        ExpansionTile(
          title: Text('Delegated permissions · ${permissions.length}'),
          children: [
            for (final key in delegable)
              CheckboxListTile(
                value: permissions.contains(key),
                title: Text(key),
                onChanged: disabled
                    ? null
                    : (v) => setState(() {
                        if (v == true) {
                          permissions.add(key);
                        } else {
                          permissions.remove(key);
                        }
                      }),
              ),
          ],
        )
      else ...[
        field('share', 'Share in percent (optional)', 5),
        const Text(
          'Declared shares must leave a remainder for the primary owner.',
        ),
      ],
      button(
        expiry == null
            ? 'Choose authority expiry (local time)'
            : 'Valid until $expiry',
        chooseExpiry,
      ),
      if (expiry != null)
        button('Clear expiry', () => setState(() => expiry = null)),
      if (mediaSelected)
        button(
          'Remove supporting document',
          () => setState(() {
            revision++;
            media = null;
            mediaSelected = false;
          }),
        ),
      IgnorePointer(
        ignoring: disabled,
        child: KeyedSubtree(
          key: ValueKey('$role.$revision'),
          child: _AgreementFile(
            parent: this,
            kind: rep ? 'POWER_OF_ATTORNEY' : 'DEED_OF_ASSIGNMENT',
            label: 'Supporting authority document (optional)',
            ready: (v) {
              if (active) {
                setState(() {
                  media = v;
                  mediaSelected = true;
                });
              }
            },
          ),
        ),
      ),
    ] else if (action == RightsTask.ask) ...[
      menu('Proposed action', consentActions, purpose, (v) => purpose = v),
      menu('Record type', consentTargets, target, (v) => target = v),
      if (target != 'property') field('target', 'Exact record reference', 36),
      const Text(
        'Confirm the record belongs to this property. This requests consent without carrying out the action.',
      ),
    ] else if (action == RightsTask.approve || action == RightsTask.reject) ...[
      ...consent(selected!),
      const Text(
        'Check the referenced terms independently. Your decision cannot be changed after submission.',
      ),
      field('reason', 'Decision note', 1000),
    ] else ...[
      ...party(selected!),
      if (action == RightsTask.remove)
        const Text(
          'Removal withdraws pending consents and may trigger re-verification. It does not transfer the property.',
        )
      else
        const Text(
          'Review the exact property and share with the sender. Contact the owner if these terms are unclear.',
        ),
    ],
    CheckboxListTile(
      value: checked,
      title: const Text('I have checked the property, terms and authority'),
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
      onPressed: disabled || !checked || proof || mediaSelected && media == null
          ? null
          : submit,
      child: Text('Confirm ${labels[action]!.toLowerCase()}'),
    ),
    button('Go back without changes', () => setState(reset)),
  ];
  @override
  Widget build(BuildContext context) {
    if (!active) return const SizedBox.shrink();
    final children = <Widget>[
      Text(
        site?.title ?? 'Co-ownership and consent',
        style: Theme.of(context).textTheme.headlineMedium,
      ),
      if (site != null) Text(site!.id),
      if (task == null) ...overview() else ...form(task!),
      if (busy) const LinearProgressIndicator(),
      if (error != null || note != null)
        Semantics(liveRegion: true, child: Text(error ?? note!)),
    ];
    final list = ListView.separated(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      physics: const AlwaysScrollableScrollPhysics(),
      itemCount: children.length,
      itemBuilder: (_, i) => children[i],
      separatorBuilder: (_, _) => const SizedBox(height: 12),
    );
    return task == null
        ? RefreshIndicator(onRefresh: refresh, child: list)
        : list;
  }
}
