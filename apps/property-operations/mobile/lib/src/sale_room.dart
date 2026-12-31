part of 'owner_operations.dart';

class SaleRoomPanel extends StatefulWidget {
  const SaleRoomPanel({
    super.key,
    required this.api,
    required this.session,
    required this.workspace,
    required this.sale,
    required this.picking,
    required this.disabled,
  });
  final SessionController session;
  final Gateway api;
  final Workspace workspace;
  final PersonalSale sale;
  final bool disabled;
  final ValueChanged<bool> picking;
  @override
  State<SaleRoomPanel> createState() => _SaleRoomState();
}

class _SaleRoomState extends State<SaleRoomPanel>
    with AutomaticKeepAliveClientMixin
    implements _DocumentHost {
  bool busy = false, loaded = false, checked = false, proof = false;
  final fields = <String, TextEditingController>{};
  final categories = <String>{};
  String? file, error, note, last, key;
  InboxRow? reference;
  String category = 'TITLE', domain = 'marketplace';
  RoomCommand? command;
  SaleRoom? room;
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
  void reset([RoomCommand? action, InboxRow? row]) {
    for (final c in fields.values) {
      c.clear();
    }
    command = action;
    reference = row;
    file = error = note = null;
    category = 'TITLE';
    domain = 'marketplace';
    categories.clear();
    proof = checked = false;
  }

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
        room = null;
        loaded = false;
      }
      error = e is Problem ? e.message : 'Check the sale details and retry.';
      return null;
    } finally {
      if (active) {
        setState(() => busy = false);
      }
    }
  }

  Future<void> read() async {
    setState(() {
      loaded = false;
      room = null;
    });
    final result = await request(
      (s) => api.readRoom(s, widget.workspace, widget.sale),
    );
    if (active && result != null) {
      setState(() {
        room = result.room;
        loaded = true;
      });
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

  Future<void> submit() async {
    final action = command;
    if (action == null || !checked || proof || disabled) {
      return;
    }
    final data = <String, dynamic>{};
    if (action == RoomCommand.document) {
      if (file == null || value('title').isEmpty) {
        setState(() => error = 'Add a title and a clean, scanned document.');
        return;
      }
      data.addAll({
        'title': value('title'),
        'media_id': file,
        'category': category,
      });
    }
    if (action == RoomCommand.grant) {
      if (value('label').isEmpty || categories.isEmpty) {
        setState(
          () => error = 'Name the recipient and select at least one category.',
        );
        return;
      }
      data.addAll({
        'grantee_label': value('label'),
        'grantee_ref_id': value('recipient'),
        'grantee_domain': domain,
        'purpose': value('purpose'),
        'expires_in_days': int.tryParse(value('days')),
        'categories': categories.toList(),
      });
    }
    final choice = reference?['id'] as String?;
    final digest = jsonEncode([
      widget.sale.id,
      room?.id,
      action.name,
      choice,
      data,
    ]);
    if (digest != last) {
      last = digest;
      key = api.newIntent();
    }
    final saved = await request(
      (s) => api.changeRoom(
        s,
        widget.workspace,
        widget.sale,
        room,
        action,
        data,
        key!,
        reference: choice,
      ),
    );
    if (active && saved != null) {
      setState(() {
        reset();
        room = saved;
        loaded = true;
        key = last = null;
        note = switch (action) {
          RoomCommand.open => 'Data room opened.',
          RoomCommand.document => 'Document added.',
          RoomCommand.grant => 'Access granted.',
          RoomCommand.revoke => 'Access revoked.',
          RoomCommand.remove => 'Document removed from this room.',
        };
      });
    }
  }

  Widget field(String k, String label, int max) => TextField(
    controller: input(k),
    maxLength: max,
    enabled: !disabled,
    decoration: InputDecoration(labelText: label),
    keyboardType: k == 'days' ? TextInputType.number : TextInputType.text,
  );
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
  Widget grant(InboxRow g, bool edit) {
    final revoked = g['revoked_at'] != null,
        expiry = DateTime.parse(g['expires_at']).toLocal();
    final expired = !expiry.isAfter(DateTime.now());
    final scopes = (g['categories'] as List).cast<String>();
    return ListTile(
      contentPadding: EdgeInsets.zero,
      title: Text(g['grantee_label']),
      subtitle: Text(
        [
          g['grantee_domain'],
          g['purpose'],
          scopes.isEmpty
              ? 'All categories'
              : scopes.map(displayWords).join(', '),
          revoked
              ? 'Revoked · ${DateTime.parse(g["revoked_at"]).toLocal()}'
              : '${expired ? "Expired" : "Expires"} · $expiry',
          'Access count · ${g["access_count"]}',
        ].join('\n'),
      ),
      trailing: edit && !revoked && !expired
          ? IconButton(
              tooltip: 'Revoke access',
              icon: const Icon(Icons.person_remove_outlined),
              onPressed: disabled
                  ? null
                  : () => setState(() => reset(RoomCommand.revoke, g)),
            )
          : null,
    );
  }

  List<Widget> form(RoomCommand action) => [
    if (action == RoomCommand.open)
      const Text(
        'Opening a room creates a restricted record for this sale. Access must be granted separately.',
      ),
    if (action == RoomCommand.document) ...[
      field('title', 'Room document title', 200),
      menu('Category', saleCategories, category, (v) => category = v),
      const Text(
        'Existing recipients with this category may also see newly added documents.',
      ),
      IgnorePointer(
        ignoring: disabled,
        child: _AgreementFile(
          parent: this,
          kind: 'SALE_EVIDENCE',
          label: 'Restricted sale document',
          ready: (v) {
            if (active) {
              setState(() => file = v);
            }
          },
        ),
      ),
      if (stop != null)
        TextButton(onPressed: stop, child: const Text('Cancel upload')),
    ],
    if (action == RoomCommand.grant) ...[
      menu(
        'Recipient service',
        ['marketplace', 'professional-services'],
        domain,
        (v) => domain = v,
      ),
      field('label', 'Recipient name', 120),
      field('recipient', 'Recipient service reference', 36),
      field('purpose', 'Purpose code · title.review', 100),
      field('days', 'Days of access · 1 to 30', 2),
      const Text('Share only selected categories, including future files.'),
      Wrap(
        spacing: 8,
        children: [
          for (final type in saleCategories)
            FilterChip(
              label: Text(displayWords(type)),
              selected: categories.contains(type),
              onSelected: disabled
                  ? null
                  : (on) => setState(() {
                      if (on) {
                        categories.add(type);
                      } else {
                        categories.remove(type);
                      }
                    }),
            ),
        ],
      ),
    ],
    if (action == RoomCommand.remove)
      Text('Remove ${reference!["title"]} from the shared room?'),
    if (action == RoomCommand.revoke)
      Text('End access for ${reference!["grantee_label"]}?'),
    CheckboxListTile(
      value: checked,
      title: const Text('I reviewed the sale and the access consequences'),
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
      onPressed:
          !checked ||
              disabled ||
              proof ||
              action == RoomCommand.document && file == null
          ? null
          : submit,
      child: Text(switch (action) {
        RoomCommand.open => 'Confirm room opening',
        RoomCommand.document => 'Confirm room document',
        RoomCommand.grant => 'Confirm room access',
        RoomCommand.remove => 'Confirm file removal',
        RoomCommand.revoke => 'Confirm revocation',
      }),
    ),
    button('Cancel room changes', () => setState(reset)),
  ];
  @override
  bool get wantKeepAlive => true;
  @override
  Widget build(BuildContext context) {
    super.build(context);
    final r = room, action = command;
    final edit = widget.sale.live && r?.status == 'OPEN' && command == null;
    final children = <Widget>[
      Text('Sale data room', style: Theme.of(context).textTheme.titleLarge),
      if (action == null)
        button(loaded ? 'Refresh data room' : 'Check data room', read),
      if (busy) const LinearProgressIndicator(),
      if (error != null || note != null)
        Semantics(liveRegion: true, child: Text(error ?? note!)),
      if (loaded && r == null) ...[
        const Text('No data room has been opened for this sale.'),
        if (widget.sale.live && action == null)
          button(
            'Open data room',
            () => setState(() => reset(RoomCommand.open)),
          ),
      ],
      if (r != null) ...[
        Text(
          'Documents · ${displayWords(r.status)}',
          style: Theme.of(context).textTheme.titleMedium,
        ),
        if (r.documents.isEmpty) const Text('No files in this room.'),
        for (final d in r.documents)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(d['title']),
            subtitle: Text(displayWords(d['category'])),
            trailing: edit
                ? IconButton(
                    tooltip: 'Remove file',
                    icon: const Icon(Icons.delete_outline),
                    onPressed: disabled
                        ? null
                        : () => setState(() => reset(RoomCommand.remove, d)),
                  )
                : null,
          ),
        if (edit)
          button(
            'Add room document',
            () => setState(() => reset(RoomCommand.document)),
          ),
        Text('Shared access', style: Theme.of(context).textTheme.titleMedium),
        if (r.grants.isEmpty) const Text('No access grants recorded.'),
        for (final g in r.grants) grant(g, edit),
        if (edit)
          button(
            'Grant room access',
            () => setState(() => reset(RoomCommand.grant)),
          ),
      ],
      if (action != null) ...form(action),
    ];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      spacing: 12,
      children: children,
    );
  }
}
