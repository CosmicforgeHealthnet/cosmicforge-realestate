import 'dart:convert';
import 'package:flutter/material.dart';
import 'gateway.dart';
import 'models.dart';
import 'session_controller.dart';

class OwnerProfileScreen extends StatefulWidget {
  const OwnerProfileScreen({
    super.key,
    required this.session,
    required this.api,
  });
  final Gateway api;
  final SessionController session;
  @override
  State<OwnerProfileScreen> createState() => _OwnerProfileScreenState();
}

class _OwnerProfileScreenState extends State<OwnerProfileScreen> {
  final fields = <String, TextEditingController>{};
  final scroll = ScrollController();
  final needs = <String>{};
  late final Workspace? workspace = widget.session.current;
  bool get active =>
      mounted && widget.session.signedIn && widget.session.current == workspace;
  OwnerEligibility? status;
  PersonalProfile? profile;
  List<PrivateContact>? contacts;
  bool busy = false,
      adding = false,
      visible = false,
      marketing = false,
      masked = false;
  String channel = 'PUSH', kind = 'EMERGENCY';
  String? error, message, intent, last;
  Gateway get api => widget.api;
  TextEditingController input(String name) =>
      fields.putIfAbsent(name, () => TextEditingController());
  String value(String name) => input(name).text.trim();
  String? optional(String name) => value(name).isEmpty ? null : value(name);
  @override
  void initState() {
    super.initState();
    widget.session.addListener(check);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load();
    });
  }

  void check() {
    if (!mounted || active || masked) return;
    masked = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) Navigator.of(context).maybePop();
    });
  }

  @override
  void dispose() {
    widget.session.removeListener(check);
    for (final c in fields.values) {
      c.dispose();
    }
    scroll.dispose();
    super.dispose();
  }

  void reset() {
    if (scroll.hasClients) scroll.jumpTo(0);
    for (final c in fields.values) {
      c.clear();
    }
    status = null;
    adding = false;
    message = error = null;
  }

  String keyFor(Object v) {
    final text = jsonEncode(v);
    if (last != text) {
      intent = api.newIntent();
      last = text;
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
    if (!active || busy || masked) return;
    setState(() {
      busy = true;
      message = error = null;
    });
    try {
      await widget.session.waitUntilIdle();
      if (!active) return;
      await task();
      intent = last = null;
    } catch (e) {
      if (!active) return;
      if (e == Problem.denied || e == Problem.revoked) {
        reset();
        contacts = null;
        profile = null;
      }
      error = e is Problem ? e.message : 'Check the values and try again.';
    } finally {
      if (active) {
        setState(() => busy = false);
        if (scroll.hasClients) scroll.jumpTo(0);
      }
    }
  }

  void showProfile(PersonalProfile p) {
    reset();
    profile = p;
    contacts = null;
    final r = p.raw;
    for (final k in ['preferred_name', 'bio', 'avatar_media_id', 'timezone']) {
      input(k).text = r[k] ?? '';
    }
    input('languages').text = r['languages'].join(', ');
    needs
      ..clear()
      ..addAll((r['accessibility_needs'] as List).cast<String>());
    channel = r['preferred_channel'];
    marketing = r['marketing_opt_in'];
    visible = r['public_profile'];
  }

  Future<void> load() =>
      run(() async => showProfile(await account(api.personalProfile)));
  Future<void> showContacts() => run(() async {
    final list = await account(api.privateContacts);
    reset();
    profile = null;
    contacts = list;
  });
  Future<void> eligibility() => run(() async {
    status = null;
    final result = await account(api.ownerEligibility);
    reset();
    profile = null;
    contacts = null;
    status = result;
  });

  String label(String s) => s.replaceAll('_', ' ').toLowerCase();
  String requirement(String s) => switch (s) {
    'IDENTITY_VERIFIED' => 'Complete identity verification',
    'ACCOUNT_ACTIVE' => 'Activate your owner account',
    _ => label(s),
  };
  List<Widget> checks(OwnerEligibility s) => [
    Text(
      'Personal account checks',
      style: Theme.of(context).textTheme.titleLarge,
    ),
    Text(
      'Account · ${label(s.raw["status"])}\nIdentity · ${label(s.raw["identity_verification_status"])}',
    ),
    for (final date in [
      'identity_verification_expires_at',
      'closure_effective_at',
    ])
      if (s.raw[date] != null)
        Text(
          '${date.startsWith("identity") ? "Identity expiry" : "Closure effective"} · ${DateTime.parse(s.raw[date]).toLocal()}',
        ),
    const Text(
      'Each transaction has additional checks for the property and your authority to act.',
    ),
    for (final gate in s.gates)
      ListTile(
        contentPadding: EdgeInsets.zero,
        leading: Icon(
          gate['allowed'] ? Icons.check_circle_outline : Icons.lock_outline,
        ),
        title: Text(
          gate['action'] == 'LISTING_PUBLISH'
              ? 'Publish a listing'
              : label(gate['action']),
        ),
        subtitle: Text(
          gate['allowed']
              ? 'Account checks met'
              : (gate['missing'] as List)
                    .cast<String>()
                    .map(requirement)
                    .join(' · '),
        ),
      ),
    Text(
      'Activation · ${label(s.raw["activation_rule"])} · Policy ${s.raw["policy_version"]}',
    ),
  ];
  Future<void> save() => run(() async {
    final languages = value(
      'languages',
    ).split(',').map((s) => s.trim()).where((s) => s.isNotEmpty).toList();
    if (languages.length > 10 ||
        languages.any((l) => !RegExp(r'^[a-z]{2}(-[A-Z]{2})?$').hasMatch(l))) {
      error = 'Enter up to ten language codes such as en-NG, ha, ig or yo.';
      return;
    }
    if (!RegExp(
      r'^[A-Za-z_]+(/[A-Za-z0-9_+-]+){0,2}$',
    ).hasMatch(value('timezone'))) {
      error = 'Enter a time zone such as Africa/Lagos.';
      return;
    }
    if (optional('avatar_media_id') != null &&
        !uuidV7.hasMatch(value('avatar_media_id'))) {
      error = 'Check the reference of your approved image.';
      return;
    }
    final data = <String, dynamic>{
      'preferred_name': optional('preferred_name'),
      'bio': optional('bio'),
      'avatar_media_id': optional('avatar_media_id'),
      'timezone': value('timezone'),
      'languages': languages,
      'preferred_channel': channel,
      'accessibility_needs': needs.toList(),
      'marketing_opt_in': marketing,
      'public_profile': visible,
    };
    final key = keyFor(['profile', profile!.owner, profile!.version, data]);
    showProfile(
      await account(
        (s) => api.personalProfile(s, before: profile, input: data, key: key),
      ),
    );
    message = 'Personal property profile saved.';
  });
  Future<void> add() => run(() async {
    final data = <String, dynamic>{
      'contact_type': kind,
      for (final k in ['name', 'label', 'relationship', 'email', 'phone'])
        k: optional(k),
    };
    final key = keyFor(['add', data]);
    final saved = await account((s) => api.addPrivateContact(s, data, key));
    reset();
    contacts = [saved, ...contacts!.where((c) => c.id != saved.id)];
    message = 'Contact added.';
  });
  Future<void> remove(PrivateContact c) async {
    final yes = await showDialog<bool>(
      context: context,
      builder: (dialog) => AlertDialog(
        title: const Text('Remove private contact?'),
        content: Text('Remove ${c.title} from your private contacts?'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialog, false),
            child: const Text('Keep contact'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(dialog, true),
            child: const Text('Remove contact'),
          ),
        ],
      ),
    );
    if (!active || yes != true) return;
    await run(() async {
      final key = keyFor(['remove', c.id]);
      await account((s) => api.removePrivateContact(s, c, key));
      contacts = contacts!.where((e) => e.id != c.id).toList();
      message = 'Contact removed.';
    });
  }

  Widget field(String name, String label, {int? max, TextInputType? type}) =>
      TextField(
        key: ValueKey(name),
        controller: input(name),
        enabled: !busy,
        decoration: InputDecoration(labelText: label),
        maxLength: max,
        keyboardType: type,
        maxLines: name == 'bio' ? 4 : 1,
      );
  Widget menu(
    String label,
    String current,
    Map<String, String> values,
    ValueChanged<String> change,
  ) => DropdownButtonFormField<String>(
    key: ValueKey(label + current),
    isExpanded: true,
    initialValue: current,
    decoration: InputDecoration(labelText: label),
    items: [
      for (final v in values.entries)
        DropdownMenuItem(value: v.key, child: Text(v.value)),
    ],
    onChanged: busy ? null : (s) => setState(() => change(s!)),
  );
  Widget button(String text, VoidCallback action) =>
      OutlinedButton(onPressed: busy ? null : action, child: Text(text));
  List<Widget> edit(PersonalProfile p) => [
    Text(
      '${p.raw["display_name"]} · ${p.version == 0 ? "First setup" : "Revision ${p.version}"}',
    ),
    field('preferred_name', 'Preferred name', max: 120),
    field('languages', 'Language codes · en-NG, ha, ig, yo'),
    field('timezone', 'Owner time zone', max: 64),
    menu(
      'Preferred communication',
      channel,
      preferredChannels,
      (v) => channel = v,
    ),
    field('bio', 'About you', max: 2000),
    field('avatar_media_id', 'Approved photo reference (optional)'),
    Text(
      'Accessibility preferences',
      style: Theme.of(context).textTheme.titleLarge,
    ),
    const Text(
      'These preferences stay with your profile. This device has separate display settings.',
    ),
    Wrap(
      spacing: 8,
      children: [
        for (final k in accessibilityChoices)
          FilterChip(
            label: Text(k.replaceAll('_', ' ').toLowerCase()),
            selected: needs.contains(k),
            onSelected: busy
                ? null
                : (selected) => setState(() {
                    if (selected) {
                      needs.add(k);
                    } else {
                      needs.remove(k);
                    }
                  }),
          ),
      ],
    ),
    SwitchListTile(
      title: const Text('Make my owner profile public'),
      value: visible,
      onChanged: busy ? null : (v) => setState(() => visible = v),
    ),
    SwitchListTile(
      title: const Text('Receive marketing updates'),
      value: marketing,
      onChanged: busy ? null : (v) => setState(() => marketing = v),
    ),
    FilledButton(
      onPressed: busy ? null : save,
      child: const Text('Save owner profile'),
    ),
    button('Reload saved profile', load),
  ];
  List<Widget> privateView() => [
    const Text(
      'These contacts are for reference only. They cannot sign in, recover your account or act on your behalf.',
    ),
    if (adding) ...[
      menu('Contact type', kind, contactTypes, (s) => kind = s),
      field('name', 'Contact name', max: 120),
      field('relationship', 'Relationship', max: 60),
      field('label', 'Contact label', max: 60),
      field('email', 'Contact email', type: TextInputType.emailAddress),
      field('phone', 'Contact phone (+234…)', type: TextInputType.phone),
      FilledButton(
        onPressed: busy ? null : add,
        child: const Text('Save private contact'),
      ),
      button('Cancel contact', () => setState(reset)),
    ] else ...[
      if (contacts!.isEmpty) const Text('No additional contacts saved.'),
      for (final c in contacts!)
        ListTile(
          title: Text(c.title),
          subtitle: Text(
            [
              contactTypes[c.raw['contact_type']],
              c.raw['relationship'],
              c.raw['label'],
              c.raw['email'],
              c.raw['phone'],
              c.raw['verified'] ? 'Contact confirmed' : 'Unconfirmed contact',
            ].whereType<String>().join(' · '),
          ),
          trailing: IconButton(
            tooltip: 'Remove ${c.title}',
            icon: const Icon(Icons.person_remove_outlined),
            onPressed: busy ? null : () => remove(c),
          ),
        ),
      button(
        'Add private contact',
        () => setState(() {
          reset();
          adding = true;
          kind = 'EMERGENCY';
        }),
      ),
      button('Reload contacts', showContacts),
    ],
  ];
  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: widget.session,
    builder: (context, _) {
      if (masked || !active) return const SizedBox.shrink();
      final children = <Widget>[
        const Text(
          'Personal workspace · Sign-in details are managed separately.',
        ),
        if (busy) const LinearProgressIndicator(),
        if (error != null || message != null)
          Semantics(liveRegion: true, child: Text(error ?? message!)),
        if (!adding) ...[
          if (profile == null) button('Edit owner profile', load),
          if (contacts == null) button('Private contacts', showContacts),
          button(
            status != null
                ? 'Refresh account checks'
                : 'Check account eligibility',
            eligibility,
          ),
        ],
        if (status != null)
          ...checks(status!)
        else if (profile != null)
          ...edit(profile!)
        else if (contacts != null)
          ...privateView(),
      ];
      return Scaffold(
        appBar: AppBar(
          title: Text(contacts == null ? 'Owner profile' : 'Private contacts'),
        ),
        body: SafeArea(
          child: ListView.separated(
            controller: scroll,
            padding: const EdgeInsets.all(20),
            itemCount: children.length,
            itemBuilder: (_, index) => children[index],
            separatorBuilder: (_, _) => const SizedBox(height: 14),
          ),
        ),
      );
    },
  );
}
