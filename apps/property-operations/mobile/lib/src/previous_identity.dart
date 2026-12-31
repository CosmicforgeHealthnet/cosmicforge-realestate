import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'gateway.dart';
import 'security_proof.dart';
import 'models.dart';
import 'session_controller.dart';

enum _Stage { account, email, verify, factor, done }

class PreviousIdentity extends StatefulWidget {
  const PreviousIdentity({
    super.key,
    required this.controller,
    required this.api,
  });
  final SessionController controller;
  final Gateway api;

  @override
  State<PreviousIdentity> createState() => _PreviousIdentityState();
}

class _PreviousIdentityState extends State<PreviousIdentity> {
  final form = GlobalKey<FormState>();
  final email = TextEditingController(), code = TextEditingController();
  _Stage stage = _Stage.account;
  bool busy = false, consent = false;
  String method = 'TOTP';
  String? challenge;
  CompanyFactor? factor;
  Problem? error;
  static const labels = {
    'TOTP': 'Authenticator app',
    'EMAIL': 'Email',
    'SMS': 'Text message',
    'RECOVERY_CODE': 'Recovery code',
  };

  @override
  void dispose() {
    email.dispose();
    code.dispose();
    super.dispose();
  }

  Future<void> currentAccount(
    String method,
    String proof,
    String? challengeId,
  ) async {
    if (busy || stage != _Stage.account) return;
    setState(() {
      busy = true;
      error = null;
    });
    final valid = await widget.controller.canonicalRequest(
      (s) => widget.api.confirmAccountProof(
        s,
        method,
        proof,
        challenge: challengeId,
      ),
    );
    if (!mounted) return;
    setState(() {
      busy = false;
      if (valid == true) {
        stage = _Stage.email;
      } else {
        error = widget.controller.problem ?? Problem.invalid;
      }
    });
  }

  Future<void> submit({bool resend = false}) async {
    if (busy || (!resend && !form.currentState!.validate())) return;
    if (!resend &&
        (stage == _Stage.verify || stage == _Stage.factor) &&
        !consent) {
      return;
    }
    final proof = code.text.trim();
    code.clear();
    setState(() {
      busy = true;
      error = null;
    });
    final controller = widget.controller;
    final api = widget.api;
    try {
      if (stage == _Stage.email || resend) {
        final target = email.text.trim();
        final id = await controller.canonicalRequest(
          (s) => api.startLink(s, target),
        );
        if (id == null) {
          error = controller.problem ?? Problem.unavailable;
        } else {
          consent = false;
          challenge = id;
          stage = _Stage.verify;
          method = 'EMAIL';
        }
      } else {
        final result = await controller.canonicalRequest(
          (s) => api.confirmLink(
            s,
            consent: consent,
            code: proof,
            challenge: challenge,
            factor: factor,
            method: factor == null ? null : method,
          ),
        );
        if (!mounted) return;
        if (result is IdentityLinked) {
          challenge = null;
          factor = null;
          email.clear();
          stage = _Stage.done;
        } else if (result is CompanyFactor) {
          challenge = null;
          factor = result;
          method = result.methods.first;
          stage = _Stage.factor;
        } else {
          error = controller.problem ?? Problem.invalid;
        }
      }
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final recovery = method == 'RECOVERY_CODE';
    final done = stage == _Stage.done;
    final allowed = stage != _Stage.verify || consent;
    return PopScope(
      canPop: !busy,
      child: SafeArea(
        child: SingleChildScrollView(
          padding: EdgeInsets.fromLTRB(
            24,
            24,
            24,
            24 + MediaQuery.viewInsetsOf(context).bottom,
          ),
          child: Form(
            key: form,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text(
                  'Previous company identity',
                  style: Theme.of(context).textTheme.headlineSmall,
                ),
                const SizedBox(height: 12),
                Semantics(
                  liveRegion: true,
                  child: Text(switch (stage) {
                    _Stage.account =>
                      'First confirm your current Ownesto account.',
                    _Stage.email =>
                      'Enter the email you previously used for company work.',
                    _Stage.verify =>
                      'If the address is eligible, look for a code in the company inbox.',
                    _Stage.factor =>
                      'Confirm the security code for your previous company identity.',
                    _Stage.done =>
                      'Identity linked. Open the workspace selector to see your memberships.',
                  }),
                ),
                const SizedBox(height: 18),
                if (stage == _Stage.email)
                  TextFormField(
                    controller: email,
                    enabled: !busy,
                    keyboardType: TextInputType.emailAddress,
                    autocorrect: false,
                    maxLength: 254,
                    decoration: const InputDecoration(
                      labelText: 'Previous company email',
                    ),
                    validator: (v) =>
                        RegExp(
                          r'^[^@\s]+@[^@\s]+\.[^@\s]+$',
                        ).hasMatch(v?.trim() ?? '')
                        ? null
                        : 'Enter a valid email address.',
                  ),
                if (stage == _Stage.verify)
                  CheckboxListTile(
                    contentPadding: EdgeInsets.zero,
                    value: consent,
                    onChanged: busy
                        ? null
                        : (v) => setState(() {
                            consent = v ?? false;
                            code.clear();
                          }),
                    title: Text(
                      'I authorise Ownesto to link the identity for ${email.text.trim()} to this account.',
                    ),
                  ),
                if (stage == _Stage.account)
                  SecurityProof(
                    session: widget.controller,
                    api: widget.api,
                    busy: busy,
                    confirm: currentAccount,
                    action: 'Confirm current account',
                    otpLabel: 'One-time code',
                  ),
                if (stage == _Stage.factor)
                  DropdownButtonFormField<String>(
                    key: ValueKey(stage),
                    initialValue: method,
                    decoration: const InputDecoration(
                      labelText: 'Security method',
                    ),
                    items: [
                      for (final item
                          in factor?.methods ?? ['TOTP', 'RECOVERY_CODE'])
                        DropdownMenuItem(
                          value: item,
                          child: Text(labels[item]!),
                        ),
                    ],
                    onChanged: busy
                        ? null
                        : (v) => setState(() {
                            method = v!;
                            code.clear();
                          }),
                  ),
                if (!done &&
                    stage != _Stage.account &&
                    stage != _Stage.email &&
                    allowed) ...[
                  const SizedBox(height: 14),
                  TextFormField(
                    key: ValueKey((stage, method)),
                    controller: code,
                    enabled: !busy,
                    autocorrect: false,
                    enableSuggestions: false,
                    keyboardType: recovery
                        ? TextInputType.text
                        : TextInputType.number,
                    autofillHints: recovery
                        ? null
                        : const [AutofillHints.oneTimeCode],
                    maxLength: recovery ? 100 : 6,
                    inputFormatters: recovery
                        ? null
                        : [FilteringTextInputFormatter.digitsOnly],
                    decoration: InputDecoration(
                      labelText: recovery ? 'Recovery code' : 'One-time code',
                    ),
                    validator: (v) => recovery
                        ? (v!.trim().isEmpty ? 'Enter a recovery code.' : null)
                        : v!.length == 6
                        ? null
                        : 'Enter all six digits.',
                  ),
                ],
                if (error != null)
                  Semantics(
                    liveRegion: true,
                    child: Text(
                      error!.message,
                      style: TextStyle(
                        color: Theme.of(context).colorScheme.error,
                      ),
                    ),
                  ),
                if (allowed && !done && stage != _Stage.account)
                  FilledButton(
                    onPressed: busy ? null : () => submit(),
                    child: Text(
                      busy
                          ? 'Checking…'
                          : switch (stage) {
                              _Stage.account => 'Confirm current account',
                              _Stage.email => 'Send verification code',
                              _Stage.verify => 'Confirm and link',
                              _Stage.factor => 'Finish linking',
                              _Stage.done => 'Done',
                            },
                    ),
                  ),
                if (stage == _Stage.verify)
                  OutlinedButton(
                    onPressed: busy ? null : () => submit(resend: true),
                    child: const Text('Send a new code'),
                  ),
                TextButton(
                  onPressed: busy ? null : () => Navigator.of(context).pop(),
                  child: Text(done ? 'Done' : 'Cancel linking'),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
