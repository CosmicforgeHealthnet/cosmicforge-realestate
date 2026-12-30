import 'package:flutter/material.dart';

import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';

class InvitationPanel extends StatefulWidget {
  const InvitationPanel({required this.session, super.key});
  final SessionController session;
  @override
  State<InvitationPanel> createState() => _InvitationPanelState();
}

class _InvitationPanelState extends State<InvitationPanel> {
  final token = TextEditingController();
  final password = TextEditingController();
  final name = TextEditingController();
  bool confirmed = false;

  @override
  void dispose() {
    token.dispose();
    name.dispose();
    password.dispose();
    super.dispose();
  }

  void submit() {
    final state = widget.session;
    final input = state.existingStaffLogin
        ? StaffInvite.existing(token.text.trim())
        : StaffInvite.provisional(
            token.text.trim(),
            name.text.trim(),
            password.text,
          );
    token.clear();
    name.clear();
    password.clear();
    setState(() => confirmed = false);
    state.acceptInvitation(input, confirmed: true);
  }

  @override
  Widget build(BuildContext context) {
    final state = widget.session;
    final existing = state.existingStaffLogin;
    final accepted = state.receipt != null;
    return ListView(
      padding: const EdgeInsets.all(24),
      children: [
        Text(
          accepted ? 'Invitation accepted' : 'Join a business',
          style: Theme.of(context).textTheme.headlineMedium,
        ),
        const SizedBox(height: 12),
        if (accepted)
          const Text(
            'Sign in again with Business Operations. Set up two-step sign-in if needed, select your organisation, then choose Business workspace to check your membership. Your organisation must already have a verified workspace.',
          )
        else if (state.signedIn) ...[
          const Text(
            'Sign out before accepting a Business invitation. Existing members must sign in with their invited Business account and choose Accept an invitation before selecting an organisation.',
          ),
          const SizedBox(height: 20),
          FilledButton(
            onPressed: state.busy ? null : state.logout,
            child: const Text('Sign out to continue'),
          ),
        ] else ...[
          Text(
            existing
                ? 'Use the invitation sent to the Business account you just signed in with.'
                : 'New Business members can set a password here. Already have a Business account? Sign in with it first, then choose Accept an invitation before selecting an organisation.',
          ),
          const SizedBox(height: 16),
          const Text(
            'Paste only the code beginning with cfbi_ from the invitation. Do not paste the whole link.',
          ),
          const SizedBox(height: 12),
          TextField(
            controller: token,
            enabled: !state.busy,
            obscureText: true,
            enableSuggestions: false,
            autocorrect: false,
            decoration: const InputDecoration(labelText: 'Invitation code'),
            onChanged: (_) => setState(() => confirmed = false),
          ),
          if (!existing) ...[
            const SizedBox(height: 16),
            TextField(
              controller: name,
              enabled: !state.busy,
              decoration: const InputDecoration(labelText: 'Display name'),
              onChanged: (_) => setState(() => confirmed = false),
            ),
            const SizedBox(height: 16),
            TextField(
              controller: password,
              enabled: !state.busy,
              obscureText: true,
              enableSuggestions: false,
              autocorrect: false,
              decoration: const InputDecoration(
                labelText: 'New Business password',
              ),
              onChanged: (_) => setState(() => confirmed = false),
            ),
          ],
          const SizedBox(height: 12),
          CheckboxListTile(
            contentPadding: EdgeInsets.zero,
            controlAffinity: ListTileControlAffinity.leading,
            value: confirmed,
            title: const Text('I accept this staff invitation.'),
            subtitle: const Text(
              'Staff membership does not appoint a legal representative or grant property access.',
            ),
            onChanged: state.busy
                ? null
                : (v) => setState(() => confirmed = v == true),
          ),
          const SizedBox(height: 18),
          FilledButton(
            onPressed: confirmed && !state.busy ? submit : null,
            child: const Text('Accept staff invitation'),
          ),
        ],
        const SizedBox(height: 12),
        TextButton(
          onPressed: state.busy ? null : () => state.configure(null),
          child: Text(
            state.signedIn
                ? 'Back to workspaces'
                : existing
                ? 'Back to organisations'
                : 'Back to sign in',
          ),
        ),
      ],
    );
  }
}

class AuthenticatorPanel extends StatefulWidget {
  const AuthenticatorPanel({required this.session, super.key});
  final SessionController session;
  @override
  State<AuthenticatorPanel> createState() => _AuthenticatorPanelState();
}

class _AuthenticatorPanelState extends State<AuthenticatorPanel> {
  final input = TextEditingController();
  bool saved = false;
  @override
  void dispose() {
    input.dispose();
    super.dispose();
  }

  void submit() {
    final state = widget.session;
    final value = input.text;
    input.clear();
    if (state.setup == null) {
      state.requestSetup(value);
    } else {
      state.confirmSetup(value.trim());
    }
  }

  @override
  Widget build(BuildContext context) {
    final state = widget.session;
    final waiting = state.setup != null;
    final recovery = state.recovery.isNotEmpty;
    return ListView(
      padding: const EdgeInsets.all(24),
      children: [
        Text(
          recovery ? 'Save recovery codes' : 'Set up an authenticator',
          style: Theme.of(context).textTheme.headlineMedium,
        ),
        const SizedBox(height: 12),
        if (recovery) ...[
          const Text(
            'Store these single-use codes securely. Leaving this screen clears them.',
          ),
          const SizedBox(height: 16),
          for (final code in state.recovery)
            Text(code, style: Theme.of(context).textTheme.titleMedium),
          CheckboxListTile(
            contentPadding: EdgeInsets.zero,
            controlAffinity: ListTileControlAffinity.leading,
            value: saved,
            title: const Text('I saved my recovery codes.'),
            onChanged: (v) => setState(() => saved = v == true),
          ),
          FilledButton(
            onPressed: saved ? state.finishSetup : null,
            child: const Text('Sign in again'),
          ),
        ] else ...[
          if (state.setup case final setup?) ...[
            const Text(
              'Enter this setup key in your authenticator. Keep the key private.',
            ),
            const SizedBox(height: 12),
            Text(setup.secret, style: Theme.of(context).textTheme.titleMedium),
          ] else
            const Text(
              'Have your authenticator ready on another device. This step confirms your Business password. Completing setup ends your other Business sessions.',
            ),
          const SizedBox(height: 12),
          const Text(
            'Leaving the app clears this setup. An unfinished setup may take ten minutes to expire.',
          ),
          const SizedBox(height: 18),
          TextField(
            controller: input,
            enabled: !state.busy,
            obscureText: true,
            enableSuggestions: false,
            autocorrect: false,
            keyboardType: waiting
                ? TextInputType.number
                : TextInputType.visiblePassword,
            decoration: InputDecoration(
              labelText: waiting ? 'Six-digit code' : 'Business password',
            ),
          ),
          const SizedBox(height: 16),
          FilledButton(
            onPressed: state.busy ? null : submit,
            child: Text(waiting ? 'Confirm code' : 'Get setup key'),
          ),
          TextButton(
            onPressed: state.busy ? null : state.finishSetup,
            child: const Text('Cancel'),
          ),
        ],
      ],
    );
  }
}
