import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'gateway.dart';
import 'account_security.dart';
import 'push_devices.dart';
import 'previous_identity.dart';
import 'linked_accounts.dart';
import 'models.dart';
import 'session_controller.dart';

class MobileAccountSettings extends StatefulWidget {
  const MobileAccountSettings({
    super.key,
    required this.controller,
    required this.gateway,
  });

  final SessionController controller;
  final Gateway gateway;

  @override
  State<MobileAccountSettings> createState() => _MobileAccountSettingsState();
}

class _MobileAccountSettingsState extends State<MobileAccountSettings> {
  late Future<Map<String, dynamic>?> _profile;

  @override
  void initState() {
    super.initState();
    _profile = _load();
  }

  Future<Map<String, dynamic>?> _load() async {
    await Future<void>.delayed(Duration.zero);
    if (!mounted) return null;
    await widget.controller.waitUntilIdle();
    if (!mounted) return null;
    return widget.controller.canonicalRequest(
      widget.gateway.ownerContactInformation,
    );
  }

  Future<void> _change(ContactKind kind) async {
    final changed = await showModalBottomSheet<bool>(
      context: context,
      useSafeArea: true,
      isScrollControlled: true,
      builder: (context) => _ContactSheet(
        kind: kind,
        controller: widget.controller,
        gateway: widget.gateway,
      ),
    );
    if (changed == true && mounted) setState(() => _profile = _load());
  }

  @override
  Widget build(BuildContext context) => FutureBuilder(
    future: _profile,
    builder: (context, snapshot) {
      final profile = snapshot.data;
      final styles = Theme.of(context).textTheme;
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const Divider(height: 32),
          Text('Account', style: styles.titleLarge),
          if (snapshot.connectionState == ConnectionState.waiting)
            const Text('Loading contact details…')
          else if (profile == null)
            OutlinedButton(
              onPressed: () => setState(() => _profile = _load()),
              child: const Text('Reload account'),
            )
          else ...[
            if (profile['display_name'] case final String name)
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text('Display name'),
                subtitle: Text(name),
              ),
            for (final kind in ContactKind.values)
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(kind.label),
                subtitle: Text(
                  [
                    if (profile[kind.name] case final String value)
                      value
                    else
                      'Unavailable',
                    if (profile['${kind.name}_verified'] == true) 'Confirmed',
                  ].join(' · '),
                ),
                onTap: widget.controller.busy ? null : () => _change(kind),
                trailing: const Icon(Icons.edit_outlined),
              ),
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: const Text('Authenticator'),
              subtitle: Text(
                profile['mfa_enabled'] == true
                    ? 'A second factor is enrolled'
                    : 'No authenticator is reported for this account',
              ),
            ),
          ],
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: const Text('Manage linked accounts'),
            subtitle: const Text(
              'Your Ownesto ID and sharing permissions across applications.',
            ),
            trailing: const Icon(Icons.hub_outlined),
            onTap: widget.controller.busy
                ? null
                : () => showModalBottomSheet<void>(
                    context: context,
                    useSafeArea: true,
                    isScrollControlled: true,
                    isDismissible: false,
                    enableDrag: false,
                    builder: (_) => LinkedAccounts(
                      controller: widget.controller,
                      api: widget.gateway,
                    ),
                  ),
          ),
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: const Text('Link previous identity'),
            subtitle: const Text(
              'Access earlier company memberships with this account.',
            ),
            trailing: const Icon(Icons.link),
            onTap: widget.controller.busy
                ? null
                : () => showModalBottomSheet<void>(
                    context: context,
                    useSafeArea: true,
                    isScrollControlled: true,
                    isDismissible: false,
                    enableDrag: false,
                    builder: (_) => PreviousIdentity(
                      controller: widget.controller,
                      api: widget.gateway,
                    ),
                  ),
          ),
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: const Text('Account security'),
            subtitle: const Text(
              'Sessions, devices, activity and sign-in methods.',
            ),
            trailing: const Icon(Icons.chevron_right),
            onTap: widget.controller.busy
                ? null
                : () => showModalBottomSheet<void>(
                    context: context,
                    useSafeArea: true,
                    isScrollControlled: true,
                    builder: (_) => SecuritySheet(
                      session: widget.controller,
                      api: widget.gateway,
                    ),
                  ),
          ),
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: const Text('Push devices'),
            subtitle: const Text(
              'Review or stop alerts on registered devices.',
            ),
            trailing: const Icon(Icons.chevron_right),
            onTap: widget.controller.busy
                ? null
                : () => showModalBottomSheet<void>(
                    context: context,
                    useSafeArea: true,
                    isScrollControlled: true,
                    builder: (_) => PushDeviceSheet(
                      session: widget.controller,
                      api: widget.gateway,
                    ),
                  ),
          ),
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: const Text('Notification preferences'),
            subtitle: const Text(
              'Choose which account, transaction and activity updates you receive.',
            ),
            trailing: const Icon(Icons.chevron_right),
            onTap: widget.controller.busy
                ? null
                : () => showModalBottomSheet<void>(
                    context: context,
                    useSafeArea: true,
                    isScrollControlled: true,
                    builder: (context) => _NotificationSheet(
                      controller: widget.controller,
                      gateway: widget.gateway,
                    ),
                  ),
          ),
        ],
      );
    },
  );
}

class _ContactSheet extends StatefulWidget {
  const _ContactSheet({
    required this.kind,
    required this.controller,
    required this.gateway,
  });

  final ContactKind kind;
  final SessionController controller;
  final Gateway gateway;

  @override
  State<_ContactSheet> createState() => _ContactSheetState();
}

class _ContactSheetState extends State<_ContactSheet> {
  final _form = GlobalKey<FormState>();
  final _value = TextEditingController(), _code = TextEditingController();
  String _method = 'TOTP';
  String? _challenge;
  bool _busy = false, _stepUp = false;
  Problem? _problem;

  @override
  void dispose() {
    _value.dispose();
    _code.dispose();
    super.dispose();
  }

  Future<void> _start() async {
    final result = await widget.controller.canonicalRequest(
      (session) => widget.gateway.startContactChange(
        session,
        widget.kind,
        _value.text.trim(),
      ),
    );
    if (!mounted) return;
    if (result?['challenge_id'] case final String challenge) {
      _challenge = challenge;
      _stepUp = false;
      _code.clear();
    } else {
      _problem = widget.controller.problem;
      if (_problem == Problem.stepUp) {
        _stepUp = true;
        _problem = null;
      }
    }
  }

  Future<void> _submit() async {
    if (_busy || !_form.currentState!.validate()) return;
    setState(() {
      _busy = true;
      _problem = null;
    });
    try {
      if (_stepUp) {
        final valid = await widget.controller.canonicalRequest(
          (session) => widget.gateway.confirmAccountProof(
            session,
            _method,
            _code.text.trim(),
          ),
        );
        if (!mounted) return;
        if (valid == true) {
          await _start();
        } else {
          _problem = widget.controller.problem;
        }
      } else if (_challenge case final challenge?) {
        final changed = await widget.controller.canonicalRequest(
          (session) => widget.gateway.confirmContactChange(
            session,
            widget.kind,
            challenge,
            _code.text.trim(),
          ),
        );
        if (!mounted) return;
        if (changed == true) {
          Navigator.of(context).pop(true);
        } else {
          _problem = widget.controller.problem;
        }
      } else {
        await _start();
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final input = _stepUp || _challenge != null;
    final recovery = _stepUp && _method == 'RECOVERY_CODE';
    return SingleChildScrollView(
      padding: EdgeInsets.fromLTRB(
        24,
        24,
        24,
        24 + MediaQuery.viewInsetsOf(context).bottom,
      ),
      child: Form(
        key: _form,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              'Change ${widget.kind.label.toLowerCase()}',
              style: Theme.of(context).textTheme.headlineSmall,
            ),
            if (_problem case final problem?)
              Padding(
                padding: const EdgeInsets.only(top: 12),
                child: Semantics(
                  liveRegion: true,
                  child: Text(problem.message),
                ),
              ),
            const SizedBox(height: 20),
            if (_stepUp) ...[
              const Text('Confirm your identity to change this contact.'),
              const SizedBox(height: 12),
              DropdownButtonFormField<String>(
                initialValue: _method,
                decoration: const InputDecoration(labelText: 'Security method'),
                items: const [
                  DropdownMenuItem(
                    value: 'TOTP',
                    child: Text('Authenticator app'),
                  ),
                  DropdownMenuItem(
                    value: 'RECOVERY_CODE',
                    child: Text('Recovery code'),
                  ),
                ],
                onChanged: _busy
                    ? null
                    : (value) => setState(() {
                        _method = value!;
                        _code.clear();
                      }),
              ),
            ],
            if (input)
              TextFormField(
                key: ValueKey(recovery),
                controller: _code,
                enabled: !_busy,
                decoration: InputDecoration(
                  labelText: recovery ? 'Recovery code' : 'One-time code',
                ),
                keyboardType: recovery
                    ? TextInputType.text
                    : TextInputType.number,
                autofillHints: recovery
                    ? null
                    : const [AutofillHints.oneTimeCode],
                inputFormatters: recovery
                    ? null
                    : [
                        FilteringTextInputFormatter.digitsOnly,
                        LengthLimitingTextInputFormatter(6),
                      ],
                validator: (value) => recovery
                    ? ((value ?? '').trim().isEmpty
                          ? 'Enter a recovery code.'
                          : null)
                    : (value?.length != 6 ? 'Enter the six-digit code.' : null),
              )
            else
              TextFormField(
                controller: _value,
                enabled: !_busy,
                decoration: InputDecoration(
                  labelText: 'New ${widget.kind.label.toLowerCase()}',
                ),
                keyboardType: widget.kind == ContactKind.email
                    ? TextInputType.emailAddress
                    : TextInputType.phone,
                validator: widget.kind.validate,
              ),
            const SizedBox(height: 16),
            FilledButton(
              onPressed: _busy ? null : _submit,
              child: Text(
                _busy
                    ? 'Working…'
                    : input
                    ? 'Confirm code'
                    : 'Send confirmation code',
              ),
            ),
            if (_challenge != null && !_stepUp)
              TextButton(
                onPressed: _busy
                    ? null
                    : () => setState(() {
                        _challenge = null;
                        _code.clear();
                      }),
                child: const Text('Change destination or request a new code'),
              ),
          ],
        ),
      ),
    );
  }
}

class _NotificationSheet extends StatefulWidget {
  const _NotificationSheet({required this.controller, required this.gateway});
  final SessionController controller;
  final Gateway gateway;

  @override
  State<_NotificationSheet> createState() => _NotificationSheetState();
}

class _NotificationSheetState extends State<_NotificationSheet> {
  List<Map<String, dynamic>>? _draft;
  Map<String, dynamic>? _quietHours;
  bool _busy = true, _changed = false, _saved = false;
  Problem? _error;

  static const _categories = {
    'ACCOUNT': 'Account updates',
    'TRANSACTIONAL': 'Transactions',
    'ACTIVITY': 'Activity',
  };
  static const _labels = {
    'PUSH': 'Push',
    'EMAIL': 'Email',
    'SMS': 'Text message',
    'WHATSAPP': 'WhatsApp',
  };

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _read();
    });
  }

  void _apply(Map<String, dynamic> result) {
    final preferences = result['preferences'];
    if (preferences is! List) {
      _error = Problem.contract;
      return;
    }
    _draft = preferences
        .whereType<Map<String, dynamic>>()
        .map((entry) => Map<String, dynamic>.of(entry))
        .toList();
    _quietHours = result['quiet_hours'] as Map<String, dynamic>?;
    _changed = false;
  }

  Future<void> _read() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    final result = await widget.controller.canonicalRequest(
      widget.gateway.notificationPreferences,
    );
    if (!mounted) return;
    setState(() {
      if (result != null) {
        _apply(result);
      } else {
        _error = widget.controller.problem;
      }
      _busy = false;
    });
  }

  Future<void> _save() async {
    if (_busy || !_changed || _draft == null) return;
    setState(() {
      _busy = true;
      _saved = false;
      _error = null;
    });
    final result = await widget.controller.canonicalRequest(
      (session) => widget.gateway.saveNotificationPreferences(
        session,
        _draft!,
        _quietHours,
      ),
    );
    if (!mounted) return;
    setState(() {
      if (result != null) {
        _apply(result);
        _saved = _error == null;
      } else {
        _error = widget.controller.problem;
      }
      _busy = false;
    });
  }

  @override
  Widget build(BuildContext context) => FractionallySizedBox(
    heightFactor: .85,
    child: ListView(
      padding: const EdgeInsets.all(24),
      children: [
        Text(
          'Notification preferences',
          style: Theme.of(context).textTheme.headlineSmall,
        ),
        const SizedBox(height: 12),
        const Text(
          'Security notifications stay on. Delivery also depends on device permissions and service availability.',
        ),
        if (_error case final error?)
          Semantics(liveRegion: true, child: Text(error.message)),
        if (_busy) const LinearProgressIndicator(),
        if (_saved)
          Semantics(liveRegion: true, child: const Text('Preferences saved.')),
        if (_draft case final preferences?) ...[
          for (final category in _categories.entries) ...[
            const SizedBox(height: 16),
            Text(
              category.value,
              style: Theme.of(context).textTheme.titleMedium,
            ),
            for (final entry in preferences.where(
              (entry) =>
                  entry['category'] == category.key &&
                  _labels.containsKey(entry['channel']),
            ))
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(_labels[entry['channel']]!),
                value: entry['enabled'] == true,
                onChanged: _busy
                    ? null
                    : (enabled) => setState(() {
                        entry['enabled'] = enabled;
                        _changed = true;
                        _saved = false;
                      }),
              ),
          ],
          FilledButton(
            onPressed: _busy || !_changed ? null : _save,
            child: const Text('Save preferences'),
          ),
          TextButton(
            onPressed: _busy || !_changed ? null : _read,
            child: const Text('Discard changes'),
          ),
        ] else if (!_busy)
          OutlinedButton(
            onPressed: _read,
            child: const Text('Reload preferences'),
          ),
      ],
    ),
  );
}
