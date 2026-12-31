part of 'professional_services.dart';

class _PracticeSchedule extends StatefulWidget {
  const _PracticeSchedule({
    required this.area,
    required this.back,
    required this.history,
  });
  final ProfessionalServices area;
  final VoidCallback back;
  final bool history;
  @override
  State<_PracticeSchedule> createState() => _ScheduleState();
}

class _ScheduleState extends State<_PracticeSchedule> {
  final scroll = ScrollController(),
      details = TextEditingController(),
      property = TextEditingController(),
      project = TextEditingController();
  ProfessionalServices get area => widget.area;
  OwnerPage<PracticeVisit>? page;
  PracticeVisit? selected;
  PracticeTimeline? history;
  bool busy = false, confirmed = false, cancel = false, grant = false;
  String? error, cursor, notice, hash, intent, propertyRef, projectRef;
  String local(DateTime t) =>
      '${MaterialLocalizations.of(context).formatMediumDate(t)} ${t.year} · ${TimeOfDay.fromDateTime(t).format(context)}';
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
    details.dispose();
    property.dispose();
    project.dispose();
    super.dispose();
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  Future<void> load({String? after}) async {
    if (busy) return;
    top();
    final ws = area.workspace;
    setState(() {
      busy = true;
      cursor = after;
      page = null;
      error = null;
      history = null;
    });
    await area.session.waitUntilIdle();
    if (!mounted) return;
    if (widget.history) {
      history = await area.session.scopedRequest(
        ws,
        (s) => area.api.timeline(s, ws, propertyRef, projectRef),
      );
    } else {
      page = await area.session.scopedRequest(
        ws,
        (s) => area.api.visits(s, ws, after),
      );
    }
    if (mounted) {
      setState(() {
        busy = false;
        if (page == null && history == null) {
          error = 'Could not load records. Check your connection and retry.';
        }
      });
    }
  }

  void filter() {
    final p = property.text.trim(), j = project.text.trim();
    final id = RegExp(
      r'^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-7[a-fA-F0-9]{3}-[89aAbB][a-fA-F0-9]{3}-[a-fA-F0-9]{12}$',
    );
    if ([p, j].any((v) => v.isNotEmpty && !id.hasMatch(v))) {
      setState(
        () => error =
            'Enter valid property and project references or leave them blank.',
      );
      return;
    }
    propertyRef = p.isEmpty ? null : p.toLowerCase();
    projectRef = j.isEmpty ? null : j.toLowerCase();
    load();
  }

  void choose([PracticeVisit? row, bool remove = false]) {
    if (busy) return;
    top();
    setState(() {
      selected = row;
      details.clear();
      cancel = remove;
      error = notice = null;
      confirmed = grant = false;
    });
  }

  Future<void> send() async {
    final visit = selected;
    if (busy || visit == null || !confirmed) return;
    final ws = area.workspace;
    final scope = grant ? details.text.trim() : '',
        reason = cancel ? details.text.trim() : '';
    if (grant && scope.length < 3) {
      setState(() => error = 'Specify the areas the visitor may enter.');
      return;
    }
    final key = jsonEncode([
      ws.id,
      visit.id,
      visit.version,
      cancel,
      grant,
      scope,
      reason,
    ]);
    if (hash != key) {
      hash = key;
      intent = area.api.newRequestReference();
    }
    setState(() {
      busy = true;
      error = null;
    });
    await area.session.waitUntilIdle();
    if (!mounted) return;
    final result = await area.session.scopedRequest(
      ws,
      (s) => area.api.answerVisit(
        s,
        ws,
        visit,
        cursor,
        cancel,
        grant,
        scope,
        reason,
        intent!,
      ),
      write: true,
    );
    if (!mounted) return;
    busy = false;
    if (result == null) {
      setState(
        () => error =
            'Action unconfirmed. Verify the current appointment before retrying.',
      );
      return;
    }
    hash = null;
    choose();
    setState(
      () => notice =
          '${result.title} · ${displayWords(result.state)} · ${local(result.start)}',
    );
    await load(after: cursor);
  }

  Widget visit(PracticeVisit b) => Card(
    child: Padding(
      padding: const EdgeInsets.all(16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        spacing: 8,
        children: [
          Text(b.title, style: Theme.of(context).textTheme.titleLarge),
          Text(
            '${displayWords(b.state)} · ${displayWords(b.kind)} · ${displayWords(b.raw["mode"])}',
          ),
          Text(
            '${local(b.start)} – ${local(b.end)}',
            style: Theme.of(context).textTheme.titleMedium,
          ),
          Text(
            'Scheduled in ${b.raw["timezone"]} · Time changes · ${b.raw["reschedules"]}',
          ),
          SelectableText(
            b.raw['mandate_id'] != null
                ? 'Mandate · ${b.raw["mandate_id"]}'
                : 'Request · ${b.raw["request_id"]}',
          ),
          for (final name in [
            'directions',
            'access_requirements',
            'attendee_name',
            'attendee_authority',
            'reason',
          ])
            if (b.raw[name] != '')
              Text('${displayWords(name)} · ${b.raw[name]}'),
          if (selected == null) ...[
            if (b.canConfirm)
              FilledButton(
                onPressed: busy ? null : () => choose(b),
                child: const Text('Review time'),
              ),
            if (b.canCancel)
              OutlinedButton(
                onPressed: busy ? null : () => choose(b, true),
                child: const Text('Cancel appointment'),
              ),
          ] else ...[
            if (cancel)
              const Text(
                'Cancellation revokes existing entry permission for this visit.',
              ),
            if (!cancel && b.kind == 'SITE_VISIT') ...[
              const Text('Confirming the visit alone does not grant entry.'),
              Text('Entry holder · ${b.holder}'),
              Text(
                'Access window · ${local(b.start.subtract(const Duration(minutes: 30)))} – ${local(b.end.add(const Duration(minutes: 30)))}',
              ),
              CheckboxListTile(
                value: grant,
                title: const Text(
                  'I have authority to grant property entry for this visit.',
                ),
                onChanged: busy
                    ? null
                    : (v) => setState(() {
                        grant = v == true;
                        confirmed = false;
                        details.clear();
                      }),
              ),
            ],
            if (grant || cancel)
              TextField(
                controller: details,
                enabled: !busy,
                maxLength: 500,
                decoration: InputDecoration(
                  labelText: cancel ? 'Cancellation reason' : 'Permitted areas',
                ),
                onChanged: (_) => setState(() => confirmed = false),
              ),
            CheckboxListTile(
              value: confirmed,
              title: Text(
                'I reviewed this ${cancel
                    ? "cancellation"
                    : grant
                    ? "time and entry grant"
                    : "time"} for ${area.workspace.title}.',
              ),
              onChanged: busy
                  ? null
                  : (v) => setState(() => confirmed = v == true),
            ),
            FilledButton(
              onPressed: confirmed && !busy ? send : null,
              child: Text(
                cancel
                    ? 'Confirm cancellation'
                    : grant
                    ? 'Confirm time and grant entry'
                    : 'Confirm time',
              ),
            ),
            TextButton(
              onPressed: busy ? null : () => choose(),
              child: const Text('Go back'),
            ),
          ],
        ],
      ),
    ),
  );

  Widget event(Map<String, dynamic> s) {
    final m = history!.works[s['mandate_id']]!;
    return ExpansionTile(
      title: Text(s['title']),
      subtitle: Text(
        '${displayWords(s["kind"])} · ${displayWords(s["state"])}\n${local(DateTime.parse(s["at"]).toLocal())}${s["remote"] ? " · Remote" : ""}\n${m["practice"]} · ${m["title"]}',
      ),
      expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (s['currency'] != '')
          Text(formatAmount(s['currency'], s['amount_minor'])),
        if (s['action'] != '')
          Text('Next action · ${displayWords(s["action"])}'),
        SelectableText('Record · ${s["id"]}\nMandate · ${m["id"]}'),
        if (m['property_ref'] != null)
          SelectableText('Property · ${m["property_ref"]}'),
        if (m['project_ref'] != null)
          SelectableText('Project · ${m["project_ref"]}'),
      ],
    );
  }

  List<Widget> timeline() => [
    const Text('Up to 200 recent mandates and 300 events per selection.'),
    TextField(
      controller: property,
      enabled: !busy,
      decoration: const InputDecoration(labelText: 'Property reference'),
    ),
    TextField(
      controller: project,
      enabled: !busy,
      decoration: const InputDecoration(labelText: 'Project reference'),
    ),
    FilledButton(
      onPressed: busy ? null : filter,
      child: const Text('Apply references'),
    ),
    TextButton(
      onPressed: busy
          ? null
          : () {
              property.clear();
              project.clear();
              filter();
            },
      child: const Text('Clear'),
    ),
    if (history case final data?) ...[
      if (data.more)
        const Text(
          'Earlier events are omitted. Narrow the selection with a property or project reference.',
        ),
      if (data.works.isEmpty)
        const Text('No professional work found for this selection.'),
      for (final m in data.money)
        Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              spacing: 8,
              children: [
                Text(
                  'Professional charges · ${m["currency"]}',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                const Text(
                  'For mandates returned here. Disputes can overlap other amounts.',
                ),
                for (final pair in PracticeTimeline.amounts.entries)
                  Text(
                    '${pair.value} · ${formatAmount(m["currency"], m[pair.key])}',
                  ),
              ],
            ),
          ),
        ),
      Text(data.decisions),
      const Divider(),
    ],
  ];
  @override
  Widget build(BuildContext context) {
    final children = <Widget>[
      TextButton(
        onPressed: busy ? null : widget.back,
        child: const Text('Back to professionals'),
      ),
      Text(
        widget.history ? 'Work timeline' : 'Professional appointments',
        style: Theme.of(context).textTheme.headlineMedium,
      ),
      Text('${area.workspace.title} · Times are local to this device.'),
      const Divider(),
      if (busy) const LinearProgressIndicator(),
      if (notice != null)
        Semantics(liveRegion: true, child: SelectableText(notice!)),
      if (error != null)
        Semantics(
          liveRegion: true,
          child: Text(
            error!,
            style: TextStyle(color: Theme.of(context).colorScheme.error),
          ),
        ),
      if (widget.history)
        ...timeline()
      else if (selected != null)
        visit(selected!)
      else ...[
        OutlinedButton(
          onPressed: busy ? null : () => load(after: cursor),
          child: const Text('Refresh appointments'),
        ),
        if (page?.rows.isEmpty == true)
          const Text('No professional appointments on this page.'),
        for (final row in page?.rows ?? <PracticeVisit>[]) visit(row),
        if (cursor != null)
          TextButton(
            onPressed: busy ? null : () => load(),
            child: const Text('First page'),
          ),
        if (page?.next != null)
          OutlinedButton(
            onPressed: busy ? null : () => load(after: page!.next),
            child: const Text('Next page'),
          ),
      ],
    ];
    return ListView.builder(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      itemCount: children.length + (history?.steps.length ?? 0),
      itemBuilder: (_, index) => index < children.length
          ? children[index]
          : event(history!.steps[index - children.length]),
    );
  }
}
