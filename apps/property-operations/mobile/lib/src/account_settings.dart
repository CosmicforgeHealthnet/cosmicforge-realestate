import 'package:flutter/foundation.dart' show mapEquals;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'gateway.dart';
import 'owner_profile.dart';
import 'privacy.dart';
import 'account_security.dart';
import 'security_proof.dart';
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
    this.picking,
  });

  final SessionController controller;
  final Gateway gateway;
  final ValueChanged<bool>? picking;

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
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: const Text('Owner profile'),
              subtitle: const Text('Personal details and private contacts'),
              trailing: const Icon(Icons.chevron_right),
              onTap: widget.controller.busy
                  ? null
                  : () => Navigator.of(context).push(
                      MaterialPageRoute<void>(
                        builder: (_) => OwnerProfileScreen(
                          session: widget.controller,
                          api: widget.gateway,
                        ),
                      ),
                    ),
            ),
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: const Text('Privacy'),
              subtitle: const Text('Personal owner consents and data requests'),
              trailing: const Icon(Icons.chevron_right),
              onTap: widget.controller.busy
                  ? null
                  : () => Navigator.of(context).push(
                      MaterialPageRoute<void>(
                        builder: (_) => PrivacyScreen(
                          picking: widget.picking,
                          session: widget.controller,
                          api: widget.gateway,
                        ),
                      ),
                    ),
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

  Future<void> _submit([
    String? method,
    String? proof,
    String? challengeId,
  ]) async {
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
            method!,
            proof!,
            challenge: challengeId,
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
              SecurityProof(
                session: widget.controller,
                api: widget.gateway,
                busy: _busy,
                confirm: _submit,
              ),
            ] else if (input)
              TextFormField(
                controller: _code,
                enabled: !_busy,
                obscureText: true,
                decoration: const InputDecoration(labelText: 'One-time code'),
                keyboardType: TextInputType.number,
                autofillHints: const [AutofillHints.oneTimeCode],
                inputFormatters: [
                  FilteringTextInputFormatter.digitsOnly,
                  LengthLimitingTextInputFormatter(6),
                ],
                validator: (value) =>
                    value?.length != 6 ? 'Enter the six-digit code.' : null,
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
            if (!_stepUp)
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
  };

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _read();
    });
  }

  final zone = TextEditingController();
  final _scroll = ScrollController();
  String? _validation;

  @override
  void dispose() {
    _scroll.dispose();
    zone.dispose();
    super.dispose();
  }

  void _editHours(Map<String, dynamic>? value) {
    setState(() {
      _quietHours = value;
      _saved = false;
      _changed = true;
      _validation = null;
    });
  }

  Future<void> _time(String name) async {
    final quiet = _quietHours;
    if (quiet == null) return;
    final value = (quiet[name] as String).split(':');
    final time = await showTimePicker(
      context: context,
      initialTime: TimeOfDay(
        hour: int.parse(value.first),
        minute: int.parse(value.last),
      ),
      helpText: name == 'start' ? 'Start quiet hours' : 'End quiet hours',
    );
    if (!mounted || time == null || _quietHours != quiet) return;
    String two(int v) => v.toString().padLeft(2, '0');
    _editHours({...quiet, name: '${two(time.hour)}:${two(time.minute)}'});
  }

  List<Widget> quietControls() => [
    const Divider(height: 28),
    SwitchListTile(
      contentPadding: EdgeInsets.zero,
      title: const Text('Quiet hours'),
      subtitle: const Text(
        'Delay non-critical push alerts and text messages during a daily time window.',
      ),
      value: _quietHours != null,
      onChanged: _busy
          ? null
          : (active) {
              zone.text = active ? 'Africa/Lagos' : '';
              _editHours(
                active
                    ? {'start': '22:00', 'end': '07:00', 'timezone': zone.text}
                    : null,
              );
            },
    ),
    if (_quietHours case final quiet?) ...[
      Wrap(
        spacing: 12,
        runSpacing: 8,
        children: [
          for (final name in ['start', 'end'])
            OutlinedButton.icon(
              onPressed: _busy ? null : () => _time(name),
              icon: const Icon(Icons.schedule),
              label: Text(
                '${name == "start" ? "Start" : "End"} · ${quiet[name]}',
              ),
            ),
        ],
      ),
      const SizedBox(height: 12),
      TextField(
        controller: zone,
        enabled: !_busy,
        autocorrect: false,
        enableSuggestions: false,
        maxLength: 80,
        decoration: const InputDecoration(
          labelText: 'Quiet hours time zone',
          helperText: 'Use a time zone such as Africa/Lagos.',
        ),
        onChanged: (value) => _editHours({...quiet, 'timezone': value.trim()}),
      ),
      if (_validation != null)
        Semantics(
          liveRegion: true,
          child: Text(
            _validation!,
            style: TextStyle(color: Theme.of(context).colorScheme.error),
          ),
        ),
    ],
    const SizedBox(height: 12),
  ];

  void _apply(Map<String, dynamic> result) {
    final preferences = result['preferences'];
    final quiet = result['quiet_hours'];
    final clock = RegExp(r'^([01]\d|2[0-3]):[0-5]\d$');
    final seen = <String>{};
    if (preferences is! List ||
        preferences.length != 9 ||
        preferences.any(
          (item) =>
              item is! Map<String, dynamic> ||
              !_categories.containsKey(item['category']) ||
              !_labels.containsKey(item['channel']) ||
              item['enabled'] is! bool ||
              !seen.add('${item["category"]}/${item["channel"]}'),
        ) ||
        quiet != null &&
            (quiet is! Map<String, dynamic> ||
                quiet["start"] is! String ||
                quiet["end"] is! String ||
                !clock.hasMatch(quiet['start'].toString()) ||
                !clock.hasMatch(quiet['end'].toString()) ||
                quiet['start'] == quiet['end'] ||
                quiet['timezone'] is! String ||
                (quiet['timezone'] as String).trim().isEmpty)) {
      _error = Problem.contract;
      _draft = null;
      return;
    }
    _draft = preferences
        .cast<Map<String, dynamic>>()
        .map(
          (entry) => <String, dynamic>{
            'category': entry['category'],
            'channel': entry['channel'],
            'enabled': entry['enabled'],
          },
        )
        .toList();
    _quietHours = quiet == null
        ? null
        : <String, dynamic>{
            for (final key in ['start', 'end', 'timezone']) key: quiet[key],
          };
    zone.text = _quietHours?['timezone'] ?? '';
    _validation = null;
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
    if (_quietHours case final quiet?) {
      if (quiet['start'] == quiet['end'] ||
          zone.text.trim().isEmpty ||
          zone.text.trim() == 'Local') {
        setState(
          () => _validation =
              'Choose different start and end times and enter a time zone.',
        );
        return;
      }
    }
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
        final intended = _draft!;
        final window = _quietHours;
        _apply(result);
        if (_error == null &&
            (!mapEquals(window, _quietHours) ||
                !intended.every(
                  (setting) => _draft!.any((item) => mapEquals(item, setting)),
                ))) {
          _error = Problem.conflict;
        }
        _saved = _error == null;
      } else {
        _error = widget.controller.problem;
      }
      _busy = false;
    });
    if (_scroll.hasClients) _scroll.jumpTo(0);
  }

  @override
  Widget build(BuildContext context) => FractionallySizedBox(
    heightFactor: .85,
    child: ListView(
      controller: _scroll,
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
          ...quietControls(),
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
