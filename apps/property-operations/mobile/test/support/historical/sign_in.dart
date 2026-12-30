import 'package:flutter/material.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';

class SignInPanel extends StatefulWidget {
  const SignInPanel({super.key, required this.session});
  final SessionController session;
  @override
  State<SignInPanel> createState() => _SignInPanelState();
}

class _SignInPanelState extends State<SignInPanel> {
  final email = TextEditingController();
  final password = TextEditingController();
  bool hidden = true;
  late Origin? origin = widget.session.secondaryOrigin;
  bool create = false;

  @override
  void dispose() {
    email.dispose();
    password.dispose();
    super.dispose();
  }

  Future<void> submit() async {
    if (widget.session.busy || origin == null) return;
    final secret = password.text;
    password.clear();
    await widget.session.signIn(
      origin!,
      email.text,
      secret,
      createAccount: create,
    );
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final session = widget.session;
    return AutofillGroup(
      child: ListView(
        padding: const EdgeInsets.fromLTRB(24, 38, 24, 28),
        children: [
          Align(
            alignment: Alignment.centerLeft,
            child: Container(
              padding: const EdgeInsets.all(14),
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(18),
                color: theme.colorScheme.primary,
              ),
              child: Icon(
                Icons.apartment_rounded,
                size: 38,
                color: theme.colorScheme.onPrimary,
              ),
            ),
          ),
          const SizedBox(height: 24),
          Text(
            session.attaching ? 'Verify your other sign-in' : 'Sign in',
            style: theme.textTheme.headlineLarge?.copyWith(
              fontWeight: FontWeight.w700,
            ),
          ),
          const SizedBox(height: 8),
          Text(
            session.attaching
                ? 'Sign in to ${origin!.label}. You can review the link before confirming it.'
                : 'Use your account to choose an individual or business workspace.',
            style: theme.textTheme.bodyLarge,
          ),
          const SizedBox(height: 28),
          if (!session.attaching)
            DropdownButtonFormField<Origin>(
              initialValue: origin,
              isExpanded: true,
              items: [
                for (final option in Origin.values)
                  DropdownMenuItem(value: option, child: Text(option.label)),
              ],
              onChanged: session.busy
                  ? null
                  : (s) => setState(() {
                      origin = s;
                      create = false;
                      password.clear();
                    }),
              decoration: const InputDecoration(labelText: 'Existing sign-in'),
            ),
          const SizedBox(height: 18),
          TextField(
            controller: email,
            autocorrect: false,
            keyboardType: TextInputType.emailAddress,
            textInputAction: TextInputAction.next,
            autofillHints: const [AutofillHints.username],
            decoration: const InputDecoration(
              labelText: 'Email address',
              prefixIcon: Icon(Icons.mail_outline),
            ),
          ),
          const SizedBox(height: 18),
          TextField(
            controller: password,
            obscureText: hidden,
            autocorrect: false,
            enableSuggestions: false,
            autofillHints: const [AutofillHints.password],
            onSubmitted: (_) => submit(),
            decoration: InputDecoration(
              labelText: 'Password',
              prefixIcon: const Icon(Icons.lock_outline),
              suffixIcon: IconButton(
                icon: Icon(
                  hidden
                      ? Icons.visibility_outlined
                      : Icons.visibility_off_outlined,
                ),
                tooltip: hidden ? 'Show password' : 'Hide password',
                onPressed: () => setState(() => hidden = !hidden),
              ),
            ),
          ),
          if (!session.attaching && origin != null)
            CheckboxListTile(
              value: create,
              onChanged: session.busy
                  ? null
                  : (v) => setState(() => create = v == true),
              title: const Text(
                'Create a Property Operations account if needed',
              ),
              subtitle: const Text(
                'Requires verification. Workspace and property access need separate approval.',
              ),
              contentPadding: EdgeInsets.zero,
              controlAffinity: ListTileControlAffinity.leading,
            ),
          const SizedBox(height: 24),
          FilledButton(
            onPressed: session.busy || origin == null ? null : submit,
            child: const Text('Continue'),
          ),
          TextButton(
            onPressed: session.busy
                ? null
                : session.attaching
                ? session.cancelAttach
                : () => session.configure(Enrollment.register),
            child: Text(
              session.attaching ? 'Cancel link' : 'Create an account',
            ),
          ),
          if (!session.attaching && session.supportsStaff)
            TextButton(
              onPressed: session.busy
                  ? null
                  : () => session.configure(Enrollment.invitation),
              child: const Text('Accept an invitation'),
            ),
          const SizedBox(height: 22),
          Text(
            'An invitation does not give access until the organisation approves your membership.',
            style: theme.textTheme.bodySmall,
          ),
        ],
      ),
    );
  }
}

class ChallengePanel extends StatefulWidget {
  const ChallengePanel({super.key, required this.session});
  final SessionController session;
  @override
  State<ChallengePanel> createState() => _ChallengePanelState();
}

class _ChallengePanelState extends State<ChallengePanel> {
  final code = TextEditingController();
  late String method = widget.session.challenge!.methods.first;
  @override
  void dispose() {
    code.dispose();
    super.dispose();
  }

  Future<void> submit() async {
    if (widget.session.busy) return;
    final value = code.text;
    code.clear();
    await widget.session.verify(method, value);
  }

  @override
  Widget build(BuildContext context) {
    final session = widget.session;
    return ListView(
      padding: const EdgeInsets.all(24),
      children: [
        Text(
          'Verify your identity',
          style: Theme.of(context).textTheme.headlineMedium,
        ),
        const SizedBox(height: 12),
        Text(
          session.challenge!.contactId == null
              ? 'Choose a verification method for this sign-in.'
              : 'Confirm the code sent to your registered email address.',
        ),
        const SizedBox(height: 20),
        DropdownButtonFormField<String>(
          initialValue: method,
          isExpanded: true,
          decoration: const InputDecoration(labelText: 'Method'),
          items: [
            for (final name in session.challenge!.methods)
              DropdownMenuItem(
                value: name,
                child: Text(name.replaceAll('_', ' ')),
              ),
          ],
          onChanged: session.busy
              ? null
              : (s) {
                  if (s != null) {
                    setState(() {
                      method = s;
                      code.clear();
                    });
                  }
                },
        ),
        if (session.challenge!.origin == Origin.owner &&
            session.challenge!.contactId == null &&
            (method == 'SMS' || method == 'EMAIL'))
          TextButton(
            onPressed: session.busy ? null : () => session.requestCode(method),
            child: const Text('Send code'),
          ),
        const SizedBox(height: 18),
        TextField(
          controller: code,
          obscureText: true,
          autocorrect: false,
          enableSuggestions: false,
          keyboardType: method == 'RECOVERY_CODE'
              ? TextInputType.text
              : TextInputType.number,
          onSubmitted: (_) => submit(),
          decoration: const InputDecoration(labelText: 'Verification code'),
        ),
        const SizedBox(height: 20),
        FilledButton(
          onPressed: session.busy ? null : submit,
          child: const Text('Verify'),
        ),
        TextButton(
          onPressed: session.attaching ? session.cancelAttach : session.logout,
          child: Text(
            session.attaching ? 'Cancel link' : 'Use another account',
          ),
        ),
      ],
    );
  }
}

class LinkReview extends StatefulWidget {
  const LinkReview({super.key, required this.session});
  final SessionController session;
  @override
  State<LinkReview> createState() => _LinkReviewState();
}

class _LinkReviewState extends State<LinkReview> {
  bool consent = false;
  @override
  Widget build(BuildContext context) {
    final state = widget.session;
    return ListView(
      padding: const EdgeInsets.all(24),
      children: [
        Text(
          'Link these sign-ins?',
          style: Theme.of(context).textTheme.headlineMedium,
        ),
        const SizedBox(height: 16),
        Text('Current sign-in · ${state.primary!.label}'),
        Text('Additional sign-in · ${state.secondaryOrigin!.label}'),
        const SizedBox(height: 16),
        const Text(
          'Both sign-ins will identify the same person in Property Operations. Each workspace keeps its own approvals and permissions.',
        ),
        CheckboxListTile(
          contentPadding: EdgeInsets.zero,
          controlAffinity: ListTileControlAffinity.leading,
          title: const Text('Both sign-ins are mine and I agree to link them.'),
          value: consent,
          onChanged: state.busy
              ? null
              : (v) => setState(() => consent = v == true),
        ),
        FilledButton(
          onPressed: state.busy || !consent
              ? null
              : () => state.attach(consent: consent),
          child: const Text('Confirm link'),
        ),
        TextButton(
          onPressed: state.busy ? null : state.cancelAttach,
          child: const Text('Cancel link'),
        ),
      ],
    );
  }
}

class OrganisationPicker extends StatelessWidget {
  const OrganisationPicker({super.key, required this.session});
  final SessionController session;
  @override
  Widget build(BuildContext context) => ListView(
    padding: const EdgeInsets.all(24),
    children: [
      Text(
        'Choose your organisation',
        style: Theme.of(context).textTheme.headlineMedium,
      ),
      const SizedBox(height: 12),
      const Text(
        'Verify one current Business membership before continuing to Property Operations.',
      ),
      const SizedBox(height: 20),
      if (!session.attaching && session.supportsStaff)
        OutlinedButton(
          onPressed: session.busy
              ? null
              : () => session.configure(Enrollment.invitation),
          child: const Text('Accept an invitation'),
        ),
      if (session.canSetup)
        OutlinedButton(
          onPressed: session.busy ? null : session.beginSetup,
          child: const Text('Set up two-step sign-in'),
        ),
      if (!session.busy && session.organisations.isEmpty)
        const Text('No active organisation is available.'),
      for (final org in session.organisations)
        Card(
          child: ListTile(
            title: Text(org.name),
            leading: const Icon(Icons.business_outlined),
            trailing: const Icon(Icons.chevron_right),
            enabled: !session.busy,
            onTap: () => session.selectOrganisation(org.id),
          ),
        ),
      OutlinedButton(
        onPressed: session.busy ? null : session.reloadOrganisations,
        child: const Text('Refresh memberships'),
      ),
      TextButton(
        onPressed: session.attaching ? session.cancelAttach : session.logout,
        child: Text(session.attaching ? 'Cancel link' : 'Use another account'),
      ),
    ],
  );
}
