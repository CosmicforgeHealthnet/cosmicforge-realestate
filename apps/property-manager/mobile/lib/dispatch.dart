part of 'main.dart';

class _Pages extends StatelessWidget {
  const _Pages(this.index, this.more, this.change);
  final int index;
  final bool more;
  final ValueChanged<int> change;
  @override
  Widget build(BuildContext context) => !more && index == 0
      ? const SizedBox.shrink()
      : Wrap(
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            IconButton(
              tooltip: 'Previous page',
              onPressed: index > 0 ? () => change(index - 1) : null,
              icon: const Icon(Icons.chevron_left),
            ),
            Text('Page ${index + 1}'),
            IconButton(
              tooltip: 'Next page',
              onPressed: more ? () => change(index + 1) : null,
              icon: const Icon(Icons.chevron_right),
            ),
          ],
        );
}

class TaskPages extends StatefulWidget {
  const TaskPages(this.sdk, this.firm, this.filter, this.open, {super.key});
  final ManagerClient sdk;
  final String? firm;
  final String filter;
  final ValueChanged<String> open;
  @override
  State<TaskPages> createState() => _TaskPagesState();
}

class _TaskPagesState extends State<TaskPages> {
  int page = 0;
  late final day = RegExp(
    r'^(CREATED|COMPLETED)@(\d{4}-\d{2}-\d{2})$',
  ).firstMatch(widget.filter);
  late String status = day != null
      ? 'activity'
      : widget.filter.startsWith('member:')
      ? 'assignee'
      : widget.filter;
  @override
  Widget build(BuildContext context) => Column(
    children: [
      DropdownButtonFormField<String>(
        decoration: const InputDecoration(labelText: 'Show tasks'),
        initialValue: status,
        isExpanded: true,
        items: [
          const DropdownMenuItem(value: '', child: Text('All visible tasks')),
          if (day != null)
            DropdownMenuItem(
              value: 'activity',
              child: Text('${title(day![1]!)} · ${day![2]} UTC'),
            ),
          if (widget.filter.startsWith('member:'))
            const DropdownMenuItem(
              value: 'assignee',
              child: Text('Open work for selected member'),
            ),
          for (final k in [
            'mine',
            'unassigned',
            'overdue',
            'PLANNED',
            'ASSIGNED',
            'IN_PROGRESS',
            'EVIDENCE_SUBMITTED',
            'REVIEW',
            'REWORK',
            'BLOCKED',
            'COMPLETED',
            'CANCELLED',
          ])
            DropdownMenuItem(value: k, child: Text(title(k))),
        ],
        onChanged: (v) => setState(() {
          status = v ?? '';
          page = 0;
        }),
      ),
      Load(
        key: ValueKey('$status.$page'),
        () => widget.sdk.p074(
          query: P074Query({
            'limit': 30,
            'offset': page * 30,
            'firm_id': ?widget.firm,
            if (status == 'overdue') 'overdue': 'only',
            if (status == 'mine') 'assigned': 'me',
            if (status == 'assignee' || status == 'unassigned') 'open': 'only',
            if (status == 'unassigned') 'assigned': 'unassigned',
            if (status == 'assignee') 'assignee_id': widget.filter.substring(7),
            if (status == 'activity') ...{
              'activity': day![1],
              'activity_day': day![2],
            },
            if (![
              '',
              'overdue',
              'mine',
              'unassigned',
              'assignee',
              'activity',
            ].contains(status))
              'state': status,
          }),
        ),
        (p) => Column(
          children: [
            records(
              p.items.map(
                (x) => ListTile(
                  title: Text(x.title),
                  subtitle: Text(
                    [
                      '${title(x.state)} · ${title(x.priority)}',
                      if (x.due_at != null) 'Due ${when(x.due_at!)}',
                    ].join('\n'),
                  ),
                  onTap: () => widget.open(x.id),
                ),
              ),
            ),
            _Pages(page, p.has_more, (v) => setState(() => page = v)),
          ],
        ),
      ),
    ],
  );
}

const _workKinds = {
  'INSPECTION': 'inspection.perform',
  'METER_READING': 'inspection.perform',
  'CLEANING_CHECK': 'inspection.perform',
  'SECURITY_CHECK': 'inspection.perform',
  'WASTE_CHECK': 'inspection.perform',
  'KEY_HANDOVER': 'inspection.perform',
  'VIEWING_OPENING': 'viewing.coordinate',
  'PROVIDER_ACCESS': 'maintenance.coordinate',
  'MAINTENANCE_FOLLOW_UP': 'maintenance.coordinate',
  'GENERAL': 'report.submit',
};

class PlanVisit extends StatefulWidget {
  const PlanVisit(
    this.sdk,
    this.x,
    this.actor,
    this.scope,
    this.done, {
    super.key,
  });
  final ManagerClient sdk;
  final P167ResultItemsItem x;
  final String actor;
  final FirmScope? scope;
  final VoidCallback done;
  @override
  State<PlanVisit> createState() => _PlanState();
}

class _PlanState extends State<PlanVisit> {
  String? kind, template;
  String priority = 'NORMAL', subject = '', note = '', zone = 'Africa/Lagos';
  DateTime? start, deadline;
  bool assign = true;
  Future<void> pick(bool due) async {
    final now = DateTime.now();
    final day = await showDatePicker(
      context: context,
      firstDate: DateUtils.dateOnly(now),
      lastDate: DateTime(now.year + 3),
      initialDate: now,
    );
    if (day == null || !mounted) return;
    final hour = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.now(),
    );
    if (hour == null || !mounted) return;
    final at = DateTime(day.year, day.month, day.day, hour.hour, hour.minute);
    setState(() {
      if (due) {
        deadline = at;
      } else {
        start = at;
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final x = widget.x,
        kinds = _workKinds.entries.where(
          (e) => widget.scope?.can(e.value) ?? true,
        );
    if (kinds.isEmpty) return const SizedBox.shrink();
    return ExpansionTile(
      title: const Text('Plan field work'),
      children: [
        TextField(
          decoration: const InputDecoration(labelText: 'Task title'),
          maxLength: 160,
          onChanged: (v) => subject = v.trim(),
        ),
        TextField(
          decoration: const InputDecoration(labelText: 'Instructions'),
          maxLength: 1000,
          maxLines: 3,
          onChanged: (v) => note = v.trim(),
        ),
        DropdownButtonFormField<String>(
          isExpanded: true,
          decoration: const InputDecoration(labelText: 'Work type'),
          items: [
            for (final k in kinds)
              DropdownMenuItem(value: k.key, child: Text(title(k.key))),
          ],
          onChanged: (v) => setState(() {
            kind = v;
            template = null;
          }),
        ),
        if (kind == 'INSPECTION')
          Load(() => widget.sdk.p114(), (list) {
            final templates = list.items.where(
              (t) => t.owner_id == (widget.scope?.id ?? widget.actor),
            );
            if (templates.isEmpty) {
              return const Text(
                'Create a checklist in Work before planning an inspection.',
              );
            }
            return DropdownButtonFormField<String>(
              isExpanded: true,
              decoration: const InputDecoration(labelText: 'Checklist'),
              items: [
                for (final t in templates)
                  DropdownMenuItem(
                    value: t.version_id,
                    child: Text('${t.name} · v${t.version_number}'),
                  ),
              ],
              onChanged: (v) => template = v,
            );
          }),
        DropdownButtonFormField<String>(
          initialValue: priority,
          decoration: const InputDecoration(labelText: 'Priority'),
          items: [
            for (final s in ['LOW', 'NORMAL', 'HIGH', 'URGENT'])
              DropdownMenuItem(value: s, child: Text(title(s))),
          ],
          onChanged: (v) => priority = v ?? 'NORMAL',
        ),
        if (widget.scope?.can('dispatch.assign') ?? false)
          CheckboxListTile(
            value: assign,
            title: const Text('Assign to me'),
            subtitle: const Text(
              'Leave unchecked to assign a colleague later.',
            ),
            onChanged: (v) => setState(() => assign = v == true),
          ),
        const Text(
          'Pick dates in your device time zone. The property time zone is recorded separately.',
        ),
        TextFormField(
          initialValue: zone,
          decoration: const InputDecoration(labelText: 'Property time zone'),
          onChanged: (v) => zone = v.trim(),
        ),
        for (final due in [false, true])
          OutlinedButton(
            onPressed: () => pick(due),
            child: Text(
              "${due ? 'Due' : 'Starts'} · ${(due ? deadline : start) == null ? 'Choose time' : DateFormat.yMMMd().add_jm().format((due ? deadline : start)!)}",
            ),
          ),
        NativeDecision('Create task', (key) async {
          if (kind == null ||
              subject.length < 3 ||
              zone.isEmpty ||
              kind == 'INSPECTION' && template == null ||
              start == null ||
              deadline == null ||
              !deadline!.isAfter(start!)) {
            throw const GatewayError(422, 'CHECK_TASK_DETAILS');
          }
          await widget.sdk.p075(
            key: key,
            body: P075Body({
              'mandate_source': x.mandate_source,
              'mandate_id': x.mandate_id,
              'title': subject,
              'description': note,
              'kind': kind,
              'priority': priority,
              'timezone': zone,
              'scheduled_start': start!.toUtc().toIso8601String(),
              'due_at': deadline!.toUtc().toIso8601String(),
              'template_version_id': ?template,
              if (assign) 'assignee_id': widget.actor,
            }),
          );
        }, widget.done),
      ],
    );
  }
}

bool canAssignNow(P095ResultItemsItem person, String? current, DateTime now) =>
    person.account_id != current &&
    person.state == 'ACTIVE' &&
    !DateTime.parse(person.effective_from).isAfter(now) &&
    (person.effective_to == null ||
        DateTime.parse(person.effective_to!).isAfter(now));

class FieldActions extends StatelessWidget {
  const FieldActions(
    this.sdk,
    this.t,
    this.actor,
    this.scope,
    this.done, {
    super.key,
  });
  final ManagerClient sdk;
  final P076Result t;
  final String actor;
  final FirmScope? scope;
  final VoidCallback done;
  @override
  Widget build(BuildContext context) {
    final path = {'task_id': t.id},
        version = {'version': t.version},
        mine = t.assignee_id == actor,
        dispatch = scope?.can('dispatch.assign') ?? (t.created_by == actor),
        review = scope?.can('report.submit') ?? true;
    Widget assign(String account, String name) => NativeDecision(
      name,
      (key) async {
        await sdk.p077(
          key: key,
          path: P077Path(path),
          body: P077Body({...version, 'assignee_id': account}),
        );
      },
      done,
      key: ValueKey(account),
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (t.blocked_reason != null) _fact('Blocked', t.blocked_reason),
        if (t.due_at != null) _fact('Due', when(t.due_at!)),
        for (final e in t.evidence ?? [])
          _fact(title(e.kind), when(e.captured_at)),
        if (!mine && t.inspection != null)
          for (final r in t.inspection!.responses)
            _fact(
              t.inspection!.items
                      .where((i) => i.key == r.item_key)
                      .firstOrNull
                      ?.label ??
                  r.item_key,
              [
                title(r.result),
                title(r.severity),
                r.value,
                r.note,
              ].whereType<String>().join(' · '),
            ),
        if (t.history?.isNotEmpty ?? false)
          ExpansionTile(
            title: const Text('Task history'),
            children: [
              for (final h in t.history!)
                _fact(
                  title(h.to_state),
                  [
                    when(h.created_at),
                    h.reason,
                  ].whereType<String>().join(' · '),
                ),
            ],
          ),
        if (dispatch &&
            ['PLANNED', 'ASSIGNED', 'REWORK', 'BLOCKED'].contains(t.state))
          if (scope == null) ...[
            if (t.assignee_id == null) assign(actor, 'Assign to me'),
          ] else
            ExpansionTile(
              title: const Text('Assign work'),
              children: [
                Load(
                  () => sdk.p095(path: P095Path({'firm_id': scope!.id})),
                  (people) => records(
                    people.items
                        .where(
                          (person) => canAssignNow(
                            person,
                            t.assignee_id,
                            DateTime.now(),
                          ),
                        )
                        .map(
                          (person) => assign(
                            person.account_id,
                            'Assign to ${person.display_name}',
                          ),
                        ),
                  ),
                ),
              ],
            ),
        if ((mine || dispatch) &&
            ['ASSIGNED', 'REWORK', 'IN_PROGRESS', 'PLANNED'].contains(t.state))
          _Reason(
            'Block task',
            (reason, key) => sdk.p078(
              key: key,
              path: P078Path(path),
              body: P078Body({...version, 'reason': reason}),
            ),
            done,
          ),
        if ((mine || dispatch) && t.assignee_id != null && t.state == 'BLOCKED')
          NativeDecision('Unblock task', (key) async {
            await sdk.p088(
              key: key,
              path: P088Path(path),
              body: P088Body(version),
            );
          }, done),
        if (dispatch && !['COMPLETED', 'CANCELLED'].contains(t.state))
          _Reason(
            'Cancel task',
            (reason, key) => sdk.p079(
              key: key,
              path: P079Path(path),
              body: P079Body({...version, 'reason': reason}),
            ),
            done,
          ),
        if (!mine && review && t.state == 'EVIDENCE_SUBMITTED')
          NativeDecision('Start review', (key) async {
            await sdk.p085(
              key: key,
              path: P085Path(path),
              body: P085Body(version),
            );
          }, done),
        if (!mine && review && t.state == 'REVIEW' && t.reviewer_id == actor)
          _CommandForm(
            'Record task review',
            const ['note'],
            const {
              'decision': ['COMPLETE', 'REWORK'],
            },
            (v, key) async {
              await sdk.p084(
                key: key,
                path: P084Path(path),
                body: P084Body({...version, ...v}),
              );
            },
            done,
          ),
      ],
    );
  }
}
