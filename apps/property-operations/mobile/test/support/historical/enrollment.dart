import 'package:flutter/material.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';

class EnrollmentPanel extends StatefulWidget {
  const EnrollmentPanel({super.key, required this.session});
  final SessionController session;
  @override
  State<EnrollmentPanel> createState() => _EnrollmentPanelState();
}

class _EnrollmentPanelState extends State<EnrollmentPanel> {
  final input = TextEditingController();
  final password = TextEditingController();
  final name = TextEditingController();
  final organisation = TextEditingController();
  Origin? origin;
  @override
  void dispose() {
    input.dispose();
    password.dispose();
    name.dispose();
    organisation.dispose();
    super.dispose();
  }

  Future<void> submit() async {
    final secret = password.text;
    final value = input.text;
    password.clear();
    if (widget.session.enrollment == Enrollment.register) {
      if (origin != null) {
        await widget.session.register(
          Registration(
            origin!,
            name.text.trim(),
            value.trim(),
            secret,
            organisation.text.trim(),
          ),
        );
      }
    } else {
      input.clear();
      await widget.session.enroll();
    }
  }

  @override
  Widget build(BuildContext context) {
    final session = widget.session;
    final kind = session.enrollment!;
    final registration = kind == Enrollment.register;

    final receipt = session.receipt;
    return ListView(
      padding: const EdgeInsets.all(24),
      children: [
        Text(kind.label, style: Theme.of(context).textTheme.headlineMedium),
        const SizedBox(height: 12),
        Text(switch (kind) {
          Enrollment.register =>
            'Registration creates a sign-in with the selected service. '
                'Complete verification and set up two-step sign-in there before returning. '
                'Workspace access requires separate approval.',
          Enrollment.personal =>
            'Personal verification and property authority are checked separately.',
          Enrollment.organisation =>
            'The service checks organisation verification and your active role. Staff can join an existing workspace. Only a verified representative can open the first one.',
          Enrollment.invitation =>
            'Use your existing sign-in. Your organisation determines your role and permissions.',
        }),
        const SizedBox(height: 20),
        if (receipt != null)
          Text('Request status · ${receipt.status.replaceAll('_', ' ')}')
        else if (!session.hasProof(kind))
          const Text(
            'Sign in with this account or link its existing sign-in first. No request has been submitted.',
          )
        else if (!session.supports(kind))
          const Text(
            'This action is unavailable on the connected gateway. No request has been submitted.',
          )
        else if (!registration)
          FilledButton(
            onPressed: session.busy ? null : submit,
            child: const Text('Check authority and import'),
          )
        else ...[
          DropdownButtonFormField<Origin>(
            initialValue: origin,
            isExpanded: true,
            items: [
              for (final item in Origin.values)
                DropdownMenuItem(value: item, child: Text(item.label)),
            ],
            onChanged: session.busy
                ? null
                : (s) => setState(() {
                    origin = s;
                    password.clear();
                  }),
            decoration: const InputDecoration(labelText: 'Account type'),
          ),
          const SizedBox(height: 16),
          TextField(
            controller: name,
            decoration: const InputDecoration(labelText: 'Display name'),
          ),
          if (origin == Origin.business) ...[
            const SizedBox(height: 16),
            TextField(
              controller: organisation,
              decoration: const InputDecoration(labelText: 'Organisation name'),
            ),
          ],
          const SizedBox(height: 16),
          TextField(
            controller: input,

            enableSuggestions: false,
            autocorrect: false,
            keyboardType: TextInputType.emailAddress,
            decoration: const InputDecoration(labelText: 'Email address'),
          ),
          const SizedBox(height: 16),
          TextField(
            controller: password,
            obscureText: true,
            enableSuggestions: false,
            autocorrect: false,
            decoration: const InputDecoration(labelText: 'Password'),
          ),
          const SizedBox(height: 24),
          FilledButton(
            onPressed: session.busy || origin == null ? null : submit,
            child: const Text('Submit request'),
          ),
        ],
        const SizedBox(height: 16),
        TextButton(
          onPressed: session.busy
              ? null
              : () {
                  if (!registration && receipt != null) {
                    session.chooseWorkspace();
                  } else {
                    session.configure(null);
                  }
                },
          child: Text(registration ? 'Back to sign in' : 'Back to workspaces'),
        ),
      ],
    );
  }
}
