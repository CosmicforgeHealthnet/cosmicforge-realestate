part of 'main.dart';

typedef _Selection = Map<String, String>;
Widget _choose(
  String label,
  _Selection options,
  ValueChanged<String> choose, {
  String? selected,
  bool optional = false,
}) => DropdownButtonFormField<String>(
  isExpanded: true,
  initialValue: options.containsKey(selected) ? selected : null,
  decoration: InputDecoration(labelText: label),
  items: [
    if (optional) const DropdownMenuItem(value: '', child: Text('None')),
    for (final o in options.entries)
      DropdownMenuItem(value: o.key, child: Text(o.value)),
  ],
  onChanged: (v) => choose(v ?? ''),
);

Widget _permissions(
  List<String> available,
  Set<String> chosen,
  VoidCallback update,
) => Column(
  children: [
    if (available.isEmpty)
      const Text('No permissions available for this assignment.'),
    for (final c in available)
      CheckboxListTile(
        value: chosen.contains(c),
        title: Text(title(c)),
        onChanged: (v) {
          if (v == true) {
            chosen.add(c);
          } else {
            chosen.remove(c);
          }
          update();
        },
      ),
  ],
);

List<String> grantOptions(List<String> role, List<String> actor, String mode) {
  const allowed = [
    'inspection.perform',
    'viewing.coordinate',
    'report.submit',
    'dispatch.assign',
    'listing.manage',
    'maintenance.coordinate',
    'tenancy.coordinate',
    'shortlet.operate',
  ];
  return allowed
      .where(
        (c) =>
            role.contains(c) &&
            actor.contains(c) &&
            (mode != 'INSPECTION_ONLY' ||
                ['inspection.perform', 'report.submit'].contains(c)) &&
            (mode != 'VIEWING_ONLY' ||
                ['viewing.coordinate', 'report.submit'].contains(c)),
      )
      .toList();
}

bool validGrantTerm(String mode, DateTime? end, DateTime now, String reason) {
  if (end != null && !end.isAfter(now)) return false;
  if (mode == 'TEMPORARY') {
    return end != null && !end.isAfter(now.add(const Duration(days: 90)));
  }
  if (mode == 'EMERGENCY') {
    return reason.trim().length >= 3 &&
        end != null &&
        !end.isAfter(now.add(const Duration(hours: 72)));
  }
  return true;
}

class _LocalTime extends StatelessWidget {
  const _LocalTime(this.label, this.value, this.change, {this.past = false});
  final bool past;
  final String label;
  final DateTime? value;
  final ValueChanged<DateTime?> change;
  @override
  Widget build(BuildContext context) => ListTile(
    title: Text(label),
    subtitle: Text(
      value == null
          ? 'Choose local time'
          : DateFormat.yMMMd().add_jm().format(value!),
    ),
    trailing: value == null
        ? const Icon(Icons.calendar_today)
        : IconButton(
            tooltip: 'Clear $label',
            onPressed: () => change(null),
            icon: const Icon(Icons.clear),
          ),
    onTap: () async {
      final now = DateTime.now();
      final day = await showDatePicker(
        context: context,
        initialDate: value ?? now,
        firstDate: past ? DateTime(1900) : DateUtils.dateOnly(now),
        lastDate: past ? now : DateTime(now.year + 5),
      );
      if (day == null || !context.mounted) return;
      final time = await showTimePicker(
        context: context,
        initialTime: TimeOfDay.fromDateTime(value ?? now),
      );
      if (time != null) {
        change(DateTime(day.year, day.month, day.day, time.hour, time.minute));
      }
    },
  );
}

class FirmSettings extends StatefulWidget {
  const FirmSettings(this.sdk, this.scope, this.firm, this.done, {super.key});
  final ManagerClient sdk;
  final FirmScope scope;
  final P091Result firm;
  final VoidCallback done;
  @override
  State<FirmSettings> createState() => _FirmSettingsState();
}

class _FirmSettingsState extends State<FirmSettings> {
  String branch = '', name = '', code = '', limit = '', currency = '';
  final chosen = <String>{};
  @override
  Widget build(BuildContext context) {
    final f = widget.firm,
        s = widget.scope,
        sdk = widget.sdk,
        path = {'firm_id': s.id},
        done = widget.done;
    return Column(
      children: [
        if (s.can('firm.manage')) ...[
          _CommandForm(
            'Update trading name',
            const ['trading_name'],
            const {},
            (v, key) async {
              await sdk.p092(
                path: P092Path(path),
                key: key,
                body: P092Body({...v, 'version': f.version}),
              );
            },
            done,
          ),
          _CommandForm(
            'Create branch',
            const ['name', 'region_code', 'city'],
            const {},
            (v, key) async {
              await sdk.p094(
                path: P094Path(path),
                key: key,
                body: P094Body({
                  ...v,
                  'region_code': v['region_code'].toUpperCase(),
                }),
              );
            },
            done,
          ),
          ExpansionTile(
            title: const Text('Add a team'),
            children: [
              Load(
                () => sdk.p093(path: P093Path(path)),
                (b) => _choose(
                  'Branch',
                  {
                    for (final x in b.items.where((x) => x.active))
                      x.id: x.name,
                  },
                  (v) => branch = v,
                  optional: true,
                ),
              ),
              _CommandForm('Create team', const ['name'], const {}, (
                v,
                key,
              ) async {
                await sdk.p106(
                  path: P106Path(path),
                  key: key,
                  body: P106Body({
                    ...v,
                    if (branch.isNotEmpty) 'branch_id': branch,
                  }),
                );
              }, done),
            ],
          ),
        ],
        if (s.can('roles.manage'))
          ExpansionTile(
            title: const Text('Define a role'),
            children: [
              TextField(
                decoration: const InputDecoration(labelText: 'Role name'),
                maxLength: 120,
                onChanged: (v) => name = v.trim(),
              ),
              TextField(
                decoration: const InputDecoration(labelText: 'Role code'),
                maxLength: 64,
                onChanged: (v) => code = v.trim().toUpperCase(),
              ),
              _permissions(
                s.role.capabilities ?? [],
                chosen,
                () => setState(() {}),
              ),
              TextField(
                decoration: const InputDecoration(
                  labelText: 'Optional approval limit',
                ),
                keyboardType: const TextInputType.numberWithOptions(
                  decimal: true,
                ),
                onChanged: (v) => limit = v.trim(),
              ),
              TextField(
                decoration: const InputDecoration(
                  labelText: 'Currency for limit',
                ),
                maxLength: 3,
                onChanged: (v) => currency = v.trim().toUpperCase(),
              ),
              NativeDecision('Create role', (key) async {
                if (name.length < 2 ||
                    chosen.isEmpty ||
                    !RegExp(r'^[A-Z][A-Z0-9_]{1,63}$').hasMatch(code) ||
                    limit.isEmpty != currency.isEmpty ||
                    limit.isNotEmpty &&
                        !RegExp(r'^[A-Z]{3}$').hasMatch(currency)) {
                  throw const GatewayError(422, 'INVALID_ROLE');
                }
                await sdk.p099(
                  path: P099Path(path),
                  key: key,
                  body: P099Body({
                    'key': code,
                    'name': name,
                    'capabilities': chosen.toList(),
                    if (limit.isNotEmpty) ...{
                      'currency': currency,
                      'approval_limit_minor': limit == '0'
                          ? 0
                          : inputMinor(limit, currency),
                    },
                  }),
                );
              }, done),
            ],
          ),
      ],
    );
  }
}

class StaffDetail extends StatefulWidget {
  const StaffDetail(
    this.sdk,
    this.scope,
    this.member,
    this.people,
    this.actor,
    this.done, {
    super.key,
  });
  final ManagerClient sdk;
  final FirmScope scope;
  final P095ResultItemsItem member;
  final List<P095ResultItemsItem> people;
  final String actor;
  final VoidCallback done;
  @override
  State<StaffDetail> createState() => _StaffState();
}

class _StaffState extends State<StaffDetail> {
  bool open = false;
  String role = '',
      branch = '',
      team = '',
      next = '',
      reason = '',
      shift = 'REGULAR',
      type = 'PRIMARY',
      explain = '';
  DateTime? end, from, to, until;
  P167ResultItemsItem? mandate;
  int page = 0;
  final chosen = <String>{};
  Widget grant(P098ResultItemsItem r) {
    final s = widget.scope;
    final caps = grantOptions(
      r.capabilities ?? [],
      s.role.capabilities ?? [],
      type,
    );
    return ExpansionTile(
      title: const Text('Grant property access'),
      children: [
        Load(
          key: ValueKey(page),
          () => widget.sdk.p167(
            query: P167Query({
              'firm_id': s.id,
              'offset': page * 20,
              'limit': 20,
            }),
          ),
          (list) => Column(
            children: [
              for (final x in list.items.where(
                (x) => x.firm_id == s.id && x.freshness == 'FRESH',
              ))
                ListTile(
                  leading: Icon(
                    mandate?.mandate_id == x.mandate_id &&
                            mandate?.mandate_source == x.mandate_source
                        ? Icons.check_circle
                        : Icons.circle_outlined,
                  ),
                  title: Text(title(x.mandate_source)),
                  subtitle: Text(x.property_id),
                  onTap: () => setState(() => mandate = x),
                ),
              _Pages(
                page,
                list.has_more,
                (v) => setState(() {
                  page = v;
                  mandate = null;
                }),
              ),
            ],
          ),
        ),
        _choose(
          'Assignment type',
          {
            for (final k in [
              'PRIMARY',
              'BACKUP',
              'TEMPORARY',
              'INSPECTION_ONLY',
              'VIEWING_ONLY',
              'EMERGENCY',
            ])
              k: title(k),
          },
          (v) => setState(() {
            type = v;
            chosen.clear();
          }),
          selected: type,
        ),
        _permissions(caps, chosen, () => setState(() {})),
        if (type == 'EMERGENCY')
          const Text('Include a reason and end access within 72 hours.'),
        if (type == 'TEMPORARY') const Text('Set an end time within 90 days.'),
        _LocalTime('Grant ends', until, (v) => setState(() => until = v)),
        TextField(
          decoration: const InputDecoration(labelText: 'Reason for access'),
          maxLength: 500,
          onChanged: (v) => explain = v.trim(),
        ),
        NativeDecision('Grant selected access', (key) async {
          final x = mandate;
          if (x == null ||
              chosen.isEmpty ||
              !chosen.every(caps.contains) ||
              !validGrantTerm(type, until, DateTime.now(), explain)) {
            throw const GatewayError(422, 'CHECK_ACCESS');
          }
          await widget.sdk.p101(
            key: key,
            path: P101Path({'firm_id': s.id}),
            body: P101Body({
              'membership_id': widget.member.id,
              'mandate_id': x.mandate_id,
              'mandate_source': x.mandate_source,
              'capabilities': chosen.toList(),
              'assignment_type': type,
              'effective_to': ?until?.toUtc().toIso8601String(),
              if (explain.isNotEmpty) 'reason': explain,
            }),
          );
        }, widget.done),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final s = widget.scope,
        sdk = widget.sdk,
        m = widget.member,
        done = widget.done,
        path = {'firm_id': s.id},
        memberPath = {...path, 'member_id': m.id};
    final myself = m.account_id == widget.actor;
    final active = canAssignNow(m, null, DateTime.now());
    return ExpansionTile(
      maintainState: true,
      onExpansionChanged: (v) {
        if (v) setState(() => open = true);
      },
      title: Text(m.display_name),
      subtitle: Text('${title(m.role_key)} · ${title(m.state)}'),
      children: [
        if (open) ...[
          _fact('Membership from', when(m.effective_from)),
          if (m.effective_to != null)
            _fact('Membership ends', when(m.effective_to!)),
          if (active && s.can('shifts.manage'))
            ExpansionTile(
              title: const Text('Schedule shift'),
              children: [
                _choose(
                  'Shift type',
                  {
                    for (final k in [
                      'REGULAR',
                      'ON_CALL',
                      'EMERGENCY',
                      'BACKUP',
                    ])
                      k: title(k),
                  },
                  (v) => shift = v,
                  selected: shift,
                ),
                _LocalTime(
                  'Shift starts',
                  from,
                  (v) => setState(() => from = v),
                ),
                _LocalTime('Shift ends', to, (v) => setState(() => to = v)),
                NativeDecision('Add shift', (key) async {
                  if (from == null ||
                      to == null ||
                      !to!.isAfter(from!) ||
                      to!.difference(from!) > const Duration(days: 1)) {
                    throw const GatewayError(422, 'INVALID_SHIFT');
                  }
                  await sdk.p256(
                    key: key,
                    body: P256Body({
                      ...path,
                      'membership_id': m.id,
                      'starts_at': from!.toUtc().toIso8601String(),
                      'ends_at': to!.toUtc().toIso8601String(),
                      'kind': shift,
                    }),
                  );
                }, done),
              ],
            ),
          if (s.can('staff.manage')) ...[
            Load(
              () => sdk.p100(path: P100Path(path)),
              (list) => Column(
                children: [
                  for (final g in list.items.where(
                    (g) => g.membership_id == m.id,
                  ))
                    ExpansionTile(
                      title: Text(
                        '${title(g.assignment_type)} · ${title(g.state)}',
                      ),
                      subtitle: Text(
                        '${title(g.mandate_source)} · ${g.mandate_id}',
                      ),
                      children: [
                        for (final c in g.capabilities ?? []) Text(title(c)),
                        for (final warning in g.warnings ?? []) Text(warning),
                        if (g.effective_to != null)
                          _fact('Until', when(g.effective_to!)),
                        if (g.state == 'ACTIVE')
                          NativeDecision(
                            'Revoke access',
                            (key) async {
                              await sdk.p248(
                                key: key,
                                path: P248Path({'grant_id': g.id}),
                              );
                            },
                            done,
                            key: ValueKey(g.id),
                          ),
                      ],
                    ),
                ],
              ),
            ),
            if (active && !myself) ...[
              Load(() => sdk.p098(path: P098Path(path)), (roles) {
                final current = roles.items
                    .where((r) => r.id == m.role_id)
                    .firstOrNull;
                return Column(
                  children: [
                    if (current != null && !current.all_mandates)
                      grant(current),
                    ExpansionTile(
                      title: const Text('Edit membership'),
                      children: [
                        _choose(
                          'New role',
                          {
                            for (final r in roles.items.where(
                              (r) => r.capabilities?.every(s.can) ?? false,
                            ))
                              r.id: r.name,
                          },
                          (v) => role = v,
                          optional: true,
                        ),
                        Load(
                          () => sdk.p093(path: P093Path(path)),
                          (b) => _choose(
                            'New branch',
                            {
                              for (final x in b.items.where((x) => x.active))
                                x.id: x.name,
                            },
                            (v) => branch = v,
                            optional: true,
                          ),
                        ),
                        Load(
                          () => sdk.p105(path: P105Path(path)),
                          (b) => _choose(
                            'New team',
                            {
                              for (final x in b.items.where((x) => x.active))
                                x.id: x.name,
                            },
                            (v) => team = v,
                            optional: true,
                          ),
                        ),
                        _LocalTime(
                          'Membership ends',
                          end,
                          (v) => setState(() => end = v),
                        ),
                        NativeDecision('Update membership', (key) async {
                          if (role.isEmpty &&
                              branch.isEmpty &&
                              team.isEmpty &&
                              end == null) {
                            throw const GatewayError(422, 'NO_CHANGE');
                          }
                          await sdk.p096(
                            key: key,
                            path: P096Path(memberPath),
                            body: P096Body({
                              'version': m.version,
                              if (role.isNotEmpty) 'role_id': role,
                              if (branch.isNotEmpty) 'branch_id': branch,
                              if (team.isNotEmpty) 'team_id': team,
                              'effective_to': ?end?.toUtc().toIso8601String(),
                            }),
                          );
                        }, done),
                      ],
                    ),
                  ],
                );
              }),
              ExpansionTile(
                title: const Text('Remove colleague'),
                children: [
                  _choose(
                    'Successor for open work',
                    {
                      for (final p in widget.people.where(
                        (p) => canAssignNow(p, m.account_id, DateTime.now()),
                      ))
                        p.id: p.display_name,
                    },
                    (v) => next = v,
                    optional: true,
                  ),
                  TextField(
                    decoration: const InputDecoration(
                      labelText: 'Reason for removal',
                    ),
                    maxLength: 500,
                    onChanged: (v) => reason = v.trim(),
                  ),
                  NativeDecision('Revoke membership', (key) async {
                    if (reason.length < 3) {
                      throw const GatewayError(422, 'MISSING_REASON');
                    }
                    final r = await sdk.p097(
                      path: P097Path(memberPath),
                      key: key,
                      body: P097Body({
                        'reason': reason,
                        if (next.isNotEmpty) 'successor_member_id': next,
                      }),
                    );
                    if (!context.mounted) return;
                    final c = r.continuity;
                    ScaffoldMessenger.of(context).showSnackBar(
                      SnackBar(
                        content: Text(
                          '${c.tasks_reassigned} tasks transferred, ${c.tasks_released} released, ${c.keys_awaiting_return?.length ?? 0} keys awaiting return.',
                        ),
                      ),
                    );
                  }, done),
                ],
              ),
            ],
          ],
        ],
      ],
    );
  }
}
