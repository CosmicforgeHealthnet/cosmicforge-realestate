import 'dart:convert';
import 'package:flutter/material.dart';
import 'gateway.dart';
import 'models.dart';
import 'portfolio_home.dart';
import 'session_controller.dart';

class TeamDirectory extends StatefulWidget {
  const TeamDirectory({
    super.key,
    required this.session,
    required this.api,
    required this.workspace,
    this.back,
  });
  final SessionController session;
  final Gateway api;
  final TeamContext workspace;
  final VoidCallback? back;

  @override
  State<TeamDirectory> createState() => _TeamState();
}

class _TeamState extends State<TeamDirectory> {
  TeamSection section = TeamSection.staff;
  int offset = 0;
  bool busy = false;
  String? notice;
  TeamPage? page;
  TeamRecord? selected;
  final email = TextEditingController(),
      reason = TextEditingController(),
      approval = TextEditingController(),
      code = TextEditingController();
  String search = '';
  final grants = <String>{};
  bool inherit = false, proof = false, recovery = false;
  String? intent, fingerprint;
  bool get inviting => section == TeamSection.roles;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  @override
  void dispose() {
    for (final field in [email, reason, approval, code]) {
      field.dispose();
    }
    super.dispose();
  }

  Future<T?> request<T>(Future<T> Function(Session) action) async {
    if (busy || widget.session.current?.id != widget.workspace.workspace?.id) {
      return null;
    }
    setState(() {
      busy = true;
      notice = null;
    });
    try {
      final result = await widget.session.canonicalRequest(action);
      if (!mounted ||
          widget.session.current?.id != widget.workspace.workspace?.id) {
        return null;
      }
      return result;
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  void clear() {
    for (final field in [email, reason, approval, code]) {
      field.clear();
    }
    selected = null;
    notice = null;
    search = '';
    grants.clear();
    inherit = false;
    proof = false;
    recovery = false;
    intent = null;
    fingerprint = null;
  }

  Future<void> load({TeamSection? target, int? start}) async {
    if (busy) return;
    setState(() {
      clear();
      page = null;
      section = target ?? section;
      offset = start ?? offset;
    });
    final next = await request(
      (s) => widget.api.team(s, widget.workspace, section, offset),
    );
    if (mounted) setState(() => page = next);
  }

  Future<void> submit() async {
    final record = selected!;
    final why = reason.text.trim();
    final address = email.text.trim();
    final reference = approval.text.trim();
    if (why.length < 3) {
      setState(() => notice = 'Enter a reason of at least three characters.');
      return;
    }
    if (inviting &&
        (!RegExp(r'^[^@\s]+@[^@\s]+\.[^@\s]+$').hasMatch(address) ||
            grants.isEmpty)) {
      setState(
        () =>
            notice = 'Enter a valid email and choose at least one permission.',
      );
      return;
    }
    if (reference.isNotEmpty && !uuidV7.hasMatch(reference)) {
      setState(() => notice = 'Check the approval reference.');
      return;
    }
    final signature = jsonEncode([
      record.id,
      why,
      address,
      reference,
      inherit,
      grants.toList(),
    ]);
    if (fingerprint != signature) {
      fingerprint = signature;
      intent = widget.api.newIntent();
    }
    String message;
    if (inviting) {
      final status = await request(
        (s) => widget.api.inviteWorker(
          s,
          widget.workspace,
          record,
          grants.toList(),
          address,
          why,
          inherit,
          reference.isEmpty ? null : reference,
          intent!,
        ),
      );
      if (status == null) return;
      message = 'Invitation created. Notification · ${displayWords(status)}';
    } else {
      final revoked = await request(
        (s) => widget.api.revokeInvitation(
          s,
          widget.workspace,
          record.id,
          why,
          intent!,
        ),
      );
      if (revoked != true) return;
      message = 'Invitation revoked.';
    }
    if (!mounted) return;
    await load(target: TeamSection.invitations, start: 0);
    if (mounted) setState(() => notice = message);
  }

  Future<void> confirm() async {
    final text = code.text.trim();
    code.clear();
    if (text.isEmpty) return;
    final result = await request(
      (s) => widget.api.confirmAccountProof(
        s,
        recovery ? 'RECOVERY_CODE' : 'TOTP',
        text,
      ),
    );
    if (result == true && mounted) {
      setState(() {
        proof = false;
        notice =
            'Security check confirmed. Review the details before submitting.';
      });
    }
  }

  Widget edit(String label, TextEditingController field, int max) => TextField(
    enabled: !busy,
    controller: field,
    maxLength: max,
    autocorrect: false,
    enableSuggestions: false,
    keyboardType: field == email
        ? TextInputType.emailAddress
        : TextInputType.text,
    decoration: InputDecoration(labelText: label),
  );

  List<Widget> decision(TeamRecord row) => [
    Text(
      inviting
          ? 'Invite an employee · ${row.title}'
          : 'Revoke the invitation for ${row.title}?',
      style: Theme.of(context).textTheme.titleLarge,
    ),
    const SizedBox(height: 14),
    if (inviting) ...[
      edit('Employee email', email, 254),
      const Text('Select only the permissions needed at company level.'),
      TextField(
        enabled: !busy,
        onChanged: (v) => setState(() => search = v.toLowerCase()),
        decoration: const InputDecoration(
          labelText: 'Filter permissions',
          prefixIcon: Icon(Icons.search),
        ),
      ),
      Text('${grants.length} selected'),
      for (final capability in row.permissions.where(
        (v) => v.toLowerCase().contains(search),
      ))
        CheckboxListTile(
          value: grants.contains(capability),
          title: Text(capability.replaceAll('_', ' ').replaceAll(':', ' · ')),
          onChanged:
              busy || (!grants.contains(capability) && grants.length >= 100)
              ? null
              : (v) => setState(() {
                  if (v == true) {
                    grants.add(capability);
                  } else {
                    grants.remove(capability);
                  }
                }),
        ),
      CheckboxListTile(
        value: inherit,
        title: const Text('Extend these permissions to subordinate scopes'),
        onChanged: busy ? null : (v) => setState(() => inherit = v!),
      ),
      if (widget.workspace.workspace != null)
        const Text(
          'Active companies require a completed independent approval for this exact invitation.',
        ),
      edit('Approval reference (if required)', approval, 36),
      if (grants.isNotEmpty)
        Text('Selected permissions · ${grants.join(", ")}'),
    ] else
      const Text(
        'The employee will no longer be able to join using this invitation.',
      ),
    edit('Reason for this access decision', reason, 2000),
    FilledButton(
      onPressed: busy ? null : submit,
      child: Text(inviting ? 'Send staff invitation' : 'Confirm revocation'),
    ),
    TextButton(
      onPressed: busy ? null : () => setState(clear),
      child: const Text('Cancel'),
    ),
    if (proof) ...[
      CheckboxListTile(
        value: recovery,
        title: const Text('Use a recovery code'),
        onChanged: busy
            ? null
            : (v) => setState(() {
                recovery = v!;
                code.clear();
              }),
      ),
      edit(
        recovery ? 'Recovery code' : 'One-time code',
        code,
        recovery ? 100 : 6,
      ),
      OutlinedButton(
        onPressed: busy ? null : confirm,
        child: const Text('Confirm security code'),
      ),
    ] else
      TextButton(
        onPressed: busy ? null : () => setState(() => proof = true),
        child: const Text('Confirm recent sign-in'),
      ),
  ];

  Widget record(TeamRecord row) {
    final canInvite =
        inviting && row.status == 'ACTIVE' && row.permissions.isNotEmpty;
    final canRevoke =
        section == TeamSection.invitations && row.status == 'PENDING';
    return Card(
      child: ExpansionTile(
        title: Text(row.title),
        subtitle: Text('${displayWords(row.status)} · ${row.subtitle}'),
        childrenPadding: const EdgeInsets.fromLTRB(16, 0, 16, 12),
        expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (canInvite || canRevoke)
            OutlinedButton(
              onPressed: busy
                  ? null
                  : () => setState(() {
                      clear();
                      selected = row;
                    }),
              child: Text(
                canInvite ? 'Invite as ${row.title}' : 'Revoke invitation',
              ),
            ),
          if (row.permissions.isEmpty && !canRevoke)
            Text(
              section == TeamSection.invitations
                  ? 'This invitation is no longer pending.'
                  : 'No permissions reported.',
            ),
          for (final permission in row.permissions) Text(permission),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) => ListView(
    key: ValueKey([section.name, offset, selected?.id].join('/')),
    padding: const EdgeInsets.all(20),
    children: [
      Text(
        'Team and access',
        style: Theme.of(context).textTheme.headlineMedium,
      ),
      Text(widget.workspace.title),
      if (widget.back != null)
        TextButton(
          onPressed: busy ? null : widget.back,
          child: const Text("Back to verification"),
        ),
      if (busy) const LinearProgressIndicator(),
      if (notice != null) Semantics(liveRegion: true, child: Text(notice!)),
      const SizedBox(height: 14),
      if (selected case final member?)
        ...decision(member)
      else ...[
        Wrap(
          spacing: 8,
          children: [
            for (final item in TeamSection.values)
              ChoiceChip(
                label: Text(item.label),
                selected: section == item,
                onSelected: busy ? null : (_) => load(target: item, start: 0),
              ),
          ],
        ),
        if (section == TeamSection.staff)
          OutlinedButton(
            onPressed: busy
                ? null
                : () => load(target: TeamSection.roles, start: 0),
            child: const Text('Choose a role to invite staff'),
          ),
        if (page case final result?) ...[
          if (result.rows.isEmpty)
            const Text('No visible records on this page.'),
          for (final item in result.rows) record(item),
          Wrap(
            alignment: WrapAlignment.spaceBetween,
            children: [
              TextButton(
                onPressed: busy || offset == 0
                    ? null
                    : () => load(start: offset - 20),
                child: const Text('Previous'),
              ),
              TextButton(
                onPressed: busy || result.next == null
                    ? null
                    : () => load(start: result.next),
                child: const Text('Next'),
              ),
            ],
          ),
        ],
        OutlinedButton(
          onPressed: busy ? null : () => load(),
          child: const Text('Reload team'),
        ),
      ],
    ],
  );
}
