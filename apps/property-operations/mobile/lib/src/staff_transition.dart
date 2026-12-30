part of 'my_authority.dart';

class _StaffTransitions extends StatefulWidget {
  const _StaffTransitions(this.area, this.back);
  final MyAuthority area;
  final VoidCallback back;
  @override
  State<_StaffTransitions> createState() => _TransitionsState();
}

class _TransitionsState extends State<_StaffTransitions> {
  final scroll = ScrollController(),
      reason = TextEditingController(),
      evidence = TextEditingController();
  MyAuthority get area => widget.area;
  StaffTransition? record;
  MembershipRow? recipient;
  StaffChange? choice;
  List<MembershipRow> rows = [];
  int offset = 0;
  int? next;
  bool busy = false, confirmed = false;
  String? filter, error, notice, key, intent;
  bool get searching => choice == StaffChange.start && recipient == null;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  @override
  void dispose() {
    scroll.dispose();
    reason.dispose();
    evidence.dispose();
    super.dispose();
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  Future<T?> call<T>(Future<T> Function(Session s) action) async {
    await area.session.waitUntilIdle();
    if (!mounted || area.session.current != area.workspace) return null;
    return area.session.canonicalRequest(action);
  }

  void reset() {
    reason.clear();
    evidence.clear();
    recipient = null;
    choice = null;
    confirmed = false;
    notice = error = null;
  }

  Future<void> load({int start = 0, bool select = false}) async {
    if (busy) return;
    top();
    setState(() {
      if (!select) {
        reset();
        record = null;
      }
      error = null;
      busy = true;
      offset = start;
      next = null;
      rows = [];
    });
    final page = await call(
      (s) => area.api.staffDirectory(
        s,
        area.workspace,
        offset,
        select ? 'ACTIVE' : filter,
      ),
    );
    if (!mounted) return;
    setState(() {
      busy = false;
      if (page == null) {
        error =
            'Unable to read employees. Check your company access and connection.';
        return;
      }
      rows = page.rows.where((v) => v.id != record?.row.id).toList();
      next = page.next;
    });
  }

  Future<void> read(String id, {String? receipt}) async {
    if (busy) return;
    top();
    setState(() {
      reset();
      record = null;
      busy = true;
      notice = receipt;
      rows = [];
      next = null;
    });
    final current = await call(
      (s) => area.api.staffRecord(s, area.workspace, id),
    );
    if (!mounted) return;
    setState(() {
      busy = false;
      record = current;
      if (current == null) {
        error =
            'Unable to read the membership. Refresh the directory before proceeding.';
      }
    });
  }

  void choose([StaffChange? action]) {
    top();
    setState(() {
      reset();
      choice = action;
    });
    if (action == StaffChange.start) load(select: true);
  }

  Future<void> send() async {
    final current = record, mode = choice;
    if (mode == null || current == null || busy || searching || !confirmed) {
      return;
    }
    final text = reason.text.trim();
    final ids = evidence.text
        .trim()
        .split(RegExp(r'[\s,]+'))
        .where((s) => s.isNotEmpty)
        .toList();
    if (text.length < 3 ||
        utf8.encode(text).length > 2000 ||
        ids.length > 30 ||
        ids.toSet().length != ids.length ||
        ids.any((v) => !uuidV7.hasMatch(v))) {
      setState(
        () => error =
            'Give a reason with at least three characters and check your evidence references.',
      );
      return;
    }
    final fingerprint = jsonEncode([
      area.workspace.id,
      mode.name,
      current.row.id,
      current.row.version,
      current.move['handover_id'],
      current.move['version'],
      recipient?.id,
      recipient?.version,
      text,
      ids,
    ]);
    if (key != fingerprint) {
      key = fingerprint;
      intent = area.api.newRequestReference();
    }
    setState(() {
      busy = true;
      error = null;
    });
    final result = await call(
      (s) => area.api.staffDecision(
        s,
        area.workspace,
        current,
        mode,
        intent!,
        text,
        ids,
        recipient,
      ),
    );
    if (!mounted) return;
    busy = false;
    if (result == null) {
      setState(
        () => error =
            'Action unconfirmed. Verify membership, current handover and recent authentication before retrying.',
      );
      return;
    }
    key = null;
    await read(current.row.id, receipt: '${mode.label} · $result');
  }

  Widget input(TextEditingController field, String label, int max) => TextField(
    controller: field,
    enabled: !busy,
    maxLength: max,
    maxLines: 4,
    minLines: 1,
    decoration: InputDecoration(labelText: label),
    onChanged: (_) => setState(() => confirmed = false),
  );
  List<Widget> details(StaffTransition info) {
    final r = info.row, h = info.move;
    return [
      TextButton(
        onPressed: busy ? null : () => load(),
        child: const Text('All employees'),
      ),
      Text(r.name, style: Theme.of(context).textTheme.titleLarge),
      Text('${r.role} · ${displayWords(r.state)} · ${r.email}'),
      Text('${displayWords(r.scope)} · ${r.scopeId}'),
      SelectableText('Membership · ${r.id} · Revision ${r.version}'),
      ExpansionTile(
        title: Text('Assignment and grants (${info.grants.length})'),
        children: [
          Text('Effective ${_time(DateTime.parse(r.raw["effective_at"]))}'),
          if (r.raw['expires_at'] != null)
            Text('Ends ${_time(DateTime.parse(r.raw["expires_at"]))}'),
          for (final k in ['department_id', 'team_id'])
            if (r.raw[k] != null) Text('${displayWords(k)} · ${r.raw[k]}'),
          for (final g in info.grants)
            ListTile(
              title: Text(
                '${g["deny"] ? "Deny" : "Grant"} · ${g["capability"]}',
              ),
              subtitle: Text(
                [
                  '${displayWords(g["scope_kind"])} · ${g["scope_id"]}${g["inherit"] ? " and descendants" : ""}',
                  if (g["require_mfa"]) 'Recent MFA required',
                  if (g["amount_limit_minor"] != null)
                    'Limit · ${formatAmount(g["currency"], g["amount_limit_minor"])}',
                  if (g["expires_at"] != null)
                    'Ends ${_time(DateTime.parse(g["expires_at"]))}',
                ].join('\n'),
              ),
            ),
        ],
      ),
      if (h.isEmpty)
        const Text('No handover on file.')
      else ...[
        Text(
          'Last handover · ${displayWords(h["status"])}',
          style: Theme.of(context).textTheme.titleMedium,
        ),
        SelectableText(
          'Successor membership · ${h["successor_membership_id"]}',
        ),
        Text(h['reason']),
        for (final id in h['evidence_ids'] ?? [])
          SelectableText('Evidence · $id'),
        if ((h['completion_reason'] ?? '') != '') Text(h['completion_reason']),
        Text('${_time(DateTime.parse(h["created_at"]))} · ${h["handover_id"]}'),
      ],
      if (choice case final action?) ...[
        Text(action.label, style: Theme.of(context).textTheme.titleMedium),
        Text(action.hint),
        if (recipient case final v?)
          Text('Successor · ${v.name} · ${v.email} · ${v.role} · ${v.id}'),
        if (!searching) ...[
          input(reason, 'Written reason', 2000),
          if (action == StaffChange.start)
            input(evidence, 'Evidence references (optional, up to 30)', 1200),
          CheckboxListTile(
            value: confirmed,
            title: Text(
              'I reviewed this action for ${r.email} at ${area.workspace.title}.',
            ),
            onChanged: busy
                ? null
                : (v) => setState(() => confirmed = v == true),
          ),
          FilledButton(
            onPressed: busy || !confirmed ? null : send,
            child: Text('Confirm ${action.label.toLowerCase()}'),
          ),
        ],
        TextButton(
          onPressed: busy ? null : () => choose(),
          child: const Text('Cancel'),
        ),
      ] else
        for (final action in info.choices)
          OutlinedButton(
            onPressed: busy ? null : () => choose(action),
            child: Text(action.label),
          ),
    ];
  }

  @override
  Widget build(BuildContext context) => SingleChildScrollView(
    controller: scroll,
    padding: const EdgeInsets.all(20),
    child: Column(
      spacing: 12,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        TextButton(
          onPressed: busy ? null : widget.back,
          child: const Text('Back to my authority'),
        ),
        Text(
          'Staff handovers',
          style: Theme.of(context).textTheme.headlineMedium,
        ),
        Text('${area.workspace.title} · Access and membership history'),
        if (busy) const LinearProgressIndicator(),
        if (notice != null) Semantics(liveRegion: true, child: Text(notice!)),
        if (error != null)
          Semantics(
            liveRegion: true,
            child: Text(
              error!,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            ),
          ),
        if (record != null) ...details(record!),
        if (record == null || searching) ...[
          if (searching)
            Text(
              'Choose an active successor',
              style: Theme.of(context).textTheme.titleMedium,
            )
          else
            DropdownButtonFormField<String>(
              initialValue: filter ?? '',
              decoration: const InputDecoration(labelText: 'Membership status'),
              items: [
                const DropdownMenuItem(value: '', child: Text('All statuses')),
                for (final k in MembershipRow.states)
                  DropdownMenuItem(value: k, child: Text(displayWords(k))),
              ],
              onChanged: busy
                  ? null
                  : (v) {
                      filter = v == '' ? null : v;
                      load();
                    },
            ),
          if (!busy && error != null)
            OutlinedButton(
              onPressed: () => load(start: offset, select: searching),
              child: const Text('Retry'),
            ),
          if (!busy && error == null && rows.isEmpty)
            const Text('No visible employees on this page.'),
          for (final row in rows)
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(row.name),
              subtitle: Text(
                '${row.email} · ${row.role} · ${displayWords(row.state)}',
              ),
              trailing: const Icon(Icons.chevron_right),
              onTap: busy
                  ? null
                  : () {
                      if (searching) {
                        setState(() => recipient = row);
                        top();
                      } else {
                        read(row.id);
                      }
                    },
            ),
          if (offset > 0)
            TextButton(
              onPressed: busy
                  ? null
                  : () => load(start: offset - 20, select: searching),
              child: const Text('Previous page'),
            ),
          if (next != null)
            OutlinedButton(
              onPressed: busy
                  ? null
                  : () => load(start: next!, select: searching),
              child: const Text('Next page'),
            ),
        ],
      ],
    ),
  );
}
