import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'gateway.dart';
import 'models.dart';
import 'session_controller.dart';
import 'portfolio_home.dart' show displayWords;

class LinkedAccounts extends StatefulWidget {
  const LinkedAccounts({
    super.key,
    required this.controller,
    required this.api,
  });
  final SessionController controller;
  final Gateway api;
  @override
  State<LinkedAccounts> createState() => _LinkedAccountsState();
}

class _LinkedAccountsState extends State<LinkedAccounts>
    with WidgetsBindingObserver {
  final address = TextEditingController(),
      otp = TextEditingController(),
      purpose = TextEditingController(),
      factor = TextEditingController();
  final pages = <String>[], rights = <String>{};
  Gateway get api => widget.api;
  String app = 'marketplace', via = 'ownesto_id';
  bool busy = false,
      ended = false,
      creating = false,
      recovery = false,
      confirmed = false;
  String? next, challenge, notice, previous, intent;
  Problem? issue;
  OwnestoIdentity? identity;
  List<LinkedItem>? rows;
  LinkPage page = LinkPage.connected;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) refresh();
    });
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    for (final c in [address, otp, purpose, factor]) {
      c.dispose();
    }
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) {
      otp.clear();
      factor.clear();
    }
  }

  String retryKey(Object data) {
    final f = jsonEncode(data);
    if (previous != f) {
      previous = f;
      intent = api.newIntent();
    }
    return intent!;
  }

  Future<T?> run<T>(Future<T> Function(Session) action) async {
    if (busy || !mounted) return null;
    setState(() {
      busy = true;
      issue = null;
      notice = null;
    });
    try {
      await widget.controller.waitUntilIdle();
      if (!mounted) return null;
      final result = await widget.controller.canonicalRequest(action);
      if (!mounted) return null;
      if (result == null) {
        issue = widget.controller.problem ?? Problem.unavailable;
      }
      return result;
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> refresh() async {
    final id = await run(api.ownestoID);
    if (!mounted || id == null) return;
    setState(() {
      identity = id;
      rows = null;
      next = null;
    });
    if (id.enabled && !creating) await load();
  }

  Future<void> load({String? message}) async {
    setState(() {
      rows = null;
      next = null;
    });
    final result = await run(
      (s) => api.links(s, page, before: pages.lastOrNull, ended: ended),
    );
    if (!mounted) return;
    setState(() {
      rows = result?.items;
      next = result?.before;
      notice = message;
    });
  }

  void forgetProof() {
    challenge = null;
    confirmed = false;
    otp.clear();
  }

  void reset() {
    forgetProof();
    address.clear();
    purpose.clear();
    rights.clear();
    pages.clear();
    previous = null;
    intent = null;
    notice = null;
    issue = null;
  }

  void navigate(LinkPage? target) {
    setState(() {
      reset();
      creating = target == null;
      if (target != null) page = target;
    });
    if (!creating) load();
  }

  Future<void> stepUp() async {
    final code = factor.text.trim();
    factor.clear();
    if (await run(
              (s) => api.confirmAccountProof(
                s,
                recovery ? 'RECOVERY_CODE' : 'TOTP',
                code,
              ),
            ) ==
            true &&
        mounted) {
      setState(
        () => notice =
            'Security check confirmed. Review your action and try again.',
      );
    }
  }

  Future<void> send() async {
    final result = await run((s) => api.linkCode(s, via, address.text));
    if (result != null && mounted) {
      setState(() {
        challenge = result;
        otp.clear();
      });
    }
  }

  Future<void> verify() async {
    final value = otp.text.trim();
    otp.clear();
    final id = challenge!;
    if (await run((s) => api.verifyLinkCode(s, id, value)) == true &&
        mounted &&
        challenge == id) {
      setState(() => confirmed = true);
    }
  }

  Future<void> request() async {
    final selected = rights.toList(),
        contact = address.text.trim(),
        why = purpose.text.trim();
    final key = retryKey([app, via, contact, challenge, why, selected]);
    final row = await run(
      (s) =>
          api.requestLink(s, app, via, contact, challenge, why, selected, key),
    );
    if (row == null || !mounted) return;
    setState(() {
      reset();
      creating = false;
      page = LinkPage.requests;
    });
    await load(
      message:
          'Request recorded for ten minutes. The other account’s existence stays private.',
    );
  }

  Future<void> decide(LinkedItem row, String action) async {
    String? reason;
    final yes = await showDialog<bool>(
      context: context,
      builder: (dialog) => AlertDialog(
        title: Text(linkActions[action]!),
        scrollable: true,
        content: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(
              [
                linkProducts[row.product]!,
                row.number,
                row.name,
                row.purpose,
              ].where((s) => s.isNotEmpty).join(' · '),
            ),
            for (final right in row.rights) Text('• ${linkRights[right]}'),
            const SizedBox(height: 12),
            Text(switch (action) {
              'approve' =>
                'Both accounts may share exactly the information above.',
              'reject' => 'Decline this request.',
              'report' =>
                'Decline and report this request. The account cannot ask again.',
              'cancel' => 'Withdraw this request.',
              'restore' => 'Resume sharing with this account.',
              'flag' => 'Suspend the link and request a review.',
              _ => 'End the link and stop sharing immediately.',
            }),
            if (action == 'flag')
              DropdownButtonFormField<String>(
                isExpanded: true,
                decoration: const InputDecoration(labelText: 'Optional reason'),
                items: [
                  for (final v in linkReasons)
                    DropdownMenuItem(value: v, child: Text(displayWords(v))),
                ],
                onChanged: (v) => reason = v,
              ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialog, false),
            child: const Text('Go back'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(dialog, true),
            child: const Text('Confirm decision'),
          ),
        ],
      ),
    );
    if (!mounted || yes != true) return;
    final key = retryKey([action, row.id, row.version, reason]);
    final result = await run(
      (s) => api.decideLink(s, row, action, key, reason: reason),
    );
    if (result == null || !mounted) return;
    previous = null;
    await load(message: 'Recorded · ${displayWords(result.state)}');
  }

  String time(DateTime value) {
    final v = value.toLocal();
    return '${MaterialLocalizations.of(context).formatMediumDate(v)} · ${TimeOfDay.fromDateTime(v).format(context)}';
  }

  Widget item(LinkedItem row) => Card(
    child: Padding(
      padding: const EdgeInsets.all(16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            linkProducts[row.product]!,
            style: Theme.of(context).textTheme.titleMedium,
          ),
          if (row.number.isNotEmpty) SelectableText(row.number),
          for (final value in [row.name, row.purpose, row.message])
            if (value.isNotEmpty) Text(value),
          Text(
            [
              row.direction,
              row.actor,
              row.action,
              row.state,
              row.reason,
            ].where((s) => s.isNotEmpty).map(displayWords).join(' · '),
          ),
          if (row.sharing.isNotEmpty)
            Text('Sharing · ${displayWords(row.sharing)}'),
          if (row.rights.isNotEmpty)
            Text(row.rights.map((v) => linkRights[v]).join(' · ')),
          Text(time(row.at)),
          if (row.expires case final value?) Text('Expires ${time(value)}'),
          for (final action in row.actions)
            OutlinedButton(
              onPressed: () => decide(row, action),
              child: Text(linkActions[action]!),
            ),
        ],
      ),
    ),
  );
  Widget form() => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      const Text(
        'Only link accounts you control. No sharing starts until the other account approves.',
      ),
      const SizedBox(height: 16),
      DropdownButtonFormField<String>(
        initialValue: app,
        isExpanded: true,
        decoration: const InputDecoration(labelText: 'Other application'),
        items: [
          for (final v in linkProducts.entries)
            DropdownMenuItem(value: v.key, child: Text(v.value)),
        ],
        onChanged: (v) {
          if (v != null) {
            setState(() {
              app = v;
              rights.clear();
              forgetProof();
            });
          }
        },
      ),
      const SizedBox(height: 16),
      DropdownButtonFormField<String>(
        initialValue: via,
        isExpanded: true,
        decoration: const InputDecoration(labelText: 'Find by'),
        items: const [
          DropdownMenuItem(value: 'ownesto_id', child: Text('Ownesto ID')),
          DropdownMenuItem(value: 'email', child: Text('Email')),
          DropdownMenuItem(value: 'phone', child: Text('Phone')),
        ],
        onChanged: (v) {
          if (v != null) {
            setState(() {
              via = v;
              address.clear();
              forgetProof();
            });
          }
        },
      ),
      const SizedBox(height: 16),
      TextField(
        controller: address,
        autocorrect: false,
        keyboardType: via == 'phone'
            ? TextInputType.phone
            : via == 'email'
            ? TextInputType.emailAddress
            : TextInputType.text,
        maxLength: via == 'phone'
            ? 20
            : via == 'email'
            ? 254
            : 10,
        decoration: InputDecoration(
          labelText: via == 'phone'
              ? 'Phone with country code'
              : via == 'email'
              ? 'Contact email'
              : 'Other account ID',
        ),
        onChanged: (_) => setState(forgetProof),
      ),
      if (via != 'ownesto_id' && !confirmed) ...[
        OutlinedButton(
          onPressed: address.text.trim().isEmpty ? null : send,
          child: Text(
            challenge == null ? 'Send contact code' : 'Resend contact code',
          ),
        ),
        if (challenge != null) ...[
          TextField(
            controller: otp,
            autofillHints: const [AutofillHints.oneTimeCode],
            keyboardType: TextInputType.number,
            inputFormatters: [FilteringTextInputFormatter.digitsOnly],
            maxLength: 6,
            decoration: const InputDecoration(labelText: 'One-time code'),
          ),
          FilledButton(onPressed: verify, child: const Text('Verify code')),
        ],
      ],
      if (confirmed) const Text('Contact confirmed for this request.'),
      const SizedBox(height: 16),
      TextField(
        controller: purpose,
        maxLength: 200,
        decoration: const InputDecoration(
          labelText: 'Why link these accounts?',
        ),
      ),
      const Text('Information to share'),
      for (final right in rightsFor(app))
        CheckboxListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(linkRights[right]!),
          value: rights.contains(right),
          onChanged: (v) => setState(() {
            if (v == true) {
              rights.add(right);
            } else {
              rights.remove(right);
            }
          }),
        ),
      FilledButton(
        onPressed: rights.isEmpty || via != 'ownesto_id' && !confirmed
            ? null
            : request,
        child: const Text('Send link request'),
      ),
    ],
  );
  @override
  Widget build(BuildContext context) => PopScope(
    canPop: !busy,
    child: SafeArea(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          ListTile(
            title: const Text('Ownesto ID'),
            trailing: CloseButton(
              onPressed: busy ? null : () => Navigator.pop(context),
            ),
          ),
          if (busy) const LinearProgressIndicator(),
          if (issue != null || notice != null)
            Padding(
              padding: const EdgeInsets.all(12),
              child: Semantics(
                liveRegion: true,
                child: Text(issue?.message ?? notice!),
              ),
            ),
          Flexible(
            child: AbsorbPointer(
              absorbing: busy,
              child: ListView(
                shrinkWrap: true,
                padding: EdgeInsets.fromLTRB(
                  20,
                  8,
                  20,
                  20 + MediaQuery.viewInsetsOf(context).bottom,
                ),
                children: [
                  if (identity case final id?) ...[
                    SelectableText(
                      id.number.isEmpty ? 'ID pending' : id.number,
                      style: Theme.of(context).textTheme.headlineSmall,
                    ),
                    const Text(
                      'Your public ID cannot sign you in. Each application keeps its own sign-in.',
                    ),
                    if (!id.enabled)
                      const Text('Linking is currently unavailable.'),
                  ],
                  OutlinedButton(
                    onPressed: refresh,
                    child: const Text('Refresh account links'),
                  ),
                  if (identity?.enabled == true) ...[
                    ExpansionTile(
                      title: const Text('Confirm recent sign-in'),
                      children: [
                        SwitchListTile(
                          value: recovery,
                          title: const Text('Use recovery code'),
                          onChanged: (v) => setState(() {
                            recovery = v;
                            factor.clear();
                          }),
                        ),
                        TextField(
                          controller: factor,
                          obscureText: true,
                          decoration: const InputDecoration(
                            labelText: 'Security code',
                          ),
                        ),
                        FilledButton(
                          onPressed: stepUp,
                          child: const Text('Confirm security code'),
                        ),
                      ],
                    ),
                    Wrap(
                      spacing: 8,
                      children: [
                        for (final tab in LinkPage.values)
                          ChoiceChip(
                            label: Text(tab.label),
                            selected: !creating && page == tab,
                            onSelected: (_) => navigate(tab),
                          ),
                        ChoiceChip(
                          label: const Text('Request a link'),
                          selected: creating,
                          onSelected: (_) => navigate(null),
                        ),
                      ],
                    ),
                    const SizedBox(height: 12),
                    if (creating)
                      form()
                    else ...[
                      if (page == LinkPage.connected)
                        CheckboxListTile(
                          value: ended,
                          title: const Text('Include ended links'),
                          onChanged: (v) {
                            ended = v == true;
                            pages.clear();
                            load();
                          },
                        ),
                      if (rows?.isEmpty == true) const Text('No records here.'),
                      for (final r in rows ?? const <LinkedItem>[]) item(r),
                      if (pages.isNotEmpty)
                        TextButton(
                          onPressed: () {
                            pages.removeLast();
                            load();
                          },
                          child: const Text('Previous'),
                        ),
                      if (next != null)
                        TextButton(
                          onPressed: () {
                            pages.add(next!);
                            load();
                          },
                          child: const Text('Next'),
                        ),
                    ],
                  ],
                ],
              ),
            ),
          ),
        ],
      ),
    ),
  );
}
