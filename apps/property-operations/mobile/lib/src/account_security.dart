import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'gateway.dart';
import 'models.dart';
import 'portfolio_home.dart';
import 'session_controller.dart';

class SecuritySheet extends StatefulWidget {
  const SecuritySheet({super.key, required this.api, required this.session});
  final Gateway api;
  final SessionController session;
  @override
  State<SecuritySheet> createState() => _SecuritySheetState();
}

class _SecuritySheetState extends State<SecuritySheet> {
  SecuritySection section = SecuritySection.sessions;
  String? cursor, notice;
  SecurityPage? page;
  Problem? issue;
  bool busy = true, recovery = false;
  final code = TextEditingController();
  final scroll = ScrollController();
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) async {
      await widget.session.waitUntilIdle();
      if (mounted) await load(section);
    });
  }

  @override
  void dispose() {
    code.dispose();
    scroll.dispose();
    super.dispose();
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  Future<void> load(
    SecuritySection target, {
    String? after,
    String? result,
    Problem? error,
  }) async {
    if (!mounted) return;
    top();
    code.clear();
    setState(() {
      busy = true;
      page = null;
      cursor = after;
      section = target;
      notice = result;
      issue = error;
    });
    final rows = await widget.session.canonicalRequest(
      (s) => widget.api.securityPage(s, target, cursor: after),
    );
    if (!mounted) return;
    setState(() {
      busy = false;
      page = rows;
      if (rows == null) {
        issue = widget.session.problem ?? Problem.unavailable;
      }
    });
  }

  Future<void> confirm(SecurityItem row, SecurityDecision action) async {
    final accepted = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text('${action.label} · ${row.label}?'),
        content: Text(action.effect),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Cancel change'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('Confirm change'),
          ),
        ],
      ),
    );
    if (accepted != true || !mounted || busy || !widget.session.signedIn) {
      return;
    }
    setState(() {
      busy = true;
      issue = null;
      notice = null;
    });
    final ok = await widget.session.canonicalRequest(
      (s) => widget.api.securityDecision(s, row, action),
    );
    if (!mounted) return;
    await load(
      section,
      result: ok == true ? action.message : null,
      error: ok == true ? null : widget.session.problem ?? Problem.unavailable,
    );
  }

  Future<void> verify() async {
    final value = code.text.trim();
    code.clear();
    if (value.isEmpty || (!recovery && value.length != 6)) {
      setState(() => notice = 'Enter a complete security code.');
      return;
    }
    setState(() {
      busy = true;
      notice = null;
    });
    final confirmed = await widget.session.canonicalRequest(
      (s) => widget.api.confirmAccountProof(
        s,
        recovery ? 'RECOVERY_CODE' : 'TOTP',
        value,
      ),
    );
    if (!mounted) return;
    if (confirmed == true) {
      await load(
        section,
        result:
            'Security check confirmed. Review the action before continuing.',
      );
    } else {
      setState(() {
        busy = false;
        notice =
            widget.session.problem?.message ??
            'The code could not be confirmed.';
      });
    }
  }

  Widget action(SecurityItem row, SecurityDecision decision) => OutlinedButton(
    onPressed: busy ? null : () => confirm(row, decision),
    child: Text(decision.label),
  );
  String date(String text) {
    final local = DateTime.parse(text).toLocal();
    final locale = MaterialLocalizations.of(context);
    return '${locale.formatMediumDate(local)} · ${locale.formatTimeOfDay(TimeOfDay.fromDateTime(local), alwaysUse24HourFormat: MediaQuery.alwaysUse24HourFormatOf(context))}';
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return SafeArea(
      child: FractionallySizedBox(
        heightFactor: .9,
        child: Column(
          children: [
            ListTile(
              title: Text(
                'Account security',
                style: theme.textTheme.headlineSmall,
              ),
              trailing: IconButton(
                tooltip: 'Close security',
                onPressed: () => Navigator.pop(context),
                icon: const Icon(Icons.close),
              ),
            ),
            Expanded(
              child: RefreshIndicator(
                onRefresh: () => load(section, after: cursor),
                notificationPredicate: (n) => !busy && n.depth == 0,
                child: ListView(
                  controller: scroll,
                  padding: const EdgeInsets.fromLTRB(20, 0, 20, 28),
                  physics: const AlwaysScrollableScrollPhysics(),
                  children: [
                    const Text(
                      'Review your personal sign-ins. Trusting a device keeps your second factor in place.',
                    ),
                    const SizedBox(height: 14),
                    Wrap(
                      spacing: 8,
                      runSpacing: 6,
                      children: [
                        for (final option in SecuritySection.values)
                          ChoiceChip(
                            selected: section == option,
                            label: Text(option.label),
                            onSelected: busy ? null : (_) => load(option),
                          ),
                      ],
                    ),
                    const SizedBox(height: 16),
                    if (busy) const LinearProgressIndicator(),
                    if (issue != null)
                      Semantics(
                        liveRegion: true,
                        child: Text(
                          issue!.message,
                          style: TextStyle(color: theme.colorScheme.error),
                        ),
                      ),
                    if (notice != null)
                      Semantics(liveRegion: true, child: Text(notice!)),
                    if (issue == Problem.stepUp) ...[
                      CheckboxListTile(
                        value: recovery,
                        title: const Text('Use a recovery code'),
                        onChanged: busy
                            ? null
                            : (v) => setState(() {
                                code.clear();
                                recovery = v == true;
                              }),
                      ),
                      TextField(
                        controller: code,
                        enabled: !busy,
                        autocorrect: false,
                        enableSuggestions: false,
                        obscureText: true,
                        maxLength: recovery ? 100 : 6,
                        keyboardType: recovery
                            ? TextInputType.text
                            : TextInputType.number,
                        inputFormatters: recovery
                            ? null
                            : [FilteringTextInputFormatter.digitsOnly],
                        decoration: InputDecoration(
                          labelText: recovery
                              ? 'Recovery code'
                              : 'Authenticator code',
                        ),
                      ),
                      FilledButton(
                        onPressed: busy ? null : verify,
                        child: const Text('Confirm security code'),
                      ),
                    ],
                    if (page case final result?) ...[
                      if (section == SecuritySection.methods) ...[
                        Text(
                          'Authenticator app · ${result.enabled == true ? "Enabled" : "Off"}',
                          style: theme.textTheme.titleMedium,
                        ),
                        Text('Unused recovery codes · ${result.codes}'),
                        Text(
                          'Alternative methods · ${result.options.isEmpty ? "None available" : result.options.map(displayWords).join(", ")}',
                        ),
                      ] else if (result.rows.isEmpty)
                        Text(switch (section) {
                          SecuritySection.events =>
                            'No security activity on this page.',
                          SecuritySection.devices =>
                            'No known sign-in devices.',
                          _ => 'No active sessions returned.',
                        }),
                      for (final row in result.rows) ...[
                        const Divider(height: 24),
                        Text(
                          section == SecuritySection.events
                              ? displayWords(row.title)
                              : row.label,
                          style: theme.textTheme.titleMedium,
                        ),
                        if (row.current)
                          Text(
                            section == SecuritySection.sessions
                                ? 'This session'
                                : 'Current device',
                          ),
                        if (row.fields.isNotEmpty)
                          Text(row.fields.map(displayWords).join(' · ')),
                        if (section == SecuritySection.devices)
                          Text(row.trusted ? 'Trusted' : 'Untrusted'),
                        for (final item in row.dates.entries)
                          Text('${item.key} · ${date(item.value)}'),
                        if (section == SecuritySection.sessions && !row.current)
                          action(row, SecurityDecision.end),
                        if (section == SecuritySection.devices) ...[
                          if (!row.trusted) action(row, SecurityDecision.trust),
                          if (!row.current)
                            action(row, SecurityDecision.remove),
                        ],
                      ],
                      if (result.rows.length == 100)
                        const Text('Showing up to 100 records.'),
                      if (cursor != null)
                        TextButton(
                          onPressed: busy ? null : () => load(section),
                          child: const Text('Latest activity'),
                        ),
                      if (result.cursor case final next?)
                        OutlinedButton(
                          onPressed: busy
                              ? null
                              : () => load(section, after: next),
                          child: const Text('Older activity'),
                        ),
                    ],
                    TextButton(
                      onPressed: busy
                          ? null
                          : () => load(section, after: cursor),
                      child: const Text('Refresh security details'),
                    ),
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
