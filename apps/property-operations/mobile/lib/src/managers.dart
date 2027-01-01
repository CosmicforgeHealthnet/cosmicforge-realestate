part of 'owner_operations.dart';

class ManagerPanel extends StatefulWidget {
  const ManagerPanel({
    super.key,
    required this.api,
    required this.session,
    required this.workspace,

    this.guide,
    required this.picking,
  });
  final WorkspaceGuide? guide;
  final SessionController session;
  final Gateway api;
  final Workspace workspace;

  final ValueChanged<bool> picking;
  @override
  State<ManagerPanel> createState() => _ManagerState();
}

class _ManagerState extends State<ManagerPanel> implements GuideOwner {
  @override
  late final TaskGuide tour = TaskGuide(widget.guide, manager: true);
  bool busy = false, loaded = false, checked = false, proof = false;
  final fields = <String, TextEditingController>{};

  String? error, note, last, key;

  Gateway get api => widget.api;
  bool get active =>
      mounted &&
      widget.session.signedIn &&
      widget.session.current == widget.workspace;
  bool get disabled => busy;
  @override
  void dispose() {
    tour.dispose();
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
        oversight = null;
        finding = false;
        selected = record = null;
        sites = [];
        rows = [];
        loaded = false;
      }
      error = e is Problem
          ? e.message
          : 'Check the management details and retry.';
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
  String screen = 'assignments',
      domain = managerDomains.first,
      role = 'INSPECTION_ONLY',
      fee = managerFees.first,
      rule = managerRules.first,
      schedule = 'MONTHLY',
      reason = 'OWNER_REQUEST';
  List<OwnerRecord> sites = [];
  OwnerRecord? site;
  List<String> pages = [];
  String? next;
  List<InboxRow> rows = [];
  InboxRow? selected, record;
  ManagerOperation? task;
  final grants = <String>{};
  DateTime? start, end;
  static const labels = {
    ManagerOperation.propose: 'New proposal',
    ManagerOperation.withdraw: 'Withdraw proposal',
    ManagerOperation.assign: 'Create assignment',
    ManagerOperation.edit: 'Change authority',
    ManagerOperation.revoke: 'Revoke assignment',
    ManagerOperation.suspend: 'Suspend access',
    ManagerOperation.resume: 'Resume access',
    ManagerOperation.approve: 'Approve action',
    ManagerOperation.reject: 'Reject action',
  };
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load('assignments');
    });
  }

  void reset() {
    for (final c in fields.values) {
      c.clear();
    }
    grants.clear();
    selected = null;
    task = null;
    start = end = null;
    proof = checked = false;
    note = error = null;
    role = 'INSPECTION_ONLY';
    domain = managerDomains.first;
    fee = managerFees.first;
    rule = managerRules.first;
    schedule = 'MONTHLY';
    reason = 'OWNER_REQUEST';
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  void begin(ManagerOperation op, [InboxRow? row]) {
    setState(() {
      reset();
      task = op;
      selected = row;
      input('days').text = '14';
      final p = op == ManagerOperation.edit ? row!['permissions'] : null;
      if (op == ManagerOperation.assign || p != null) {
        grants.addAll(
          List<String>.from(
            p == null ? row!['capabilities'] : p['capabilities'],
          ),
        );
        input('currency').text =
            p?['currency'] ?? row!['fee_currency'] ?? 'NGN';
        input('job').text = (p?['spend_limit_minor'] ?? 0).toString();
        input('emergency').text = (p?['emergency_limit_minor'] ?? 0).toString();
        input('period').text = p?['period_limit_minor']?.toString() ?? '';
        rule = p?['emergency_rule'] ?? managerRules.first;
        schedule = row!['report_schedule'] ?? 'MONTHLY';
      } else {
        input('currency').text = 'NGN';
      }
    });
  }

  Future<void> load(
    String view, {
    List<String> path = const [],
    String? id,
  }) async {
    if (!active || disabled) return;
    final assignment = id ?? record?['id'];
    setState(() {
      reset();
      screen = view;
      loaded = false;
      rows = [];
      sites = [];
      pages = path;
      next = null;
      if (view == 'assignments' || view == 'properties') {
        site = null;
        record = null;
      }
      if (view == 'record') record = null;
    });
    final w = widget.workspace;
    switch (view) {
      case 'assignments':
      case 'activity':
        final result = await request(
          (s) => api.managerPage(
            s,
            w,
            assignment: view == 'activity' ? assignment : null,
            cursor: path.lastOrNull,
          ),
        );
        if (active && result != null) {
          setState(() {
            rows = result.items;
            next = result.next;
            loaded = true;
          });
        }
      case 'properties':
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
      case 'record':
        if (assignment == null) {
          await load('assignments');
          return;
        }
        final result = await request(
          (s) => api.managerAssignment(s, w, assignment),
        );
        if (active && result != null) {
          setState(() {
            record = result;
            loaded = true;
          });
        }
      default:
        final result = await request(
          (s) => api.managerRecords(
            s,
            w,
            site!.id,
            approvals: view == 'approvals',
          ),
        );
        if (active && result != null) {
          setState(() {
            rows = result;
            loaded = true;
          });
        }
    }
  }

  Future<void> pickDate(bool first) async {
    final now = DateTime.now();
    final d = await showDatePicker(
      context: context,
      firstDate: now,
      lastDate: DateTime(now.year + 10),
    );
    if (!mounted || !active || d == null) return;
    final time = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.now(),
    );
    if (!active || time == null) return;
    final date = DateTime(d.year, d.month, d.day, time.hour, time.minute);
    setState(() {
      if (first) {
        start = date;
      } else {
        end = date;
      }
    });
  }

  void warn(String text) => setState(() => error = text);
  Future<void> submit() async {
    final action = task, row = selected;
    if (action == null || !checked || proof || disabled) return;
    final data = <String, dynamic>{};
    int? number(String k) => int.tryParse(value(k));
    if ([
      ManagerOperation.propose,
      ManagerOperation.assign,
      ManagerOperation.edit,
    ].contains(action)) {
      if (grants.isEmpty) {
        warn('Select at least one responsibility.');
        return;
      }
      data['capabilities'] = grants.toList();
    }
    switch (action) {
      case ManagerOperation.propose:
        data.addAll({
          'property_id': site!.id,
          'manager_domain': domain,
          'manager_ref_id': value('ref'),
          'manager_display_name': value('name'),
          'role_type': role,
          'fee_type': fee,
          'expires_in_days': number('days'),
          if (value('message').isNotEmpty) 'message': value('message'),
          if (fee == 'PERCENT_OF_RENT') 'fee_bps': number('bps'),
          if (fee == 'FIXED_MONTHLY' || fee == 'PER_TASK') ...{
            'fee_amount_minor': number('amount'),
            'fee_currency': value('currency').toUpperCase(),
          },
        });
      case ManagerOperation.assign:
      case ManagerOperation.edit:
        if (action == ManagerOperation.assign) {
          if (start == null || end == null || !end!.isAfter(start!)) {
            warn('Choose a start and a later end.');
            return;
          }
          data.addAll({
            'starts_at': start!.toUtc().toIso8601String(),
            'currency': value('currency').toUpperCase(),
          });
        } else if (row!['permissions']['period_limit_minor'] != null &&
            value('period').isEmpty) {
          warn('Keep or revise the existing monthly limit.');
          return;
        }
        if (number('job') == null ||
            number('emergency') == null ||
            number('emergency')! > number('job')!) {
          warn(
            'Enter both limits. Emergency authority cannot exceed the per-job limit.',
          );
          return;
        }
        data.addAll({
          'spend_limit_minor': number('job'),
          'emergency_limit_minor': number('emergency'),
          if (value('period').isNotEmpty)
            'period_limit_minor': number('period'),
          'report_schedule': schedule,
          'emergency_rule': rule,
          if (end != null) 'ends_at': end!.toUtc().toIso8601String(),
        });
      case ManagerOperation.withdraw:
        break;
      default:
        if ([
          ManagerOperation.resume,
          ManagerOperation.suspend,
          ManagerOperation.revoke,
        ].contains(action)) {
          data['reason_code'] = reason;
        }
        if (value('note').isNotEmpty) {
          data['note'] = value('note');
        }
    }
    final digest = jsonEncode([action.name, row?['id'], row?['version'], data]);
    if (last != digest) {
      last = digest;
      key = api.newIntent();
    }
    final result = await request(
      (s) => api.manageAssignment(
        s,
        widget.workspace,
        action,
        data,
        key!,
        row: row,
      ),
    );
    if (!active || result == null) return;
    last = key = null;
    if (result.containsKey('permissions')) {
      await load('record', id: result['id']);
    } else {
      await load(screen);
    }
    if (active) {
      setState(
        () => note =
            'Recorded · ${displayWords(result["state"] ?? result["status"])}',
      );
    }
  }

  Widget field(String name, String label, int max, {bool number = false}) =>
      TextField(
        controller: input(name),
        enabled: !disabled,
        maxLength: max,
        keyboardType: number ? TextInputType.number : TextInputType.text,
        decoration: InputDecoration(labelText: label),
      );
  String date(String text) =>
      DateTime.parse(text).toLocal().toString().split('.').first;
  String feeText(InboxRow r) =>
      displayWords(r['fee_type']) +
      (r['fee_bps'] != null
          ? ' ${(r["fee_bps"] / 100).toStringAsFixed(2)}%'
          : r['fee_amount_minor'] != null
          ? ' · ${formatAmount(r["fee_currency"], r["fee_amount_minor"])}'
          : '');
  Widget limit(InboxRow p) {
    String amount(String k) => formatAmount(p['currency'], p[k]);
    return Text(
      'Permission version ${p["version_no"]} · ${date(p["created_at"])}\nPer job · ${amount("spend_limit_minor")}\nEmergency · ${amount("emergency_limit_minor")} · ${displayWords(p["emergency_rule"])}\nMonthly cap · ${p["period_limit_minor"] == null ? "No additional monthly limit" : amount("period_limit_minor")}\n${p["capabilities"].join(" · ")}',
    );
  }

  Widget title(String text) =>
      Text(text, style: Theme.of(context).textTheme.titleLarge);
  List<Widget> decision(InboxRow r) => [
    title('${displayWords(r["action"])} · ${displayWords(r["state"])}'),
    Text(r['summary']),
    if (r['amount_minor'] != null)
      Text(formatAmount(r['currency'], r['amount_minor'])),
    Text(
      'Assignment · ${r["assignment_id"]}\nManager · ${r["manager_ref_id"]}\nExpires ${date(r["expires_at"])}',
    ),
    for (final e in (r['payload'] as Map).entries)
      Text('${displayWords(e.key)} · ${jsonEncode(e.value)}'),
    SelectableText('Action digest · ${r["digest"]}'),
  ];
  List<Widget> detail(InboxRow r) {
    final allowed = r['allowed_next_statuses'] as List;
    return [
      title('${r["manager_display_name"]} · ${displayWords(r["status"])}'),
      SelectableText(
        '${displayWords(r["role_type"])} · ${r["manager_domain"]}\nManager · ${r["manager_ref_id"]}\nAssignment · ${r["id"]}\nProperty · ${r["property_id"]}',
      ),
      Text(
        '${date(r["starts_at"])} – ${date(r["ends_at"])} · ${displayWords(r["report_schedule"])} reporting',
      ),
      if (r['status'] == 'PROPOSED')
        const Text(
          'Waiting for the manager to respond. Delegated access is inactive.',
        ),
      if (r['revoke_reason'] != null)
        Text('Revocation · ${displayWords(r["revoke_reason"])}'),
      limit(r['permissions']),
      ExpansionTile(
        title: const Text('Permission history'),
        children: [for (final v in r['permission_history']) limit(v)],
      ),
      if (!['PROPOSED', 'DECLINED'].contains(r['status']) &&
          r['manager_domain'] == 'property-manager')
        button(
          'Rate or report manager',
          () => setState(() => oversight = 'feedback'),
        ),
      button('Assignment activity', () => load('activity')),
      if (allowed.isNotEmpty)
        button('Change authority', () => begin(ManagerOperation.edit, r)),
      if (allowed.contains('SUSPENDED'))
        button('Suspend access', () => begin(ManagerOperation.suspend, r)),
      if (r['status'] == 'SUSPENDED' && allowed.contains('ACTIVE'))
        button('Resume access', () => begin(ManagerOperation.resume, r)),
      if (allowed.contains(
        r['status'] == 'PROPOSED' ? 'TERMINATED' : 'REVOKED',
      ))
        button('Revoke assignment', () => begin(ManagerOperation.revoke, r)),
    ];
  }

  List<Widget> overview() => [
    Wrap(
      spacing: 8,
      children: [
        GuideSpot(
          'pm-find',
          button(
            'Find a manager',
            () => setState(() {
              reset();
              finding = true;
            }),
          ),
        ),
        button('Assignments', () => load('assignments')),
        GuideSpot(
          'pm-sites',
          button('Choose property', () => load('properties')),
        ),
      ],
    ),
    if (screen == 'assignments')
      const Text(
        'Choose a property to propose a mandate or review a manager’s requests.',
      ),
    if (site != null && (screen == 'proposals' || screen == 'approvals')) ...[
      title(site!.title),
      SelectableText(site!.id),
      Wrap(
        spacing: 8,
        children: [
          button('Proposals', () => load('proposals')),
          button('Manager approvals', () => load('approvals')),
          GuideSpot(
            'pm-reports',
            button(
              'Manager reports',
              () => setState(() => oversight = 'reports'),
            ),
          ),
        ],
      ),
    ],
    if (loaded) ...[
      if (screen == 'proposals')
        FilledButton(
          onPressed: disabled ? null : () => begin(ManagerOperation.propose),
          child: const Text('New proposal'),
        ),
      if (screen == 'activity')
        button('Assignment details', () => load('record')),
      if (screen == 'record')
        ...detail(record!)
      else if (sites.isEmpty && rows.isEmpty)
        const Text('No records to display.'),
      for (final s in sites)
        guideFirst(
          s == sites.first,
          'pm-site',
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(s.title),
            subtitle: Text(s.id),
            trailing: const Icon(Icons.chevron_right),
            onTap: disabled
                ? null
                : () {
                    site = s;
                    load('proposals');
                  },
          ),
        ),
      for (final r in rows) ...[
        if (screen == 'assignments')
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(
              '${r["manager_display_name"]} · ${displayWords(r["status"])}',
            ),
            subtitle: Text(
              '${displayWords(r["role_type"])} · ${date(r["ends_at"])}\nProperty · ${r["property_id"]}',
            ),
            trailing: const Icon(Icons.chevron_right),
            onTap: disabled ? null : () => load('record', id: r['id']),
          ),
        if (screen == 'activity')
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(displayWords(r['activity_type'])),
            subtitle: Text(
              '${date(r["occurred_at"])} · ${r["ref_service"]}\n${r["summary"]}',
            ),
          ),
        if (screen == 'proposals') ...[
          title('${r["manager_display_name"]} · ${displayWords(r["status"])}'),
          Text(
            '${displayWords(r["role_type"])} · ${r["manager_ref_id"]}\n${feeText(r)}\n${r["capabilities"].join(" · ")}\nExpires ${date(r["expires_at"])}',
          ),
          if (r['message'] != null) Text(r['message']),
          if (r['status'] == 'SUBMITTED') ...[
            button(
              'Create assignment',
              () => begin(ManagerOperation.assign, r),
            ),
            button(
              'Withdraw proposal',
              () => begin(ManagerOperation.withdraw, r),
            ),
          ],
        ],
        if (screen == 'approvals') ...[
          ...decision(r),
          if (r['state'] == 'PENDING') ...[
            button('Approve action', () => begin(ManagerOperation.approve, r)),
            button('Reject action', () => begin(ManagerOperation.reject, r)),
          ],
        ],
        const Divider(),
      ],
      if (pages.isNotEmpty)
        button(
          'Previous page',
          () => load(screen, path: pages.sublist(0, pages.length - 1)),
        ),
      if (next != null)
        button('Next page', () => load(screen, path: [...pages, next!])),
    ] else if (!busy)
      button('Reload', () => load(screen)),
  ];
  List<Widget> form(ManagerOperation op) {
    final offer = op == ManagerOperation.propose,
        assign = op == ManagerOperation.assign,
        edit = op == ManagerOperation.edit;
    final review =
        op == ManagerOperation.approve || op == ManagerOperation.reject;
    final subject = selected;
    return [
      title(labels[op]!),
      if (site != null && screen != 'record')
        Text('${site!.title} · ${site!.id}'),
      if (subject != null && !review) ...[
        Text(
          '${subject["manager_display_name"]} · ${subject["manager_ref_id"]}\nProperty · ${subject["property_id"]}\nReference · ${subject["id"]}',
        ),
        if (subject['permissions'] != null)
          limit(subject['permissions'])
        else
          Text(feeText(subject)),
      ],
      if (offer) ...[
        const Text(
          'Use the exact manager or organisation reference supplied by the recipient.',
        ),
        menu('Recipient type', managerDomains, domain, (v) => domain = v),
        field('ref', 'Recipient reference', 36),
        field('name', 'Manager name', 160),
        menu('Management role', managerRoles.keys.toList(), role, (v) {
          role = v;
          grants.clear();
        }),
        menu('Fee terms', managerFees, fee, (v) => fee = v),
        if (fee == 'PERCENT_OF_RENT')
          field(
            'bps',
            'Rent share in basis points (100 equals 1%)',
            5,
            number: true,
          )
        else if (fee != 'NONE') ...[
          field('currency', 'Currency code', 3),
          field('amount', 'Fee in minor units', 16, number: true),
        ],
        field('message', 'Message (optional)', 2000),
        field('days', 'Offer validity in days', 2, number: true),
      ],
      if (offer || assign || edit) ...[
        title('Responsibilities'),
        const Text('Only selected permissions are included.'),
        for (final c
            in (assign
                ? List<String>.from(subject!['capabilities'])
                : managerRoles[edit ? subject!['role_type'] : role]!))
          CheckboxListTile(
            value: grants.contains(c),
            title: Text(c),
            onChanged: disabled
                ? null
                : (v) => setState(() {
                    if (v!) {
                      grants.add(c);
                    } else {
                      grants.remove(c);
                    }
                  }),
          ),
      ],
      if (assign || edit) ...[
        if (assign) ...[
          const Text(
            'The manager must respond before work can begin. The term can be up to three years.',
          ),
          button(
            start == null ? 'Choose start time' : 'Start · $start',
            () => pickDate(true),
          ),
          field('currency', 'Currency code', 3),
        ],
        button(
          end != null
              ? 'End · $end'
              : edit
              ? 'Change end time (optional)'
              : 'Choose end time',
          () => pickDate(false),
        ),
        const Text(
          'Use minor units. For NGN, 100 kobo equals ₦1. These limits confer spending authority.',
        ),
        field('job', 'Per job', 16, number: true),
        field('emergency', 'Emergency limit', 16, number: true),
        field('period', 'Monthly limit', 16, number: true),
        menu('Emergency rule', managerRules, rule, (v) => rule = v),
        menu('Reporting', managerReports, schedule, (v) => schedule = v),
      ],
      if (review) ...[
        ...decision(subject!),
        const Text('Your decision covers only the exact request shown.'),
      ],
      if ([
        ManagerOperation.revoke,
        ManagerOperation.suspend,
        ManagerOperation.resume,
      ].contains(op)) ...[
        Text(
          op == ManagerOperation.resume
              ? 'Resume the listed permissions.'
              : 'The manager loses access immediately. Revoking a proposed assignment terminates it.',
        ),
        menu(
          'Reason',
          [
            'OWNER_REQUEST',
            'SERVICE_CHANGE',
            'SECURITY_REVIEW',
            'REVIEW_COMPLETE',
            'OTHER',
          ],
          reason,
          (v) => reason = v,
        ),
      ],
      if (!offer && !assign && !edit && op != ManagerOperation.withdraw)
        field('note', 'Decision note', 1000),
      CheckboxListTile(
        value: checked,
        title: const Text('I confirm this management action and its scope'),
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
        onPressed: disabled || !checked || proof ? null : submit,
        child: Text('Confirm ${labels[op]!.toLowerCase()}'),
      ),
      button('Cancel changes', () => load(screen)),
    ];
  }

  String? oversight;
  bool finding = false;
  Workspace get finderWorkspace => widget.workspace;
  SessionController get finderSession => widget.session;
  void leaveFinder() {
    setState(() => finding = false);
    load('assignments');
  }

  @override
  Widget build(BuildContext context) => Column(
    children: [
      Expanded(child: body(context)),
      if (MediaQuery.viewInsetsOf(context).bottom == 0)
        TaskGuideBar(tour, false),
    ],
  );
  Widget body(BuildContext context) {
    if (!active) return const SizedBox.shrink();
    if (oversight != null) {
      return _ManagerOversight(
        this,
        () {
          setState(() => oversight = null);
          load(screen);
        },
        assignment: oversight == 'feedback' ? record : null,
        property: oversight == 'reports' ? site : null,
      );
    }
    if (finding) return _ManagerFinder(this);
    final children = <Widget>[
      Text(
        'Property managers',
        style: Theme.of(context).textTheme.headlineMedium,
      ),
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
        ? RefreshIndicator(
            onRefresh: () => load(screen, path: pages),
            child: list,
          )
        : list;
  }
}
