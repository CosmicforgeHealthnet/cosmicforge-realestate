import 'dart:convert';
import 'package:flutter/material.dart';
import 'gateway.dart';
import 'inventory_types.dart';
import 'models.dart';
import 'portfolio_home.dart';
import 'security_proof.dart';
import 'session_controller.dart';

class CompanyInventory extends StatefulWidget {
  const CompanyInventory({
    super.key,
    required this.session,
    required this.api,
    required this.workspace,
  });
  final SessionController session;
  final Gateway api;
  final Workspace workspace;
  @override
  State<CompanyInventory> createState() => _InventoryState();
}

class _InventoryState extends State<CompanyInventory> {
  Workspace get w => widget.workspace;
  Gateway get api => widget.api;
  SessionController get session => widget.session;
  final scroll = ScrollController();
  final fields = <String, TextEditingController>{};
  TextEditingController input(String name) =>
      fields.putIfAbsent(name, () => TextEditingController());
  String value(String name) => input(name).text.trim();
  MemberAuthority? member;
  String kind = 'PROPERTY';
  String? status, notice, error, editing, branch, previous, intent;
  int offset = 0, more = 0;
  bool busy = false, proof = false, renaming = false;
  StockNode? record, parent, room;
  StockNode? get source => renaming ? null : record ?? parent;
  List<StockNode>? rows, types;
  List<Map<String, dynamic>>? history;
  CompanyUnits? branches;
  List<String> get groups => member?.inventoryGroups ?? [];
  bool can(String k, [StockNode? n]) =>
      member!.inventoryAllows(stockCap(k, write: true), node: n);
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  @override
  void dispose() {
    for (final f in fields.values) {
      f.dispose();
    }
    scroll.dispose();
    super.dispose();
  }

  Future<T> request<T>(Future<T> Function(Session) action) async {
    final v = await session.canonicalRequest(action);
    if (!mounted || session.current != w || v == null) {
      throw session.problem ?? Problem.conflict;
    }
    return v;
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  void clear() {
    for (final f in fields.entries) {
      if (f.key != 'query') f.value.clear();
    }
    proof = renaming = false;
    types = null;
    room = null;
    branches = null;
    branch = null;
    editing = null;
    history = null;
    more = 0;
    error = notice = null;
  }

  Future<void> run(Future<void> Function() task) async {
    if (busy || !mounted) return;
    setState(() {
      busy = true;
      error = notice = null;
    });
    try {
      await session.waitUntilIdle();
      if (!mounted || session.current != w) return;
      member = await request((s) => api.myAuthority(s, w));
      await task();
    } on Problem catch (e) {
      if (e == Problem.stepUp) proof = true;
      if (e == Problem.denied) {
        clear();
        member = null;
        rows = null;
        record = null;
        parent = null;
        input('query').clear();
      }
      error = e.message;
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> load({String? group, StockNode? under, int page = 0}) =>
      run(() async {
        clear();
        rows = null;
        record = null;
        if (group != null) {
          kind = group;
          parent = under;
          status = null;
          input('query').clear();
        }
        if (groups.isEmpty) throw Problem.denied;
        if (!groups.contains(kind)) {
          kind = groups.first;
          parent = null;
        }
        offset = page;
        rows = await request(
          (s) => api.stockIndex(
            s,
            w,
            kind,
            owner: parent?.id,
            state: status,
            q: value('query'),
            offset: page,
          ),
        );
        top();
      });
  Future<void> open(StockNode n) => run(() async {
    final r = await request((s) => api.stockRecord(s, w, n.kind, n.id));
    clear();
    record = r;
    if (r.kind != kind || parent?.id == r.id) {
      rows = null;
      parent = null;
      kind = r.kind;
      status = null;
      offset = 0;
      input('query').clear();
    }
    top();
  });
  Future<void> changes(int page) => run(() async {
    history = await request((s) => api.stockHistory(s, w, record!, page));
    more = page;
  });
  Future<void> options(int page) async {
    final p = source;
    if (!renaming && p == null && member!.structureRead) {
      branches = await request(
        (s) => api.companyUnits(s, w, CompanyLevel.branches, page, 'ACTIVE'),
      );
      branch = null;
    }
    final property = p?.kind == 'PROPERTY' ? p?.id : p?.property;
    if (!renaming &&
        editing == 'ROOM' &&
        property != null &&
        groups.contains('ROOM_TYPE')) {
      types = await request(
        (s) => api.stockIndex(s, w, 'ROOM_TYPE', owner: property, offset: page),
      );
      room = null;
    }
    more = page;
  }

  Future<void> start(String k, {bool rename = false}) => run(() async {
    clear();
    renaming = rename;
    editing = k;
    if (rename) {
      input('name').text = record!.name;
      input('code').text = record!.code;
    }
    await options(0);
    top();
  });
  Future<void> security(String method, String code, String? challenge) =>
      run(() async {
        if (await request(
          (s) => api.confirmAccountProof(s, method, code, challenge: challenge),
        )) {
          proof = false;
          notice = 'Security confirmed. Check the details before saving.';
        }
      });
  Future<void> save() => run(() async {
    final k = editing!;
    final values = <String, dynamic>{};
    for (final key in stockFields(k)) {
      final raw = value(key);
      if (raw.isEmpty) continue;
      if (stockNumbers.contains(key)) {
        final n = ['latitude', 'longitude'].contains(key)
            ? double.tryParse(raw)
            : int.tryParse(raw);
        if (n == null || !n.isFinite) throw Problem.invalid;
        values[key] = n;
      } else {
        values[key] = raw;
      }
    }
    final selected =
        branch ?? (value('branch').isEmpty ? null : value('branch'));
    final p = source;
    final payload = jsonEncode([
      k,
      p?.id,
      p?.version,
      renaming,
      record?.id,
      record?.version,
      room?.id,
      selected,
      values,
      value('name'),
      value('code'),
      value('capacity_code'),
      value('reason'),
    ]);
    if (previous != payload) {
      previous = payload;
      intent = api.newIntent();
    }
    final n = await request(
      (s) => api.saveStock(
        s,
        w,
        k,
        name: value('name'),
        code: value('code'),
        intent: intent!,
        before: renaming ? record : null,
        parent: p,
        inside: p != null && record == null,
        room: room,
        branch: selected,
        attributes: values,
        reason: value('reason'),
        capacityCode: value('capacity_code'),
      ),
    );
    final edited = renaming;
    clear();
    rows = null;
    record = n;
    kind = k;
    parent = null;
    offset = 0;
    status = null;
    input('query').clear();
    notice = edited
        ? 'Record updated.'
        : 'Draft saved. Check its location before activation.';
    previous = intent = null;
    top();
  });
  Widget choose(
    String label,
    String current,
    Map<String, String> labels,
    ValueChanged<String> change,
  ) => DropdownButtonFormField<String>(
    key: ValueKey('$label/$current/$more'),
    initialValue: current,
    isExpanded: true,
    decoration: InputDecoration(labelText: label),
    items: [
      for (final v in labels.entries)
        DropdownMenuItem(
          value: v.key,
          child: Text(v.value, overflow: TextOverflow.ellipsis),
        ),
    ],
    onChanged: (v) {
      if (v != null) change(v);
    },
  );
  Widget pager(int start, ValueChanged<int> page, {bool next = true}) => Wrap(
    alignment: WrapAlignment.spaceBetween,
    crossAxisAlignment: WrapCrossAlignment.center,
    children: [
      TextButton(
        onPressed: start == 0 ? null : () => page(start - 20),
        child: const Text('Previous'),
      ),
      Text('Page ${start ~/ 20 + 1}'),
      TextButton(
        onPressed: start < 100000 && next ? () => page(start + 20) : null,
        child: const Text('Next page'),
      ),
    ],
  );
  Widget field(String key, [String? label]) => TextField(
    controller: input(key),
    decoration: InputDecoration(labelText: label ?? displayWords(key)),
    keyboardType: stockNumbers.contains(key)
        ? const TextInputType.numberWithOptions(signed: true, decimal: true)
        : null,
  );
  List<Widget> editor() {
    final k = editing!, p = source;
    final missingBranch =
        !renaming && p == null && member!.structureRead && branch == null;
    return [
      Text(
        '${renaming ? "Edit" : "New"} ${displayWords(k).toLowerCase()}',
        style: Theme.of(context).textTheme.titleLarge,
      ),
      if (p != null)
        Text(
          '${p.kind == "PORTFOLIO" && inventoryTypes[k]!["member"] == true ? "Portfolio membership" : "Located in"} · ${p.name} · ${p.code} · ${p.currency} · ${p.zone}',
        ),
      if (!renaming && p == null) ...[
        if (member!.structureRead) ...[
          choose(
            'Operating branch',
            branch ?? '',
            {
              '': 'Select an active branch',
              for (final b in branches?.rows ?? <CompanyUnit>[])
                if (member!.inventoryAllows(
                  stockCap(k, write: true),
                  branch: b.id,
                ))
                  b.id: '${b.name} · ${b.currency}',
            },
            (v) => setState(() => branch = v.isEmpty ? null : v),
          ),
          pager(
            more,
            (n) => run(() => options(n)),
            next: branches?.next != null,
          ),
        ] else
          field('branch', 'Authorised branch reference'),
      ],
      if (types != null) ...[
        choose(
          'Room type',
          room?.id ?? '',
          {
            '': 'No type selected',
            for (final n in types!)
              if (n.editable) n.id: '${n.name} · ${n.code}',
          },
          (v) =>
              setState(() => room = types!.where((n) => n.id == v).firstOrNull),
        ),
        pager(more, (n) => run(() => options(n))),
      ],
      field('name', 'Record name'),
      field('code', 'Inventory code'),
      const Text(
        'Start the code with a letter or digit. Use letters, digits, dot, underscore or hyphen.',
      ),
      if (renaming) ...[
        Text(
          'Editing version ${record!.version}. Structure and placement will stay the same.',
        ),
        field('reason', 'Reason for change'),
      ] else ...[
        field('capacity_code', 'Operating capacity code (optional)'),
        ExpansionTile(
          title: const Text('Location and specifications'),
          children: [
            for (final key in stockFields(k))
              Padding(
                padding: const EdgeInsets.only(bottom: 12),
                child: field(key),
              ),
            if (stockFields(k).contains('latitude'))
              const Text(
                'Enter both coordinates together. Use a two-letter jurisdiction such as NG.',
              ),
          ],
        ),
      ],
      if (proof)
        SecurityProof(
          session: session,
          api: api,
          busy: busy,
          confirm: security,
        ),
      FilledButton(
        onPressed: proof || missingBranch ? null : save,
        child: Text(renaming ? 'Save changes' : 'Save inventory draft'),
      ),
      TextButton(onPressed: () => setState(clear), child: const Text('Cancel')),
    ];
  }

  List<Widget> details(StockNode n) => [
    Align(
      alignment: AlignmentDirectional.centerStart,
      child: TextButton.icon(
        onPressed: () => load(page: offset),
        icon: const Icon(Icons.arrow_back),
        label: Text(inventoryTypes[kind]!['title']),
      ),
    ),
    Text(n.name, style: Theme.of(context).textTheme.titleLarge),
    Text('${displayWords(n.kind)} · ${n.code} · ${displayWords(n.state)}'),
    Text(
      '${n.currency} · ${n.zone} · ${n.property == null ? "Record check" : "Property check"} · ${displayWords(n.verification)}',
    ),
    for (final e in n.attributes.entries)
      if (e.value is num || e.value is String)
        Text('${displayWords(e.key)} · ${e.value}'),
    ExpansionTile(
      title: const Text('Record and parent references'),
      children: [
        SelectableText('Record ${n.id} · Version ${n.version}'),
        SelectableText('Branch ${n.branch}'),
        for (final edge in n.parents)
          SelectableText(
            '${displayWords(edge["relation"])} · ${edge["parent_id"]}',
          ),
        if (n.roomType != null) SelectableText('Room type ${n.roomType}'),
      ],
    ),
    if (n.editable && can(n.kind, n))
      OutlinedButton(
        onPressed: () => start(n.kind, rename: true),
        child: const Text('Edit name and code'),
      ),
    for (final k in groups)
      if (stockNested(k, n.kind))
        OutlinedButton(
          onPressed: () => load(group: k, under: n),
          child: Text('View ${inventoryTypes[k]!["title"].toLowerCase()}'),
        ),
    if (n.editable)
      Wrap(
        spacing: 8,
        children: [
          for (final k in groups)
            if (stockParent(k, n.kind) && can(k, n))
              TextButton.icon(
                onPressed: () => start(k),
                icon: const Icon(Icons.add),
                label: Text('Add ${displayWords(k).toLowerCase()}'),
              ),
        ],
      ),
    if (member!.inventoryAllows('structure:read'))
      OutlinedButton(
        onPressed: () => changes(0),
        child: const Text('Change history'),
      ),
    if (history != null) ...[
      if (history!.isEmpty) const Text('No changes on this page.'),
      for (final h in history!)
        ListTile(
          title: Text(displayWords(h['operation'])),
          subtitle: Text(
            '${DateTime.parse(h["created_at"]).toLocal()} · Staff account ${h["actor_id"]}',
          ),
        ),
      pager(more, changes, next: history!.length == 20),
    ],
  ];
  List<Widget> register() => [
    if (parent == null)
      choose('Inventory group', kind, {
        for (final k in groups) k: inventoryTypes[k]!['title'],
      }, (k) => load(group: k))
    else ...[
      TextButton.icon(
        onPressed: () => open(parent!),
        icon: const Icon(Icons.arrow_back),
        label: Text(parent!.name),
      ),
      Text(
        inventoryTypes[kind]!['title'],
        style: Theme.of(context).textTheme.titleLarge,
      ),
    ],
    if (can(kind, parent))
      if (parent != null || inventoryTypes[kind]!['root'] == true)
        FilledButton.icon(
          onPressed: () => start(kind),
          icon: const Icon(Icons.add),
          label: Text('Add ${displayWords(kind).toLowerCase()}'),
        )
      else
        const Text(
          'To add a record, open its parent in the inventory group above.',
        ),
    TextField(
      controller: input('query'),
      decoration: const InputDecoration(
        labelText: 'Name or code',
        prefixIcon: Icon(Icons.search),
      ),
      onSubmitted: (_) => load(),
    ),
    choose(
      'Status',
      status ?? '',
      {'': 'All statuses', for (final v in stockStates) v: displayWords(v)},
      (v) {
        status = v.isEmpty ? null : v;
        load();
      },
    ),
    OutlinedButton(
      onPressed: () => load(),
      child: const Text('Search inventory'),
    ),
    if (rows != null) ...[
      if (rows!.isEmpty)
        const Text(
          'No visible records on this page. Check the filters or try another page.',
        ),
      for (final n in rows!)
        ListTile(
          leading: const Icon(Icons.layers_outlined),
          title: Text(n.name),
          subtitle: Text('${n.code} · ${displayWords(n.state)}'),
          trailing: const Icon(Icons.chevron_right),
          onTap: () => open(n),
        ),
      pager(offset, (n) => load(page: n)),
    ],
  ];
  @override
  Widget build(BuildContext context) {
    final body = <Widget>[
      Text(
        'Sites and spaces',
        style: Theme.of(context).textTheme.headlineSmall,
      ),
      Text('${w.title} · Company inventory'),
      if (busy) const LinearProgressIndicator(),
      if (notice != null) Semantics(liveRegion: true, child: Text(notice!)),
      if (member != null && groups.contains(kind)) ...[
        if (editing != null)
          ...editor()
        else if (record != null)
          ...details(record!)
        else
          ...register(),
      ] else if (!busy)
        TextButton(
          onPressed: () => load(),
          child: const Text('Check inventory access'),
        ),
      if (error != null)
        Semantics(
          liveRegion: true,
          child: Text(
            error!,
            style: TextStyle(color: Theme.of(context).colorScheme.error),
          ),
        ),
    ];
    final list = ListView(
      controller: scroll,
      physics: const AlwaysScrollableScrollPhysics(),
      padding: const EdgeInsets.all(20),
      children: [
        for (final child in body)
          Padding(padding: const EdgeInsets.only(bottom: 12), child: child),
      ],
    );
    return AbsorbPointer(
      absorbing: busy,
      child: editing != null
          ? list
          : RefreshIndicator(
              onRefresh: () =>
                  record == null ? load(page: offset) : open(record!),
              child: list,
            ),
    );
  }
}
