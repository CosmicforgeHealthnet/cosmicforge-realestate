part of 'my_authority.dart';

class _CompanyStructure extends StatefulWidget {
  const _CompanyStructure(this.area, this.member, this.back);
  final MyAuthority area;
  final MemberAuthority member;
  final VoidCallback back;
  @override
  State<_CompanyStructure> createState() => _CompanyStructureState();
}

class _CompanyStructureState extends State<_CompanyStructure> {
  final scroll = ScrollController(),
      name = TextEditingController(),
      zone = TextEditingController(),
      currency = TextEditingController();
  MyAuthority get area => widget.area;
  CompanyLevel kind = CompanyLevel.regions;
  CompanyLevel? edit;
  CompanyUnits? page;
  CompanyUnit? row, existing, under;
  int offset = 0;
  bool busy = false, confirmed = false;
  String? filter, status, error, notice, key, intent;
  MemberAuthority get me => row?.member ?? page?.member ?? widget.member;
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
    name.dispose();
    zone.dispose();
    currency.dispose();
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

  Future<void> load({int start = 0, String? id}) async {
    if (busy) return;
    top();
    setState(() {
      busy = true;
      offset = start;
      edit = null;
      row = null;
      page = null;
      notice = error = null;
    });
    if (id != null) {
      row = await call(
        (s) => area.api.companyUnit(s, area.workspace, kind, id),
      );
    } else {
      page = await call(
        (s) => area.api.companyUnits(s, area.workspace, kind, offset, filter),
      );
    }
    if (mounted) {
      setState(() {
        busy = false;
        if (page == null && row == null) {
          error =
              'Could not load the record. Check your connection and company access.';
        }
      });
    }
  }

  void begin(CompanyLevel target, {CompanyUnit? from, CompanyUnit? parent}) {
    top();
    setState(() {
      edit = target;
      under = parent;
      existing = from;
      error = notice = null;
      name.text = from?.name ?? '';
      zone.text = from?.zone ?? '';
      currency.text = from?.currency ?? '';
      status = from?.status;
      confirmed = false;
    });
  }

  Future<void> save() async {
    final type = edit;
    if (type == null || busy || !confirmed) return;
    final text = name.text.trim(),
        tz = zone.text.trim(),
        code = currency.text.trim().toUpperCase();
    if (text.isEmpty ||
        utf8.encode(text).length > 200 ||
        code.isNotEmpty && !RegExp(r'^[A-Z]{3}$').hasMatch(code)) {
      setState(
        () => error = 'Check the name length and three-letter currency code.',
      );
      return;
    }
    final fingerprint = jsonEncode([
      area.workspace.id,
      type.name,
      existing?.id,
      existing?.version,
      under?.id,
      under?.version,
      text,
      status,
      tz,
      code,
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
      (s) => area.api.saveCompanyUnit(
        s,
        area.workspace,
        type,
        text,
        intent!,
        existing: existing,
        under: under,
        status: status,
        zone: tz.isEmpty ? null : tz,
        currency: code.isEmpty ? null : code,
      ),
    );
    if (!mounted) return;
    top();
    setState(() {
      busy = false;
      if (result == null) {
        error =
            'Save unconfirmed. Verify company access and the latest record before retrying.';
        return;
      }
      notice = '${result.name} · Saved revision ${result.version}';
      key = null;
      kind = type;
      edit = null;
      row = result;
      offset = 0;
      filter = null;
    });
  }

  Widget field(String label, TextEditingController value, int max) => TextField(
    controller: value,
    enabled: !busy,
    maxLength: max,
    decoration: InputDecoration(labelText: label),
    onChanged: (_) => setState(() => confirmed = false),
  );
  Widget statePicker(CompanyLevel type, {bool change = false}) =>
      DropdownButtonFormField<String>(
        key: ValueKey([type, change, filter, status].join('/')),
        initialValue: change ? status : filter ?? '',
        decoration: InputDecoration(
          labelText: change ? 'Operating status' : 'Status',
        ),
        items: [
          if (!change)
            const DropdownMenuItem(value: '', child: Text('All statuses')),
          for (final s in type.statuses)
            DropdownMenuItem(value: s, child: Text(displayWords(s))),
        ],
        onChanged: busy
            ? null
            : (v) {
                if (change) {
                  setState(() {
                    status = v;
                    confirmed = false;
                  });
                } else {
                  filter = v == '' ? null : v;
                  load();
                }
              },
      );
  List<Widget> editor(CompanyLevel type) => [
    Text(
      '${existing == null ? "Add" : "Edit"} ${type.label.toLowerCase()}',
      style: Theme.of(context).textTheme.titleLarge,
    ),
    if (under != null) Text('Under ${under!.name} · ${under!.id}'),
    if (existing != null)
      Text('Revision ${existing!.version} · ${existing!.id}'),
    field('${type.label} name', name, 200),
    if (type == CompanyLevel.branches) ...[
      const Text(
        'Blank fields inherit company defaults for a new branch. These are operating settings for this branch.',
      ),
      field('Time zone', zone, 100),
      field('Operating currency', currency, 3),
    ],
    if (existing != null && me.structureWrite())
      statePicker(type, change: true),
    CheckboxListTile(
      value: confirmed,
      title: const Text(
        'I reviewed the company and these changes. Status changes can affect staff access.',
      ),
      onChanged: busy ? null : (v) => setState(() => confirmed = v == true),
    ),
    FilledButton(
      onPressed: busy || !confirmed ? null : save,
      child: Text('Save ${type.label.toLowerCase()}'),
    ),
    TextButton(
      onPressed: busy
          ? null
          : () {
              top();
              setState(() {
                edit = null;
                error = null;
              });
            },
      child: const Text('Cancel'),
    ),
  ];
  List<Widget> detail(CompanyUnit item) => [
    TextButton(
      onPressed: () => load(start: offset),
      child: Text('Back to ${kind.name}'),
    ),
    Text('${kind.label} · ${displayWords(item.status)}'),
    Text(item.name, style: Theme.of(context).textTheme.titleLarge),
    SelectableText('Revision ${item.version} · ${item.id}'),
    if (item.zone != null) Text('${item.zone} · ${item.currency}'),
    if (item.parent != null)
      SelectableText('${kind.parent!.label} · ${item.parent}'),
    if (item.editable) ...[
      OutlinedButton(
        onPressed: () => begin(kind, from: item),
        child: Text('Edit ${kind.label.toLowerCase()}'),
      ),
      if (kind.child != null && item.status == 'ACTIVE')
        FilledButton(
          onPressed: () => begin(kind.child!, parent: item),
          child: Text('Add ${kind.child!.label.toLowerCase()}'),
        ),
    ],
  ];
  @override
  Widget build(BuildContext context) => SingleChildScrollView(
    controller: scroll,
    padding: const EdgeInsets.all(20),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      spacing: 14,
      children: [
        TextButton(
          onPressed: busy ? null : widget.back,
          child: const Text('Back to my authority'),
        ),
        Text(
          'Company structure',
          style: Theme.of(context).textTheme.headlineMedium,
        ),
        Text('${area.workspace.title} · ${me.role}'),
        const Divider(),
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
        if (edit != null)
          ...editor(edit!)
        else if (row != null)
          ...detail(row!)
        else ...[
          Wrap(
            runSpacing: 8,
            spacing: 8,
            children: [
              for (final k in CompanyLevel.values)
                ChoiceChip(
                  materialTapTargetSize: MaterialTapTargetSize.padded,
                  showCheckmark: false,
                  labelPadding: const EdgeInsets.symmetric(horizontal: 8),
                  label: Text(displayWords(k.name)),
                  selected: kind == k,
                  onSelected: busy
                      ? null
                      : (_) {
                          kind = k;
                          filter = null;
                          load();
                        },
                ),
            ],
          ),
          statePicker(kind),
          if (page case final data?) ...[
            if (me.structureWrite() && kind.index <= 1)
              FilledButton(
                onPressed: () => begin(kind),
                child: Text(
                  kind == CompanyLevel.regions
                      ? 'Add region'
                      : 'Add branch without region',
                ),
              ),
            if (kind.parent != null &&
                me.grants.any(
                  (g) => g['capability'] == 'hierarchy:write' && !g['deny'],
                ))
              Text(
                'To add a ${kind.label.toLowerCase()} under a ${kind.parent!.label.toLowerCase()}, open an active record in ${displayWords(kind.parent!.name)}.',
              ),
            if (data.rows.isEmpty)
              Text('No visible ${kind.name} on this page.'),
            for (final item in data.rows)
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(item.name),
                subtitle: Text(
                  '${displayWords(item.status)}${item.zone == null ? "" : " · ${item.currency} · ${item.zone}"}',
                ),
                trailing: const Icon(Icons.chevron_right),
                onTap: () => load(start: offset, id: item.id),
              ),
            if (offset > 0)
              TextButton(
                onPressed: () => load(start: offset - 20),
                child: const Text('Previous page'),
              ),
            if (data.next != null)
              OutlinedButton(
                onPressed: () => load(start: data.next!),
                child: const Text('Next page'),
              ),
          ] else if (!busy)
            OutlinedButton(
              onPressed: () => load(start: offset),
              child: const Text('Retry'),
            ),
        ],
      ],
    ),
  );
}
