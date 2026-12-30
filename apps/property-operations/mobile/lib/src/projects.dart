import 'dart:convert';
import 'package:url_launcher/url_launcher.dart';
import 'dart:typed_data';
import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'gateway.dart';
import 'models.dart';
import 'session_controller.dart';
import 'security_proof.dart';

part 'site_handover.dart';
part 'project_payments.dart';

class Projects extends StatefulWidget {
  const Projects({
    super.key,
    required this.workspace,
    required this.api,
    required this.session,
  });
  final Workspace workspace;
  final Gateway api;
  final SessionController session;
  @override
  State<Projects> createState() => _ProjectsState();
}

String _price(int n) =>
    'NGN ${NumberFormat.decimalPattern("en_NG").format(n ~/ 100)}.${(n % 100).toString().padLeft(2, "0")}';
String _when(String v) =>
    DateFormat.yMMMd().add_jm().format(DateTime.parse(v).toLocal());

class _ProjectsState extends State<Projects> {
  String? reference;
  InboxRow? receipt, care, defects, photoLine;
  Uint8List? preview;
  String phase = 'BEFORE';
  int number = 1;
  bool linkMilestone = false;
  SiteAction? step;
  final history = <String>[];
  CancelToken? transfer;
  void update(VoidCallback fn) => setState(fn);
  bool paying = false, custody = false;
  List<InboxRow>? payables;
  InboxRow? payable, previewCharge, payment, proposalData, checkout, refund;
  PaymentStep? paymentStep;
  String phaseName = 'INSTALLMENT',
      mode = 'IN_APP',
      chargeReference = '',
      uncertain = '';
  InboxAccess? access;
  InboxPage? page;
  InboxProperty? selected;
  InboxRow? grant, schedule;
  ProjectAction? task;
  String? error, message, intent, signature, approved, after;
  DateTime? expiry;
  final previous = <String?>[];
  final fields = <String, TextEditingController>{};
  final scroll = ScrollController();
  bool busy = false, consent = false, proof = false;
  Gateway get api => widget.api;
  SessionController get session => widget.session;
  bool get active => mounted && session.current == widget.workspace;
  bool get business => widget.workspace.kind == WorkspaceKind.business;
  ProjectSite get site => ProjectSite(access!, selected!);
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load();
    });
  }

  @override
  void dispose() {
    transfer?.cancel();
    scroll.dispose();
    for (final c in fields.values) {
      c.dispose();
    }
    super.dispose();
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  void edit([ProjectAction? next]) {
    for (final c in fields.values) {
      c.clear();
    }
    task = next;
    signature = intent = error = message = null;
    consent = proof = false;
    expiry = null;
    top();
  }

  Future<T> scoped<T>(
    Future<T> Function(Session) action, {
    bool write = false,
  }) async {
    final r = await session.scopedRequest(
      widget.workspace,
      action,
      write: write,
    );
    if (!active || r == null) throw session.problem ?? Problem.denied;
    return r;
  }

  Future<void> run(Future<void> Function() work) async {
    if (!active || busy) return;
    setState(() {
      busy = true;
      error = message = null;
    });
    try {
      await session.waitUntilIdle();
      if (!active) return;
      final member = business
          ? await session.canonicalRequest(
              (s) => api.myAuthority(s, widget.workspace),
            )
          : null;
      if (!active) return;
      access = InboxAccess(widget.workspace, member);
      if (selected != null && !site.read) throw Problem.denied;
      await work();
    } catch (e) {
      if (!active) return;
      if (e == Problem.denied || e == Problem.revoked) {
        edit();
        selected = null;
        page = null;
        clearBilling();
        clearReceipt();
        grant = schedule = null;
        access = null;
      }
      if (e == Problem.stepUp && (task != null || step != null || paying)) {
        proof = true;
      }
      error = e is Problem
          ? e.message
          : 'Unable to check this project. Refresh before trying again.';
    } finally {
      if (active) {
        setState(() => busy = false);
        top();
      }
    }
  }

  Future<void> load([String? cursor]) {
    selected = null;
    return run(() async {
      edit();
      grant = schedule = null;
      approved = null;
      page = null;
      final list = await scoped(
        (s) => api.projectSites(s, access!, after: cursor),
      );
      page = list;
      after = cursor;
    });
  }

  Future<void> confirm(
    String method,
    String code,
    String? challenge,
  ) => run(() async {
    final ok = await session.canonicalRequest(
      (s) => api.confirmAccountProof(s, method, code, challenge: challenge),
    );
    if (!active) return;
    if (ok != true) {
      error =
          session.problem?.message ?? 'Check the code or request a new one.';
      return;
    }
    proof = false;
    message = 'Security confirmed. Check the details before submitting again.';
  });
  Future<void> date() async {
    final now = DateTime.now();
    final d = await showDatePicker(
      context: context,
      initialDate:
          expiry ??
          (paying
              ? now.add(const Duration(hours: 1))
              : now.add(const Duration(days: 30))),
      firstDate: now,
      lastDate: DateTime(now.year + 100),
    );
    if (!mounted || !active || d == null) return;
    final t = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(
        expiry ?? (paying ? now.add(const Duration(hours: 1)) : now),
      ),
    );
    if (active && t != null) {
      setState(
        () => expiry = DateTime(d.year, d.month, d.day, t.hour, t.minute),
      );
    }
  }

  String v(String key) => fields[key]?.text.trim() ?? '';
  void invalid(String why) {
    setState(() => error = why);
    top();
  }

  Future<void> submit(ProjectAction action) async {
    if (busy || action.write && (!consent || proof || task != action)) return;
    final reference = grant?['id'] as String? ?? v('reference');
    InboxRow? proposal;
    if (action == ProjectAction.propose) {
      final parts = v('amount').split('.');
      if (!RegExp(r'^[0-9]{1,14}([.][0-9]{1,2})?$').hasMatch(v('amount'))) {
        invalid('Enter a naira amount with up to two decimal places.');
        return;
      }
      final amount =
          int.parse(parts.first) * 100 +
          (parts.length == 1 ? 0 : int.parse(parts.last.padRight(2, '0')));
      if (amount < 1 || amount > 9000000000000000) {
        invalid('Enter a positive amount up to NGN 90 trillion.');
        return;
      }
      if (expiry == null || !expiry!.isAfter(DateTime.now())) {
        invalid('Choose a future expiry.');
        return;
      }
      if ({v('contractor'), v('inspector'), v('company')}.length < 3) {
        invalid(
          'Use distinct references for the contractor, company and inspector.',
        );
        return;
      }
      if (v('design').isEmpty != v('report').isEmpty) {
        invalid('Enter both the appointment and design report references.');
        return;
      }
      proposal = {
        'scope': v('scope'),
        'budget_minor': amount,
        'currency': 'NGN',
        'expires_at': expiry!.toUtc().toIso8601String(),
        'contractor_account_id': v('contractor'),
        'inspector_account_id': v('inspector'),
        if (v('company').isNotEmpty) 'contractor_company_id': v('company'),
        if (v('design').isNotEmpty) 'design_appointment_id': v('design'),
        if (v('report').isNotEmpty) 'design_report_id': v('report'),
        if (business) 'budget_id': v('budget'),
        if (business) 'budget_line_no': int.tryParse(v('line')),
      };
    }
    final approval =
        business &&
            action != ProjectAction.revoke &&
            action != ProjectAction.propose
        ? v('approval')
        : null;
    final reason = v('reason');
    if (action.write) {
      final key = jsonEncode([
        action.name,
        proposal,
        grant?['digest'],
        schedule?['digest'],
        reason,
        approval,
      ]);
      if (signature != key) {
        signature = key;
        intent = api.newRequestReference();
      }
    }
    await run(() async {
      final result = await scoped(
        (s) => api.project(
          s,
          site,
          action,
          reference: reference,
          grant: grant,
          schedule: schedule,
          proposal: proposal,
          reason: reason,
          approval: approval,
          intent: intent,
        ),
        write: action.write,
      );
      edit();
      if (action == ProjectAction.schedule || action == ProjectAction.accept) {
        schedule = result;
        if (action.write) {
          approved = result['digest'];
          message =
              'Schedule approved. Payments require separate authorisation.';
        }
      } else {
        grant = result;
        schedule = null;
        approved = null;
      }
    });
  }

  Widget field(
    String key,
    String label, {
    bool numeric = false,
    int lines = 1,
  }) => TextField(
    key: ValueKey(key),
    controller: fields.putIfAbsent(key, () => TextEditingController()),
    enabled: !busy,
    maxLines: lines,
    autocorrect: false,
    enableSuggestions: false,
    keyboardType: numeric
        ? const TextInputType.numberWithOptions(decimal: true)
        : TextInputType.text,
    decoration: InputDecoration(labelText: label),
  );
  Widget button(String text, VoidCallback onTap) =>
      OutlinedButton(onPressed: busy ? null : onTap, child: Text(text));
  Widget heading(String text) => Semantics(
    header: true,
    child: Text(text, style: Theme.of(context).textTheme.titleLarge),
  );
  List<Widget> decision(ProjectAction a) => [
    heading(a.title),
    if (a == ProjectAction.propose) ...[
      const Text(
        'Current identity and verified ownership are required. Co-owners may need to consent.',
      ),
      field('scope', 'Scope of work', lines: 3),
      field('contractor', 'Contractor account'),
      field('inspector', 'Independent inspector account'),
      field('company', 'Contractor company (optional)'),
      field('amount', 'Spending ceiling (NGN)', numeric: true),
      button(
        expiry == null
            ? 'Choose authority expiry'
            : 'Ends ${_when(expiry!.toIso8601String())}',
        date,
      ),
      if (business) ...[
        field('budget', 'Active budget reference'),
        field('line', 'Budget line', numeric: true),
      ],
      ExpansionTile(
        title: const Text('Attach an accepted design'),
        children: [
          field('design', 'Design appointment'),
          field('report', 'Design report'),
        ],
      ),
      const Text('The proposal requires a separate approval.'),
    ] else ...[
      if (business && a != ProjectAction.revoke)
        field('approval', 'Commercial expense approval'),
      field('reason', 'Decision reason', lines: 2),
      Text(
        a == ProjectAction.revoke
            ? 'Existing commitments may remain after revocation.'
            : a == ProjectAction.approve
            ? 'Approval commits the ceiling. Payment requires a separate decision.'
            : 'This approves the displayed schedule. No payment will be started.',
      ),
    ],
    CheckboxListTile(
      value: consent,
      onChanged: busy ? null : (v) => setState(() => consent = v ?? false),
      title: const Text('I have checked the project and confirm this action.'),
    ),
    if (proof)
      SecurityProof(session: session, api: api, busy: busy, confirm: confirm),
    FilledButton(
      onPressed: busy || !consent || proof ? null : () => submit(a),
      child: Text(a.title),
    ),
    button('Cancel', () => setState(() => edit())),
  ];
  List<Widget> details(InboxRow g) {
    final current = DateTime.parse(g['expires_at']).isAfter(DateTime.now());
    final bill = schedule;
    return [
      heading(g['scope']),
      Text('${g["state"]} · version ${g["version"]}'),
      Card(
        child: ListTile(
          title: Text(_price(g['budget_minor'])),
          subtitle: Text(
            'Spending ceiling · Expires ${_when(g["expires_at"])}',
          ),
        ),
      ),
      const Text('Keep this authority reference to reopen the project.'),
      SelectableText(g['id']),
      ExpansionTile(
        title: const Text('Project, contract and approval references'),
        children: [
          SelectableText(
            'Project · ${g["project_id"]}\nContract · ${g["contract_id"]}',
          ),
          if (g['approval_id'] != '00000000-0000-0000-0000-000000000000')
            SelectableText('Approval · ${g["approval_id"]}'),
          SelectableText('Decision digest · ${g["digest"]}'),
        ],
      ),
      SelectableText('Contractor · ${g["contractor_account_id"]}'),
      if (g['contractor_company_id'] != null)
        SelectableText('Contracting company · ${g["contractor_company_id"]}'),
      SelectableText('Independent inspector · ${g["inspector_account_id"]}'),
      if (g['design_appointment_id'] != null)
        SelectableText(
          'Design appointment · ${g["design_appointment_id"]}\nDesign digest · ${g["design_digest"]}',
        ),
      if (task == null) ...[
        if (g['state'] == 'PENDING' &&
            current &&
            site.can(ProjectAction.approve))
          button(
            'Review ceiling',
            () => setState(() => edit(ProjectAction.approve)),
          ),
        if (g['state'] == 'APPROVED' && current)
          button(
            'Review bill of quantities',
            () => submit(ProjectAction.schedule),
          ),
        if (g['state'] != 'REVOKED' && site.can(ProjectAction.revoke))
          button(
            'Revoke authority',
            () => setState(() => edit(ProjectAction.revoke)),
          ),
        if (g['state'] == 'APPROVED')
          button('Review handover', () => handover(g['id'])),
        if (g['state'] == 'APPROVED')
          button(
            'Project payments',
            () => update(() {
              clearBilling();
              paying = true;
            }),
          ),
        button('Refresh project', () => submit(ProjectAction.read)),
        button(
          'Other project',
          () => setState(() {
            edit();
            grant = schedule = null;
            approved = null;
          }),
        ),
      ],
      if (bill != null && task != ProjectAction.revoke) ...[
        heading('Bill of quantities · version ${bill["boq_version"]}'),
        if (bill['variation'] != null)
          SelectableText(
            'Variation · ${bill["variation"]["reason"]}\nEarlier schedule · ${bill["variation"]["previous_digest"]}',
          ),
        for (final l in bill['lines'])
          Card(
            child: ListTile(
              title: Text('${l["kind"]} · ${l["specification"]}'),
              subtitle: Text(
                '${l["quantity"]} ${l["unit"]} · Up to ${_price(l["ceiling_minor"])}${l["invoice_required"] == true ? " · Invoice required" : ""}'
                '${l["equipment"] == null ? "" : "\n${equipment(l["equipment"])}"}',
              ),
            ),
          ),
        Text(
          'Scheduled ceiling · ${_price((bill["lines"] as List).fold<int>(0, (n, l) => n + (l["ceiling_minor"] as int)))}',
        ),
        SelectableText('Schedule digest · ${bill["digest"]}'),
        if (approved != bill['digest'] &&
            task == null &&
            site.can(ProjectAction.accept))
          button(
            'Review schedule approval',
            () => setState(() => edit(ProjectAction.accept)),
          ),
      ],
    ];
  }

  String equipment(InboxRow e) =>
      'Equipment ${e["equipment_id"]} · version ${e["listing_version"]}\n${_when(e["starts_at"])} – ${_when(e["deadline"])}\nRental deposit ${_price(e["rental_deposit_minor"])} · Tax ${_price(e["rental_tax_minor"])}';
  @override
  Widget build(BuildContext context) {
    final list = page, place = selected;
    return RefreshIndicator(
      onRefresh: () async {
        if (busy || task != null || reference != null || paying) return;
        if (grant != null) {
          await submit(ProjectAction.read);
        } else {
          await load(after);
        }
      },
      child: ListView(
        controller: scroll,
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(20, 12, 20, 60),
        children:
            [
                  Text(
                    widget.workspace.title,
                    style: Theme.of(context).textTheme.labelLarge,
                  ),
                  heading(place?.label ?? 'Construction projects'),
                  if (busy) const LinearProgressIndicator(),
                  if (error != null)
                    Semantics(
                      liveRegion: true,
                      child: Text(
                        error!,
                        style: TextStyle(
                          color: Theme.of(context).colorScheme.error,
                        ),
                      ),
                    ),
                  if (message != null)
                    Semantics(liveRegion: true, child: Text(message!)),
                  if (place == null) ...[
                    const Text(
                      'Choose the site for your project. Set a spending ceiling and review the inspector’s bill of quantities.',
                    ),
                    button('Refresh properties', () => load(after)),
                    if (list != null) ...[
                      if (list.items.isEmpty)
                        const Text(
                          'No properties with project access on this page.',
                        ),
                      for (final p in list.items)
                        ListTile(
                          leading: const Icon(Icons.engineering_outlined),
                          title: Text(p.label),
                          subtitle: Text(
                            p.canonical == null
                                ? 'Register the verified property first.'
                                : p.source,
                          ),
                          enabled: !busy && p.canonical != null,
                          trailing: const Icon(Icons.chevron_right),
                          onTap: () => setState(() {
                            edit();
                            selected = p;
                          }),
                        ),
                      if (previous.isNotEmpty)
                        button(
                          'Previous properties',
                          () => load(previous.removeLast()),
                        ),
                      if (list.next != null)
                        button('More properties', () {
                          previous.add(after);
                          load(list.next);
                        }),
                    ],
                  ] else if (paying)
                    ...billingView()
                  else if (reference != null)
                    ...handoverDetails()
                  else ...[
                    button('Change site', () => load(after)),
                    if (grant != null) ...details(grant!),
                    if (task != null)
                      ...decision(task!)
                    else if (grant == null) ...[
                      field('reference', 'Project authority reference'),
                      button('Open project', () => submit(ProjectAction.read)),
                      button(
                        'Find handover by reference',
                        () => handover(v('reference')),
                      ),
                      if (site.can(ProjectAction.propose))
                        button(
                          'New project',
                          () => setState(() => edit(ProjectAction.propose)),
                        ),
                    ],
                  ],
                ]
                .map<Widget>(
                  (child) => Padding(
                    padding: const EdgeInsets.only(bottom: 12),
                    child: child,
                  ),
                )
                .toList(),
      ),
    );
  }
}
