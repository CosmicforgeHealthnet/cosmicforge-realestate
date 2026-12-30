import 'dart:convert';
import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:intl/intl.dart';

import 'gateway.dart';
import 'evidence_review.dart';
import 'models.dart';

class AccountRecovery extends StatefulWidget {
  const AccountRecovery({
    super.key,
    required this.api,
    required this.storage,
    required this.picking,
    required this.exit,
  });
  final Gateway api;
  final FlutterSecureStorage storage;
  final ValueChanged<bool> picking;
  final VoidCallback exit;
  @override
  State<AccountRecovery> createState() => _RecoveryState();
}

class _RecoveryState extends State<AccountRecovery> {
  static const storageKey = 'ownesto.recovery.v1';
  final previous = TextEditingController(),
      contact = TextEditingController(),
      name = TextEditingController(),
      code = TextEditingController();
  String? challenge, problem, warning;
  bool busy = false, notice = false, confirm = false, remember = false;
  RecoveryTicket? ticket;
  RecoveryStatus? review;
  final pending = <String, String>{};
  final sent = <String>{};
  CancelToken? transfer;
  double progress = 0;

  @override
  void dispose() {
    transfer?.cancel();
    for (final field in [previous, contact, name, code]) {
      field.dispose();
    }
    super.dispose();
  }

  Future<void> run(Future<void> Function() task) async {
    if (busy) return;
    setState(() {
      busy = true;
      problem = null;
    });
    try {
      await task();
    } on Problem catch (e) {
      if (mounted && transfer?.isCancelled != true) problem = e.message;
    } catch (_) {
      if (mounted) {
        problem =
            'Could not finish this step. Check your connection and file access, then try again.';
      }
    } finally {
      if (mounted) {
        setState(() {
          busy = false;
          transfer = null;
        });
      }
    }
  }

  // Never save contacts, OTPs, names, document bytes or signed URLs.
  Future<void> store() async {
    if (!remember) return;
    final storage = widget.storage;
    try {
      if (ticket == null) {
        await storage.delete(key: storageKey);
      } else {
        await storage.write(
          key: storageKey,
          value: jsonEncode({
            'token': ticket!.token,
            'evidence': ticket!.evidence,
            'sent': sent.toList(),
            'pending': pending,
          }),
        );
      }
      warning = null;
    } catch (_) {
      warning =
          'Secure storage could not be updated. Keep this page open or remove the saved request before leaving.';
    }
  }

  Future<void> resume() async {
    final raw = await widget.storage.read(key: storageKey);
    if (!mounted) return;
    if (raw == null) {
      problem = 'No recovery request is saved on this device.';
      return;
    }
    final saved = jsonDecode(raw) as Map<String, dynamic>;
    final evidence = (saved['evidence'] as List).cast<String>();
    if (evidence.isEmpty || !evidence.every(recoveryLabels.containsKey)) {
      throw Problem.contract;
    }
    final token = saved['token'] as String;
    final state = await widget.api.recoveryStatus(token);
    if (!mounted) return;
    remember = true;
    ticket = (token: token, evidence: evidence);
    sent.addAll((saved['sent'] as List).cast<String>());
    pending.addAll(Map<String, String>.from(saved['pending'] as Map));
    await apply(state);
  }

  Future<void> apply(RecoveryStatus state) async {
    if (!mounted) return;
    if (state.status == 'EVIDENCE_NEEDED') {
      review = null;
      return;
    }
    review = state;
    if (!{'IN_REVIEW', 'APPROVED'}.contains(state.status)) {
      ticket = null;
      await store();
    }
  }

  Future<void> start() async {
    if (previous.text.trim().toLowerCase() ==
        contact.text.trim().toLowerCase()) {
      problem = 'Use a different email or phone you can access.';
      return;
    }
    challenge = await widget.api.recoverContact(previous.text, contact.text);
  }

  Future<void> verify() async {
    final otp = code.text.trim();
    if (otp.length != 6) throw Problem.challenge;
    code.clear();
    final proof = await widget.api.proveContact(challenge!, otp);
    if (!mounted) return;
    previous.clear();
    contact.clear();
    ticket = proof;
    challenge = null;
    await store();
  }

  Future<void> upload(String kind) async {
    final token = ticket!.token;
    if (!pending.containsKey(kind)) {
      final file = await pickProof(widget.picking, () => mounted);
      if (!mounted || file == null) return;
      setState(() {
        transfer = CancelToken();
        progress = 0;
      });
      sent.remove(kind);
      await store();
      if (!mounted) return;
      final id = await widget.api.sendRecoveryFile(
        token,
        kind,
        file,
        transfer!,
        (count, total) {
          if (mounted && total > 0) setState(() => progress = count / total);
        },
      );
      if (!mounted) return;
      pending[kind] = id;
      await store();
      if (!mounted || transfer!.isCancelled) return;
      setState(() => transfer = null);
    }
    await widget.api.registerRecoveryFile(token, pending[kind]!);
    if (!mounted) return;
    sent.add(kind);
    pending.remove(kind);
    await store();
  }

  Future<void> cancel() async {
    if (notice && code.text.trim().isEmpty) throw Problem.invalid;
    await widget.api.stopRecovery(
      token: ticket?.token,
      notice: notice ? code.text.trim() : null,
    );
    if (!mounted) return;
    code.clear();
    confirm = false;
    notice = false;
    await apply((status: 'CANCELLED', ready: null));
  }

  Widget action(
    String label,
    Future<void> Function() task, {
    bool enabled = true,
  }) => FilledButton(
    onPressed: busy || !enabled ? null : () => run(task),
    child: Text(label),
  );
  Widget secondary(String label, VoidCallback task) =>
      TextButton(onPressed: busy ? null : task, child: Text(label));
  Widget field(
    String label,
    TextEditingController controller, {
    bool otp = false,
    int max = 254,
  }) => Padding(
    padding: const EdgeInsets.only(top: 12),
    child: TextField(
      controller: controller,
      enabled: !busy,
      maxLength: otp ? 6 : max,
      autocorrect: false,
      enableSuggestions: false,
      keyboardType: otp ? TextInputType.number : TextInputType.text,
      inputFormatters: otp ? [FilteringTextInputFormatter.digitsOnly] : null,
      autofillHints: otp ? const [AutofillHints.oneTimeCode] : null,
      decoration: InputDecoration(labelText: label),
    ),
  );

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return ListView(
      padding: const EdgeInsets.all(22),
      children: [
        Text('Recover your account', style: theme.textTheme.headlineMedium),
        const SizedBox(height: 14),
        if (busy)
          LinearProgressIndicator(value: transfer == null ? null : progress),
        if (problem != null)
          Semantics(
            liveRegion: true,
            child: Text(
              problem!,
              style: TextStyle(color: theme.colorScheme.error),
            ),
          ),
        if (warning != null) Text(warning!),
        if (confirm) ...[
          const Text(
            'Stop this request? You’ll need to start again to recover access.',
          ),
          action('Confirm cancellation', cancel),
          secondary('Keep request', () => setState(() => confirm = false)),
        ] else if (notice) ...[
          field('Cancellation code from the notice', code, max: 60),
          action('Cancel this recovery', () async {
            if (code.text.trim().isEmpty) throw Problem.invalid;
            confirm = true;
          }),
        ] else if (review case final state?) ...[
          Semantics(
            liveRegion: true,
            child: Text(
              recoveryStates[state.status]!,
              style: theme.textTheme.titleLarge,
            ),
          ),
          if (state.ready case final date?)
            Text(
              'Scheduled for ${DateFormat.yMMMd().add_jm().format(date)} on this device.',
            ),
          if (ticket != null)
            action(
              'Check status',
              () async => apply(await widget.api.recoveryStatus(ticket!.token)),
            ),
        ] else if (ticket case final current?) ...[
          const Text(
            'Upload both documents for a private review. Use PDF, JPEG or PNG files up to 15 MB each.',
          ),
          for (final kind in current.evidence)
            Card(
              child: ListTile(
                title: Text(recoveryLabels[kind]!),
                subtitle: Text(
                  pending.containsKey(kind)
                      ? 'Retry file confirmation'
                      : sent.contains(kind)
                      ? 'Uploaded for scanning · Tap to replace'
                      : 'Select a file',
                ),
                trailing: Icon(
                  sent.contains(kind)
                      ? Icons.check_circle_outline
                      : Icons.upload_file,
                ),
                onTap: busy ? null : () => run(() => upload(kind)),
              ),
            ),
          if (transfer != null)
            TextButton(
              onPressed: () => transfer?.cancel(),
              child: const Text('Cancel upload'),
            ),
          field('Full name on your identity document', name, max: 120),
          action('Submit for review', () async {
            final value = name.text.trim();
            if (value.length < 2) throw Problem.invalid;
            await apply(
              await widget.api.recoveryStatus(current.token, submitName: value),
            );
            if (mounted) name.clear();
          }, enabled: current.evidence.every(sent.contains)),
          secondary(
            'Check current status',
            () => run(
              () async => apply(await widget.api.recoveryStatus(current.token)),
            ),
          ),
        ] else if (challenge != null) ...[
          const Text('Enter the one-time code sent to the new contact.'),
          field('One-time code', code, otp: true),
          CheckboxListTile(
            value: remember,
            onChanged: busy ? null : (v) => setState(() => remember = v!),
            title: const Text('Save this request securely on this device'),
            subtitle: const Text(
              'You can resume from sign-in. This replaces any previous saved recovery. Only use a private device.',
            ),
          ),
          action('Verify code', verify),
          secondary('Send a new code', () => run(start)),
          secondary(
            'Change contact',
            () => setState(() {
              challenge = null;
              code.clear();
            }),
          ),
        ] else ...[
          const Text(
            'Verify a new email or phone, then provide evidence for an identity review. Include the country code for phone numbers.',
          ),
          field('Previous email or phone', previous),
          field('Email or phone you can access', contact),
          action('Send verification code', start),
          secondary('Resume saved recovery', () => run(resume)),
          secondary(
            'I have a cancellation code',
            () => setState(() => notice = true),
          ),
        ],
        if (ticket != null && !confirm)
          secondary(
            'Cancel recovery request',
            () => setState(() => confirm = true),
          ),
        if (remember && (ticket != null || warning != null))
          secondary(
            'Remove saved request from this device',
            () => run(() async {
              await widget.storage.delete(key: storageKey);
              remember = false;
              warning = null;
            }),
          ),
        secondary('Back to sign-in', widget.exit),
      ],
    );
  }
}
