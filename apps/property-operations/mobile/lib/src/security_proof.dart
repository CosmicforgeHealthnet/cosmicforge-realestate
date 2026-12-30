import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'gateway.dart';
import 'session_controller.dart';

class SecurityProof extends StatefulWidget {
  const SecurityProof({
    super.key,
    required this.session,
    required this.api,
    required this.busy,
    required this.confirm,
    this.action = "Confirm security code",
    this.otpLabel = "Authenticator code",
  });
  final String action, otpLabel;
  final SessionController session;
  final Gateway api;
  final bool busy;
  final Future<void> Function(String method, String code, String? challenge)
  confirm;
  @override
  State<SecurityProof> createState() => _SecurityProofState();
}

class _SecurityProofState extends State<SecurityProof>
    with WidgetsBindingObserver {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) code.clear();
  }

  String method = 'TOTP';
  final code = TextEditingController();
  ({String id, String hint, DateTime expiry})? ticket;
  String? error;
  bool requesting = false;
  bool get busy => widget.busy || requesting;
  bool get recovery => method == 'RECOVERY_CODE';
  bool get remote => method == 'EMAIL' || method == 'SMS';
  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    code.dispose();
    super.dispose();
  }

  Future<void> request() async {
    if (busy) return;
    setState(() {
      requesting = true;
      error = null;
      ticket = null;
      code.clear();
    });
    final response = await widget.session.canonicalRequest(
      (s) => widget.api.requestAccountCode(s, method),
    );
    if (!mounted) return;
    setState(() {
      requesting = false;
      ticket = response;
      if (response == null) {
        error =
            widget.session.problem?.message ??
            'Delivery unavailable. Choose another method or try again.';
      }
    });
  }

  Future<void> submit() async {
    if (busy) return;
    final value = code.text.trim();
    if (remote && (ticket == null || !ticket!.expiry.isAfter(DateTime.now()))) {
      setState(() {
        code.clear();
        ticket = null;
        error = 'Code expired. Request another.';
      });
      return;
    }
    if (recovery ? value.isEmpty : value.length != 6) {
      setState(() => error = 'Enter a complete security code.');
      return;
    }
    setState(() {
      error = null;
      code.clear();
      requesting = true;
    });
    try {
      await widget.confirm(method, value, ticket?.id);
    } finally {
      if (mounted) setState(() => requesting = false);
    }
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    spacing: 12,
    children: [
      DropdownButtonFormField<String>(
        initialValue: method,
        decoration: const InputDecoration(labelText: 'Security method'),
        items: const [
          DropdownMenuItem(value: 'TOTP', child: Text('Authenticator app')),
          DropdownMenuItem(
            value: 'RECOVERY_CODE',
            child: Text('Recovery code'),
          ),
          DropdownMenuItem(value: 'EMAIL', child: Text('Verified email')),
          DropdownMenuItem(value: 'SMS', child: Text('Verified phone')),
        ],
        onChanged: busy
            ? null
            : (v) => setState(() {
                method = v!;
                ticket = null;
                error = null;
                code.clear();
              }),
      ),
      if (remote) ...[
        const Text(
          'Your sign-in method and account policy determine whether you can receive a code here.',
        ),
        OutlinedButton(
          onPressed: busy ? null : request,
          child: Text(
            ticket == null
                ? 'Send security code'
                : 'Send another security code',
          ),
        ),
        if (ticket case final t?)
          Semantics(
            liveRegion: true,
            child: Text(
              'Enter the code for ${t.hint.isEmpty ? method : t.hint} before ${TimeOfDay.fromDateTime(t.expiry.toLocal()).format(context)}.',
            ),
          ),
      ],
      if (error != null) Semantics(liveRegion: true, child: Text(error!)),
      if (!remote || ticket != null) ...[
        TextField(
          controller: code,
          enabled: !busy,
          autocorrect: false,
          enableSuggestions: false,
          obscureText: true,
          maxLength: recovery ? 100 : 6,
          keyboardType: recovery ? TextInputType.text : TextInputType.number,
          autofillHints: recovery ? null : const [AutofillHints.oneTimeCode],
          inputFormatters: recovery
              ? null
              : [FilteringTextInputFormatter.digitsOnly],
          decoration: InputDecoration(
            labelText: recovery
                ? 'Recovery code'
                : remote
                ? 'One-time code'
                : widget.otpLabel,
          ),
        ),
        FilledButton(
          onPressed: busy ? null : submit,
          child: Text(widget.action),
        ),
      ],
    ],
  );
}
