import 'dart:convert';
import 'package:flutter/material.dart';
import 'gateway.dart';
import 'security_proof.dart';
import 'portfolio_home.dart';
import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'models.dart';
import 'session_controller.dart';

class PrivacyScreen extends StatefulWidget {
  const PrivacyScreen({
    super.key,
    required this.session,
    required this.api,
    this.picking,
  });
  final Gateway api;
  final ValueChanged<bool>? picking;
  final SessionController session;
  @override
  State<PrivacyScreen> createState() => _PrivacyScreenState();
}

class _PrivacyScreenState extends State<PrivacyScreen> {
  final scroll = ScrollController();
  final details = TextEditingController();
  late final Workspace? workspace = widget.session.current;
  bool get active =>
      mounted && widget.session.signedIn && widget.session.current == workspace;
  Gateway get api => widget.api;
  bool masked = false, busy = false, checked = false, proof = false;
  String? error, message, intent, last;
  String view = 'requests', type = 'ACCESS', purpose = '';
  DateTime? expiry;
  List<PrivacyRecord> records = [];
  List<PrivacyChoice> choices = [];
  PrivacyRecord? current;
  SavedReport? report;
  CancelToken? transfer;
  PrivacyChoice? get previous =>
      choices.where((v) => v.purpose == purpose).firstOrNull;
  bool get withdrawing => previous?.decision == 'GRANTED';
  @override
  void initState() {
    super.initState();
    widget.session.addListener(check);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) requests();
    });
  }

  void check() {
    if (!mounted || active || masked) return;
    masked = true;
    transfer?.cancel();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) Navigator.of(context).maybePop();
    });
  }

  @override
  void dispose() {
    widget.session.removeListener(check);
    transfer?.cancel();
    details.dispose();
    scroll.dispose();
    super.dispose();
  }

  void reset(String next) {
    view = next;
    error = message = null;
    report = null;
    expiry = null;
    checked = proof = false;
    details.clear();
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  String keyFor(Object payload) {
    final digest = jsonEncode(payload);
    if (last != digest) {
      last = digest;
      intent = api.newIntent();
    }
    return intent!;
  }

  Future<T> account<T>(Future<T> Function(Session) action) async {
    if (!active || masked) throw Problem.denied;
    final result = await widget.session.canonicalRequest(action);
    if (!active || result == null) {
      throw widget.session.problem ?? Problem.denied;
    }
    return result;
  }

  Future<void> run(Future<void> Function() task) async {
    if (!active || masked || busy) return;
    setState(() {
      busy = true;
      error = message = null;
    });
    try {
      await widget.session.waitUntilIdle();
      if (!active) return;
      await task();
    } catch (e) {
      if (!active) return;
      if (e == Problem.stepUp) {
        proof = true;
      }
      if (e == Problem.denied || e == Problem.revoked) {
        reset('requests');
        current = null;
        records = [];
        choices = [];
      }
      error = e is Problem ? e.message : 'Check the request and retry.';
    } finally {
      if (active) {
        setState(() => busy = false);
        if (scroll.hasClients) scroll.jumpTo(0);
      }
    }
  }

  Future<void> preferences() => run(() async {
    choices = await account(api.privacyPreferences);
    reset('choices');
  });
  Future<void> requests() => run(() async {
    records = await account(api.privacyRequests);
    reset('requests');
  });
  Future<void> read(PrivacyRecord r) => run(() async {
    current = await account((s) => api.privacyRequest(s, r.id));
    reset('case');
  });
  Future<void> confirm(String method, String code, String? challenge) =>
      run(() async {
        final ok = await account(
          (s) => api.confirmAccountProof(s, method, code, challenge: challenge),
        );
        if (!ok) throw Problem.denied;
        proof = false;
        message = 'Security confirmed. Select Verify requester again.';
      });
  Future<void> submit() => run(() async {
    if (view == 'decision') {
      if (!checked) return;
      final key = keyFor([
        purpose,
        previous?.made,
        expiry?.toIso8601String(),
        noticeVersion,
      ]);
      final result = await account(
        (s) => api.changePrivacy(s, purpose, previous, expiry, key),
      );
      choices = [...choices.where((v) => v.purpose != purpose), result];
      reset('choices');
      message = '${displayWords(purpose)} · ${displayWords(result.decision)}';
    } else if (view == 'new') {
      if (!checked) return;
      final info = details.text.trim();
      final key = keyFor([type, info]);
      current = await account((s) => api.openPrivacy(s, type, info, key));
      reset('case');
    } else if (view == 'case' && current?.status == 'SUBMITTED' && !proof) {
      final row = current!, key = keyFor([row.id, row.version]);
      current = await account((s) => api.verifyPrivacy(s, row, key));
      reset('case');
    }
    last = intent = null;
  });
  Future<void> export() => run(() async {
    report = null;
    report = await account((s) => api.privacyReport(s, current!));
  });
  Future<void> download() => run(() async {
    final token = CancelToken();
    transfer = token;
    try {
      final bytes = await account((s) => api.reportFile(s, report!, token));
      if (!active || token.isCancelled) return;
      widget.picking?.call(true);
      try {
        final result = await FilePicker.saveFile(
          fileName: 'Ownesto-private.pdf',
          bytes: bytes,
          mimeType: 'application/pdf',
        );
        message = result == null
            ? 'Save cancelled.'
            : 'PDF saved to the selected location.';
      } finally {
        widget.picking?.call(false);
      }
    } finally {
      transfer = null;
    }
  });
  Future<void> expires() async {
    final today = DateTime.now();
    final d = await showDatePicker(
      context: context,
      firstDate: today,
      lastDate: DateTime(today.year + 100),
    );
    if (!mounted || !active || d == null) return;
    final t = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.now(),
    );
    if (active && t != null) {
      setState(
        () => expiry = DateTime(d.year, d.month, d.day, t.hour, t.minute),
      );
    }
  }

  Widget button(String label, VoidCallback action) =>
      OutlinedButton(onPressed: busy ? null : action, child: Text(label));
  Widget heading(String label) =>
      Text(label, style: Theme.of(context).textTheme.titleLarge);
  String local(String value) =>
      DateTime.parse(value).toLocal().toString().split('.').first;
  Widget acknowledge(String label) => CheckboxListTile(
    value: checked,
    title: Text(label),
    onChanged: busy ? null : (v) => setState(() => checked = v!),
  );
  List<Widget> choiceList() => [
    if (!noticeAvailable)
      const Text(
        'The current privacy notice is unavailable. You can still withdraw existing consent.',
      ),
    for (final name in privacyPurposes) choice(name),
  ];
  Widget choice(String name) {
    final record = choices.where((v) => v.purpose == name).firstOrNull;
    return ListTile(
      contentPadding: EdgeInsets.zero,
      title: Text(displayWords(name)),
      subtitle: Text(
        record == null
            ? 'No decision recorded'
            : [
                displayWords(record.decision),
                local(record.made),
                'Notice ${record.version}',
                if (record.raw['expires_at'] != null)
                  'Expiry · ${local(record.raw["expires_at"])}',
              ].join('\n'),
      ),
      trailing: noticeAvailable || record?.decision == 'GRANTED'
          ? const Icon(Icons.chevron_right)
          : null,
      onTap: busy || !noticeAvailable && record?.decision != 'GRANTED'
          ? null
          : () => setState(() {
              reset('decision');
              purpose = name;
            }),
    );
  }

  List<Widget> decision() => [
    heading(
      '${withdrawing ? "Withdraw" : "Grant"} consent · ${displayWords(purpose)}',
    ),
    if (withdrawing)
      Text(
        'Withdraw the decision recorded against notice ${previous!.version}. This does not delete existing records.',
      )
    else if (noticeAvailable) ...[
      Text('Privacy notice · $noticeVersion'),
      const SelectableText(privacyNotice),
      button(
        expiry == null ? 'Optional expiry in local time' : 'Expiry · $expiry',
        expires,
      ),
      if (expiry != null)
        button('Remove expiry', () => setState(() => expiry = null)),
    ],
    acknowledge('I confirm this privacy choice for the selected purpose'),
    FilledButton(
      onPressed: busy || !checked || !withdrawing && !noticeAvailable
          ? null
          : submit,
      child: Text(withdrawing ? 'Confirm withdrawal' : 'Confirm consent'),
    ),
  ];
  List<Widget> create() => [
    DropdownButtonFormField<String>(
      decoration: const InputDecoration(labelText: 'Request type'),
      initialValue: type,
      isExpanded: true,
      items: [
        for (final k in privacyTypes)
          DropdownMenuItem(value: k, child: Text(displayWords(k))),
      ],
      onChanged: busy
          ? null
          : (v) => setState(() {
              type = v!;
              checked = false;
            }),
    ),
    Text(
      type == 'DELETION'
          ? 'Deletion requires review. Some records may be retained, and this request does not close your account immediately.'
          : 'The service may ask you to verify your identity before processing.',
    ),
    TextField(
      decoration: const InputDecoration(labelText: 'Request details'),
      controller: details,
      maxLength: 4000,
      maxLines: 5,
      enabled: !busy,
    ),
    const Text(
      'Leave out verification codes, identity documents and bank details.',
    ),
    acknowledge('I confirm this ${displayWords(type).toLowerCase()} request'),
    FilledButton(
      onPressed: busy || !checked ? null : submit,
      child: const Text('Submit data request'),
    ),
  ];
  List<Widget> detail(PrivacyRecord r) => [
    heading('${displayWords(r.type)} · ${displayWords(r.status)}'),
    Text('Reference · ${r.id}'),
    Text('Submitted · ${local(r.raw["created_at"])}'),
    Text('Due · ${local(r.raw["due_at"])}'),
    if (r.raw['verified_at'] != null)
      Text('Requester confirmed · ${local(r.raw["verified_at"])}'),
    if (r.raw['details'] != null) Text(r.raw['details']),
    if (r.raw['decision_reason'] != null) Text(r.raw['decision_reason']),
    if (r.raw['decided_at'] != null)
      Text('Decision · ${local(r.raw["decided_at"])}'),
    if (r.raw['retained_categories'].isNotEmpty)
      Text(
        'Retained records · ${(r.raw["retained_categories"] as List).cast<String>().map(displayWords).join(", ")}',
      ),
    if (r.status == 'SUBMITTED' && !proof) button('Verify requester', submit),
    if (proof)
      SecurityProof(
        session: widget.session,
        api: api,
        busy: busy,
        confirm: confirm,
      ),
    button('Refresh data request', () => read(r)),
    if (r.raw['report_id'] != null) button('Check private export', export),
    if (report != null)
      Text('Private export · ${displayWords(report!.status)}'),
    if (report?.available == true) ...[
      const Text(
        'This PDF contains private information. Choose a secure location.',
      ),
      button('Save private PDF', download),
    ],
  ];
  @override
  Widget build(BuildContext context) {
    if (!active || masked) return const SizedBox.shrink();
    final content = <Widget>[
      const Text(
        'Personal owner account · Your privacy choices and data requests',
      ),
      Wrap(
        spacing: 8,
        children: [
          button('Privacy choices', preferences),
          button('Data requests', requests),
        ],
      ),
      if (busy) const LinearProgressIndicator(),
      if (error != null || message != null)
        Semantics(liveRegion: true, child: Text(error ?? message!)),
      if (view == 'choices')
        ...choiceList()
      else if (view == 'decision')
        ...decision()
      else if (view == 'new')
        ...create()
      else if (view == 'case' && current != null)
        ...detail(current!)
      else ...[
        FilledButton(
          onPressed: busy
              ? null
              : () => setState(() {
                  reset('new');
                  type = 'ACCESS';
                }),
          child: const Text('New data request'),
        ),
        if (records.isEmpty && !busy && error == null)
          const Text('No data requests on this account.'),
        for (final r in records)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text('${displayWords(r.type)} · ${displayWords(r.status)}'),
            subtitle: Text(local(r.raw['created_at'])),
            trailing: const Icon(Icons.chevron_right),
            onTap: busy ? null : () => read(r),
          ),
      ],
    ];
    return Scaffold(
      appBar: AppBar(title: const Text('Privacy')),
      body: SafeArea(
        child: ListView.separated(
          controller: scroll,
          padding: const EdgeInsets.all(20),
          itemCount: content.length,
          itemBuilder: (_, i) => content[i],
          separatorBuilder: (_, _) => const SizedBox(height: 12),
        ),
      ),
    );
  }
}
