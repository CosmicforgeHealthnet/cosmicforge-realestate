part of 'owner_operations.dart';

class TitleTransfersPanel extends StatefulWidget {
  const TitleTransfersPanel({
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
  State<TitleTransfersPanel> createState() => _TitleState();
}

class _TitleState extends State<TitleTransfersPanel> implements _DocumentHost {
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
        current = null;
        sites = [];
        invitations = [];
        loaded = false;
      }
      error = e is Problem
          ? e.message
          : 'Check the transfer details and retry.';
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
  List<OwnerRecord> sites = [];
  List<TitleCase> invitations = [];
  OwnerRecord? site;
  TitleCase? current;
  String? status, next;
  List<String> pages = [];
  final documents = <({String type, String? id})>[];
  TitleAction? task;
  String kind = 'TRANSFER';
  static const labels = {
    TitleAction.open: 'Open transfer',
    TitleAction.accept: 'Accept invitation',
    TitleAction.submit: 'Submit evidence for review',
    TitleAction.cancel: 'Cancel transfer',
  };
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load();
    });
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  void reset([TitleAction? action, TitleCase? selected]) {
    for (final c in fields.values) {
      c.clear();
    }
    error = note = null;
    task = action;
    if (selected != null || site == null) current = selected;
    documents
      ..clear()
      ..add((type: 'DEED_OF_ASSIGNMENT', id: null));
    kind = 'TRANSFER';
    checked = proof = false;
    top();
  }

  Future<void> load({
    String? filter,
    List<String> path = const [],
    OwnerRecord? place,
  }) async {
    if (!active || disabled) return;
    setState(() {
      site = place;
      status = filter;
      current = null;
      sites = [];
      invitations = [];
      loaded = false;
      pages = path;
      next = null;
      reset();
    });
    if (site != null) {
      final result = await request(
        (s) => api.currentTitle(s, widget.workspace, place!.id),
      );
      if (active && result != null) {
        setState(() {
          current = result.item;
          loaded = true;
        });
      }
    } else if (filter == null) {
      final results = await request(
        (s) => api.incomingTitles(s, widget.workspace),
      );
      if (active && results != null) {
        setState(() {
          invitations = results;
          loaded = true;
        });
      }
    } else {
      final result = await request((s) async {
        final page = await api.ownerProperties(
          s,
          status: filter,
          cursor: path.lastOrNull,
        );
        if (page.items.any((r) => r.status != filter) ||
            page.cursor != null && path.contains(page.cursor)) {
          throw Problem.contract;
        }
        return page;
      });
      if (active && result != null) {
        setState(() {
          sites = result.items;
          next = result.cursor;
          loaded = true;
        });
      }
    }
  }

  Future<void> refresh() => load(filter: status, path: pages, place: site);
  Future<void> submit() async {
    final action = task, row = current;
    if (action == null || !checked || proof || disabled) return;
    final data = <String, dynamic>{};
    if (action == TitleAction.open) {
      if (value('email').isEmpty ||
          value('email').toLowerCase() != value('repeat').toLowerCase()) {
        setState(() => error = 'Enter the same recipient address twice.');
        return;
      }
      data.addAll({
        'to_email': value('email'),
        'case_type': kind,
        if (value('reason').isNotEmpty) 'reason': value('reason'),
      });
    } else if (action == TitleAction.submit) {
      if (documents.any((d) => d.id == null) ||
          documents.map((d) => d.id).toSet().length != documents.length) {
        setState(
          () => error = 'Wait for each distinct document to pass scanning.',
        );
        return;
      }
      data['documents'] = documents
          .map((d) => {'media_id': d.id, 'document_type': d.type})
          .toList();
    }
    final digest = jsonEncode([
      site?.id,
      site?.version,
      row?.id,
      row?.version,
      action.name,
      data,
    ]);
    if (last != digest) {
      last = digest;
      key = api.newIntent();
    }
    final result = await request(
      (s) => api.changeTitle(
        s,
        widget.workspace,
        action,
        data,
        key!,
        site: site,
        before: row,
      ),
    );
    if (active && result != null) {
      key = last = null;
      if (action == TitleAction.accept) {
        await load();
      } else if (action == TitleAction.submit) {
        setState(() {
          reset();
          current = result;
        });
      } else {
        await load(
          filter: action == TitleAction.open ? 'TRANSFER_PENDING' : 'ACTIVE',
        );
      }
      if (active) {
        setState(
          () => note = 'Case ${result.id} · ${displayWords(result.status)}',
        );
      }
    }
  }

  Widget field(String name, String text) => TextField(
    controller: input(name),
    enabled: !disabled,
    maxLength: name == 'reason' ? 2000 : 254,
    decoration: InputDecoration(labelText: text),
    keyboardType: name == 'reason'
        ? TextInputType.text
        : TextInputType.emailAddress,
  );
  Widget heading(String text) =>
      Text(text, style: Theme.of(context).textTheme.titleLarge);
  Widget choose(TitleAction a, [TitleCase? row]) =>
      button(labels[a]!, () => setState(() => reset(a, row)));
  List<Widget> summary(TitleCase row) => [
    heading('${displayWords(row.kind)} · ${displayWords(row.status)}'),
    Text('Property · ${row.property}'),
    Text('Case · ${row.id}'),
    Text('Opened · ${DateTime.parse(row.raw["created_at"]).toLocal()}'),
    if (row.kind == 'SALE') Text('Sale · ${row.raw["sale_id"]}'),
    if (row.raw['to_email'] != null) Text('Recipient · ${row.raw["to_email"]}'),
    Text(
      row.raw['recipient_accepted'] ? 'Accepted' : 'Acceptance not recorded',
    ),
    if (row.raw['reason'] != null) Text(row.raw['reason']),
    if (row.raw['decision_note'] != null)
      Text('Review note · ${row.raw["decision_note"]}'),
    if (row.status == 'UNDER_REVIEW')
      const Text(
        'The case is with the review team. Ownership is still pending.',
      ),
    if (task == null) ...[
      if (site == null && row.canAccept) choose(TitleAction.accept, row),
      if (site != null && row.canSubmit) choose(TitleAction.submit),
      if (site != null && row.canCancel) choose(TitleAction.cancel),
    ],
    const Divider(),
  ];
  List<Widget> form(TitleAction action) => [
    heading(labels[action]!),
    if (current != null) ...summary(current!),
    if (action == TitleAction.open) ...[
      Text('Property · ${site!.id}'),
      const Text(
        'Opening a case puts the property on hold and can pause listings. The recipient must accept before you can submit evidence. Completed sales have a separate option in Sales.',
      ),
      menu('Transfer type', titleKinds, kind, (v) => kind = v),
      field('email', 'Recipient account email'),
      field('repeat', 'Confirm recipient email'),
      field('reason', 'Reason for transfer'),
    ],
    if (action == TitleAction.accept)
      const Text(
        'Confirm the exact property and case with the sender. Acceptance lets them submit evidence. Ownership still requires an independent review.',
      ),
    if (action == TitleAction.cancel)
      const Text(
        'Cancellation closes this case and releases the hold. Check any paused listings separately.',
      ),
    if (action == TitleAction.submit) ...[
      const Text(
        'Submit up to 20 private documents for review. Once submitted you cannot cancel the case here.',
      ),
      for (var i = 0; i < documents.length; i++) ...[
        menu(
          'Document type ${i + 1}',
          titleFiles,
          documents[i].type,
          (v) => documents[i] = (type: v, id: null),
        ),
        IgnorePointer(
          ignoring: disabled,
          child: KeyedSubtree(
            key: ValueKey('$i.${documents[i].type}'),
            child: _AgreementFile(
              parent: this,
              label: 'Transfer document ${i + 1}',
              kind: documents[i].type,
              ready: (v) {
                if (active &&
                    task == TitleAction.submit &&
                    i < documents.length) {
                  setState(
                    () => documents[i] = (type: documents[i].type, id: v),
                  );
                }
              },
            ),
          ),
        ),
      ],
      if (documents.length < 20)
        button(
          'Add a document',
          () => setState(
            () => documents.add((type: 'DEED_OF_ASSIGNMENT', id: null)),
          ),
        ),
      if (documents.length > 1)
        button(
          'Remove last document',
          () => setState(() => documents.removeLast()),
        ),
    ],
    CheckboxListTile(
      value: checked,
      title: const Text(
        'I have checked the property, recipient and consequences',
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
      onPressed:
          disabled ||
              !checked ||
              proof ||
              action == TitleAction.submit && documents.any((d) => d.id == null)
          ? null
          : submit,
      child: Text('Confirm ${labels[action]!.toLowerCase()}'),
    ),
    button('Go back without changes', () => setState(reset)),
  ];
  List<Widget> overview() => [
    if (site == null)
      Wrap(
        spacing: 8,
        children: [
          for (final entry in const <String?, String>{
            null: 'Received invitations',
            'TRANSFER_PENDING': 'Pending transfers',
            'ACTIVE': 'Active properties',
          }.entries)
            ChoiceChip(
              label: Text(entry.value),
              selected: status == entry.key,
              onSelected: disabled ? null : (_) => load(filter: entry.key),
            ),
        ],
      )
    else
      button('Back to properties', () => load(filter: status, path: pages)),
    button('Refresh transfers', refresh),
    if (loaded)
      if (site != null) ...[
        if (current != null)
          ...summary(current!)
        else
          const Text(
            'No ownership change case has been opened for this property.',
          ),
        if (site!.status == 'ACTIVE' &&
            (current == null ||
                {
                  'REJECTED',
                  'CANCELLED',
                  'COMPLETED',
                }.contains(current!.status)))
          choose(TitleAction.open),
      ] else if (status == null) ...[
        const Text(
          'Only invitations addressed to your verified email appear here.',
        ),
        if (invitations.isEmpty) const Text('No incoming ownership transfers.'),
        for (final row in invitations) ...summary(row),
      ] else ...[
        if (sites.isEmpty) const Text('No matching properties on this page.'),
        for (final row in sites)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(row.title),
            subtitle: Text(row.id),
            trailing: const Icon(Icons.chevron_right),
            onTap: disabled
                ? null
                : () => load(filter: status, path: pages, place: row),
          ),
        if (pages.isNotEmpty)
          button(
            'Previous properties',
            () =>
                load(filter: status, path: pages.sublist(0, pages.length - 1)),
          ),
        if (next != null)
          button(
            'More properties',
            () => load(filter: status, path: [...pages, next!]),
          ),
      ],
  ];
  @override
  Widget build(BuildContext context) {
    if (!active) return const SizedBox.shrink();
    final list = ListView(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      physics: const AlwaysScrollableScrollPhysics(),
      children: [
        Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          spacing: 12,
          children: [
            Text(
              site?.title ?? 'Ownership transfers',
              style: Theme.of(context).textTheme.headlineMedium,
            ),
            if (task == null) ...overview() else ...form(task!),
            if (busy) const LinearProgressIndicator(),
            if (error != null || note != null)
              Semantics(liveRegion: true, child: Text(error ?? note!)),
          ],
        ),
      ],
    );
    return task == null
        ? RefreshIndicator(onRefresh: refresh, child: list)
        : list;
  }
}
