import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'gateway.dart';
import 'approval_actions.dart';
import 'security_proof.dart';
import 'models.dart';
import 'portfolio_home.dart';
import 'session_controller.dart';

part 'company_structure.dart';
part 'policies.dart';
part 'staff_transition.dart';

class MyAuthority extends StatefulWidget {
  const MyAuthority({
    super.key,
    required this.workspace,
    required this.api,
    required this.session,
  });
  final Workspace workspace;
  final Gateway api;
  final SessionController session;
  @override
  State<MyAuthority> createState() => _MyAuthorityState();
}

String _title(String label) => displayWords(label.replaceAll(':', ' · '));
String _time(DateTime time) =>
    DateFormat.yMMMd().add_jm().format(time.toLocal());

class _MyAuthorityState extends State<MyAuthority> {
  bool policies = false;
  bool people = false;
  bool structure = false;
  MemberAuthority? member;
  AuthorityPage? page;
  AuthorityItem? item;
  String filter = 'PENDING';
  int offset = 0;
  bool busy = false, confirmed = false;
  AuthorityChoice? choice;
  String? notice, error, intent, fingerprint;
  final reason = TextEditingController(), evidence = TextEditingController();
  final scroll = ScrollController();
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  @override
  void dispose() {
    reason.dispose();
    evidence.dispose();
    scroll.dispose();
    super.dispose();
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  void reset() {
    confirmed = false;
    choice = null;
    reason.clear();
    evidence.clear();
    error = null;
  }

  Future<T?> scoped<T>(
    Future<T> Function(Session) action, {
    bool write = false,
  }) => widget.session.scopedRequest(widget.workspace, action, write: write);
  Future<MemberAuthority?> fresh() async {
    await widget.session.waitUntilIdle();
    if (!mounted || widget.session.current != widget.workspace) return null;
    return widget.session.canonicalRequest(
      (s) => widget.api.myAuthority(s, widget.workspace),
    );
  }

  Future<void> load({int start = 0, String? state, String? message}) async {
    if (busy) return;
    top();
    setState(() {
      busy = true;
      reset();
      notice = message;
      item = null;
      page = null;
      member = null;
      offset = start;
      filter = state ?? filter;
    });
    final me = await fresh();
    if (!mounted) return;
    final result = me != null && me.read
        ? await scoped((s) => widget.api.approvalPage(s, me, filter, start))
        : null;
    if (!mounted) return;
    setState(() {
      member = me;
      page = result;
      busy = false;
      if (me == null || me.read && result == null) {
        error =
            'Unable to load current access or requests. Check your connection and retry.';
      }
    });
  }

  Future<void> review(String id) async {
    if (busy) return;
    setState(() {
      busy = true;
      notice = null;
      reset();
    });
    final me = await fresh();
    if (!mounted) return;
    final record = me != null && me.read
        ? await scoped((s) => widget.api.reviewApproval(s, me, id))
        : null;
    if (!mounted) return;
    top();
    setState(() {
      item = record;
      member = me;
      busy = false;
      page = null;
      if (record == null) {
        error = 'Request unavailable. Reload the queue to check access.';
      }
    });
  }

  Future<void> submit() async {
    final selected = choice, current = item;
    if (busy || !confirmed || selected == null || current == null) return;
    final text = reason.text.trim();
    final refs = evidence.text
        .trim()
        .split(RegExp(r'[\s,]+'))
        .where((v) => v.isNotEmpty)
        .toList();
    if (text.length < 3 ||
        text.length > 2000 ||
        refs.length > 20 ||
        refs.any((v) => !uuidV7.hasMatch(v))) {
      setState(
        () => error =
            'Enter a reason of 3 to 2,000 characters and up to 20 valid evidence references.',
      );
      return;
    }
    final key = jsonEncode([
      current.id,
      current.digest,
      current.version,
      selected.name,
      text,
      refs,
    ]);
    if (fingerprint != key) {
      fingerprint = key;
      intent = widget.api.newRequestReference();
    }
    setState(() {
      busy = true;
      error = null;
    });
    final me = await fresh();
    if (!mounted) return;
    final result = me != null && me.read
        ? await scoped(
            (s) => widget.api.updateApproval(
              s,
              me,
              current,
              selected,
              text,
              refs,
              intent!,
            ),
            write: true,
          )
        : null;
    if (!mounted) return;
    setState(() {
      busy = false;
      if (result == null) {
        if (me == null || !me.read) {
          member = null;
          item = null;
          reset();
        }
        error =
            'No confirmation. Check your access and reload the request before trying again.';
      }
    });
    if (result != null) {
      await load(message: 'Company response · ${displayWords(result.state)}');
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context).textTheme, me = member, r = item;
    if (policies && me != null && me.readPolicies) {
      return _Policies(widget, me, () {
        setState(() => policies = false);
        load(start: offset);
      });
    }
    if (people && me != null && me.readStaff) {
      return _StaffTransitions(widget, () {
        setState(() => people = false);
        load(start: offset);
      });
    }
    if (structure && me != null) {
      return _CompanyStructure(widget, me, () {
        setState(() => structure = false);
        load(start: offset);
      });
    }
    return RefreshIndicator(
      onRefresh: () async {
        if (choice == null) await load(start: offset);
      },
      child: ListView(
        controller: scroll,
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(20, 18, 20, 48),
        children: [
          Text('My authority', style: theme.headlineMedium),
          Text(widget.workspace.title),
          if (busy) const LinearProgressIndicator(),
          if (me != null) ...[
            if (me.readPolicies && r == null)
              OutlinedButton(
                onPressed: busy ? null : () => setState(() => policies = true),
                child: const Text("Approval policies"),
              ),
            if (me.structureRead && r == null)
              OutlinedButton(
                onPressed: busy ? null : () => setState(() => structure = true),
                child: const Text("Company structure"),
              ),
            if (me.readStaff && r == null)
              OutlinedButton(
                onPressed: busy ? null : () => setState(() => people = true),
                child: const Text("Staff handovers"),
              ),
            ExpansionTile(
              tilePadding: EdgeInsets.zero,
              title: Text(me.role),
              subtitle: Text('Direct grants and limits (${me.grants.length})'),
              children: [
                const Text(
                  'Company policy, your role, restrictions and recent verification also apply.',
                ),
                for (final g in me.grants)
                  ListTile(
                    contentPadding: EdgeInsets.zero,
                    title: Text(
                      '${g["deny"] ? "Denied · " : ""}${_title(g["capability"])}',
                    ),
                    subtitle: Text(
                      [
                        '${displayWords(g["scope_kind"])} · ${g["scope_id"] == me.org ? widget.workspace.title : g["scope_id"]}${g["inherit"] ? " and descendants" : ""}',
                        if (g['amount_limit_minor'] != null)
                          formatAmount(g['currency'], g['amount_limit_minor']),
                        if (g['require_mfa']) 'Recent MFA required',
                        if (g['expires_at'] != null)
                          'Ends ${_time(DateTime.parse(g["expires_at"]))}',
                      ].join('\n'),
                    ),
                  ),
              ],
            ),
            if (!me.read)
              const Text(
                'Your current grants do not include approval records.',
              ),
          ],
          if (notice != null) Semantics(liveRegion: true, child: Text(notice!)),
          if (r == null && me != null && me.read) ...[
            const SizedBox(height: 18),
            Text('Approval queue', style: theme.titleLarge),
            const SizedBox(height: 12),
            DropdownButtonFormField<String>(
              key: ValueKey(filter),
              initialValue: filter,
              decoration: const InputDecoration(labelText: 'Request status'),
              items: [
                for (final s in AuthorityItem.states)
                  DropdownMenuItem(value: s, child: Text(displayWords(s))),
              ],
              onChanged: busy ? null : (s) => load(state: s),
            ),
            if (page != null) ...[
              if (page!.items.isEmpty)
                const Padding(
                  padding: EdgeInsets.symmetric(vertical: 22),
                  child: Text('No visible requests on this page.'),
                ),
              for (final a in page!.items)
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text(_title(a.action)),
                  trailing: const Icon(Icons.chevron_right),
                  subtitle: Text(
                    '${displayWords(a.kind)} · ${displayWords(a.risk)} risk\nDeadline ${_time(a.deadline)}\n${a.actor == me.actor ? "My request" : "Request"} · ${a.id}',
                  ),
                  onTap: busy ? null : () => review(a.id),
                ),
              Wrap(
                alignment: WrapAlignment.spaceBetween,
                children: [
                  TextButton(
                    onPressed: busy || offset == 0
                        ? null
                        : () => load(start: offset - 20),
                    child: const Text('Previous page'),
                  ),
                  TextButton(
                    onPressed: busy || page!.next == null
                        ? null
                        : () => load(start: page!.next!),
                    child: const Text('Next page'),
                  ),
                ],
              ),
            ],
          ],
          if (r != null) ...[
            TextButton(
              onPressed: busy ? null : () => load(start: offset),
              child: const Text('Back to queue'),
            ),
            Text(_title(r.action), style: theme.headlineSmall),
            Text('${displayWords(r.state)} · ${displayWords(r.risk)} risk'),
            Text('${displayWords(r.kind)} · ${r.target}'),
            SelectableText('Request · ${r.id}'),
            Text('Requested by · ${r.actor}'),
            Text('Deadline · ${_time(r.deadline)}'),
            if (r.amount != null)
              Text(
                formatAmount(r.currency!, r.amount!),
                style: theme.titleLarge,
              ),
            Text(r.reason!),
            const Divider(),
            Text('Operation details', style: theme.titleMedium),
            ...terms(r.operation, theme),
            SelectableText(
              'Reference digest · ${r.digest}',
              style: theme.bodySmall,
            ),
            const Divider(),
            Text(
              'Approval policy · Version ${r.policyVersion}',
              style: theme.titleMedium,
            ),
            for (final (i, l) in r.levels.indexed)
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text('${i + 1}. ${_title(l["capability"])}'),
                subtitle: Text(
                  '${l["count"]} required${l["require_mfa"] ? " · Recent MFA" : ""}${r.level == i && r.state == "PENDING" ? " · Current" : ""}',
                ),
              ),
            Text('Decision history', style: theme.titleMedium),
            if (r.decisions.isEmpty) const Text('No decisions recorded.'),
            for (final d in r.decisions) ...[
              Text(
                '${displayWords(d["outcome"])} · ${_time(DateTime.parse(d["at"]))}',
              ),
              Text(d['reason']),
              Text('Level ${d["level"] + 1} · ${d["actor_id"]}'),
              for (final e in d['evidence'] ?? []) Text('Evidence · $e'),
            ],
            const Divider(),
            if (r.choices.isEmpty)
              const Text(
                'No action is available to you at this stage. Check the deadline, previous decisions and your access limits.',
              ),
            if (choice == null)
              for (final c in r.choices)
                OutlinedButton(
                  onPressed: busy
                      ? null
                      : () => setState(() {
                          reset();
                          choice = c;
                        }),
                  child: Text(c.label),
                ),
            if (choice != null) ...[
              Text(
                '${choice!.label} · ${widget.workspace.title}',
                style: theme.titleMedium,
              ),
              const Text(
                'This changes the company approval record only. Any payment or other operation requires a separate action.',
              ),
              const SizedBox(height: 16),
              TextField(
                enabled: !busy,
                controller: reason,
                maxLength: 2000,
                maxLines: 3,
                decoration: const InputDecoration(
                  labelText: 'Reason for this action',
                ),
              ),
              if (choice!.vote)
                TextField(
                  enabled: !busy,
                  controller: evidence,
                  maxLength: 800,
                  decoration: const InputDecoration(
                    labelText: 'Evidence IDs (optional)',
                    helperText: 'Separate references with commas.',
                  ),
                ),
              CheckboxListTile(
                value: confirmed,
                onChanged: busy
                    ? null
                    : (v) => setState(() => confirmed = v == true),
                title: const Text(
                  'I reviewed this request and the current approval level.',
                ),
              ),
              FilledButton(
                onPressed: busy || !confirmed ? null : submit,
                child: Text('Confirm ${choice!.label.toLowerCase()}'),
              ),
              TextButton(
                onPressed: busy ? null : () => setState(reset),
                child: const Text('Go back'),
              ),
            ],
          ],
          if (error != null) ...[
            Semantics(
              liveRegion: true,
              child: Text(
                error!,
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              ),
            ),
            OutlinedButton(
              onPressed: busy ? null : () => load(start: offset),
              child: const Text('Reload queue'),
            ),
          ],
        ],
      ),
    );
  }

  Iterable<Widget> terms(dynamic v, TextTheme theme) sync* {
    if (v is Map) {
      for (final e in v.entries) {
        yield Text(_title(e.key), style: theme.labelMedium);
        yield* terms(e.value, theme);
      }
    } else if (v is List) {
      for (final (i, t) in v.indexed) {
        yield Text('Item ${i + 1}', style: theme.labelMedium);
        yield* terms(t, theme);
      }
    } else {
      yield SelectableText(v?.toString() ?? 'Unspecified');
    }
  }
}
