part of 'main.dart';

typedef StaffLink = ({String id, String token});
StaffLink? staffLink(String text) {
  final uri = Uri.tryParse(text.trim());
  if (uri == null ||
      uri.scheme != 'https' ||
      !uri.hasAuthority ||
      uri.userInfo.isNotEmpty) {
    return null;
  }
  final id = uri.queryParameters['invitation_id'] ?? '',
      token = uri.queryParameters['token'] ?? '';
  if (!RegExp(
        r'^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-7[a-fA-F0-9]{3}-[89aAbB][a-fA-F0-9]{3}-[a-fA-F0-9]{12}$',
      ).hasMatch(id) ||
      !RegExp(r'^[A-Za-z0-9_-]{20,128}$').hasMatch(token)) {
    return null;
  }
  return (id: id, token: token);
}

bool inTerm(P144ResultItemsItem m) {
  final now = DateTime.now();
  return m.state == 'ACTIVE' &&
      !DateTime.parse(m.effective_from).isAfter(now) &&
      (m.effective_to == null || DateTime.parse(m.effective_to!).isAfter(now));
}

class FirmScope {
  final String id;
  final P098ResultItemsItem role;
  final P144ResultItemsItem? membership;
  const FirmScope(this.id, this.role, [this.membership]);
  bool can(String key) => role.capabilities?.contains(key) ?? false;
}

Future<FirmScope?> readScope(ManagerClient sdk, String id) async {
  try {
    final m = (await sdk.p144()).items
        .where((x) => x.firm_id == id && inTerm(x))
        .firstOrNull;
    if (m == null) return null;
    final role = (await sdk.p098(
      path: P098Path({'firm_id': id}),
    )).items.where((r) => r.id == m.role_id).firstOrNull;
    return role == null ? null : FirmScope(id, role, m);
  } on GatewayError catch (e) {
    if ([403, 404].contains(e.status)) {
      return null;
    }
    rethrow;
  }
}

/// Keep an open form intact while its authority is unchanged. The service
/// separately checks each operation, including saved work uploaded later.
class FirmWatch extends StatefulWidget {
  final FirmScope scope;
  final ManagerClient sdk;
  final VoidCallback invalidate;
  final Widget child;
  const FirmWatch(
    this.scope,
    this.sdk,
    this.invalidate,
    this.child, {
    super.key,
  });
  @override
  State<FirmWatch> createState() => _FirmWatchState();
}

class _FirmWatchState extends State<FirmWatch> with WidgetsBindingObserver {
  bool checking = false, closed = false;
  late final Timer timer;
  Timer? expiry;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    timer = Timer.periodic(const Duration(seconds: 12), (_) => check());
    final end = widget.scope.membership?.effective_to;
    if (end != null) {
      expiry = Timer(
        DateTime.parse(end).difference(DateTime.now()),
        invalidate,
      );
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    timer.cancel();
    expiry?.cancel();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) unawaited(check());
  }

  void invalidate() {
    if (!mounted || closed) return;
    closed = true;
    Navigator.of(context).popUntil((route) => route.isFirst);
    widget.invalidate();
  }

  Future<void> check() async {
    if (!mounted || checking || closed) return;
    final initial = widget.scope.membership;
    if (initial == null || !inTerm(initial)) {
      invalidate();
      return;
    }
    if (WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed) {
      return;
    }
    checking = true;
    try {
      final snapshot = await widget.sdk.p144();
      if (!mounted) return;
      if (!snapshot.items.any(
        (m) =>
            m.id == initial.id &&
            m.firm_id == widget.scope.id &&
            m.version == initial.version &&
            m.scope_revision == initial.scope_revision &&
            m.role_id == initial.role_id &&
            inTerm(m),
      )) {
        invalidate();
      }
    } on GatewayError catch (e) {
      if ([401, 403, 404].contains(e.status)) invalidate();
    } catch (_) {
      // A transport failure is not proof of revocation. Keep the offline
      // visit lease and the known membership expiry, and retry next tick.
    } finally {
      checking = false;
    }
  }

  @override
  Widget build(BuildContext context) => widget.child;
}

class WorkspacePicker extends StatelessWidget {
  const WorkspacePicker(this.g, this.scope, this.select, {super.key});
  final Gateway g;
  final FirmScope? scope;
  final ValueChanged<String?> select;
  @override
  Widget build(BuildContext context) => Load(() => g.sdk.p089(), (d) {
    if (d.items.isEmpty && scope == null) return const SizedBox.shrink();
    return Padding(
      padding: const EdgeInsets.only(bottom: 16),
      child: DropdownButtonFormField<String>(
        decoration: InputDecoration(
          labelText: 'Workspace',
          helperText: scope?.role.name,
        ),
        initialValue: d.items.any((r) => r.id == scope?.id) ? scope!.id : '',
        isExpanded: true,
        items: [
          const DropdownMenuItem(value: '', child: Text('My work')),
          for (final f in d.items)
            DropdownMenuItem(
              value: f.id,
              child: Text(f.legal_name, overflow: TextOverflow.ellipsis),
            ),
        ],
        onChanged: (v) => select(v == '' ? null : v),
      ),
    );
  });
}

class JoinCompany extends StatefulWidget {
  const JoinCompany(this.g, this.select, {super.key});
  final Gateway g;
  final ValueChanged<String?> select;
  @override
  State<JoinCompany> createState() => _JoinCompanyState();
}

class _JoinCompanyState extends State<JoinCompany> {
  late final input = TextEditingController(text: widget.g.staffInvite);
  int revision = 0;
  String? firm;
  @override
  void dispose() {
    input.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => ExpansionTile(
    initiallyExpanded: widget.g.staffInvite != null,
    title: const Text('Join a company'),
    children: [
      const Text(
        'Review the company and role in your invitation. Accept only if you recognise them. The invitation must match your verified email.',
      ),
      TextField(
        controller: input,
        obscureText: true,
        enableSuggestions: false,
        autocorrect: false,
        decoration: const InputDecoration(labelText: 'Invitation link'),
        onChanged: (_) => setState(() => revision++),
      ),
      NativeDecision(
        'Accept staff invitation',
        (key) async {
          final link = staffLink(input.text);
          if (link == null) {
            throw const GatewayError(400, 'INVALID_INVITATION');
          }
          final result = await widget.g.sdk.p257(
            key: key,
            path: P257Path({'invitation_id': link.id}),
            body: P257Body({'token': link.token}),
          );
          widget.g.staffInvite = null;
          firm = result.firm_id;
        },
        () => widget.select(firm),
        key: ValueKey(revision),
      ),
    ],
  );
}

class NewFirm extends StatefulWidget {
  const NewFirm(this.g, this.select, {super.key});
  final Gateway g;
  final ValueChanged<String?> select;
  @override
  State<NewFirm> createState() => _NewFirmState();
}

class _NewFirmState extends State<NewFirm> {
  String name = '', country = '', reg = '';
  int revision = 0;
  String? id;
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Register a management company'),
    children: [
      for (final field in [
        'Legal name',
        'Registration number',
        'Two-letter country code',
      ])
        TextField(
          decoration: InputDecoration(labelText: field),
          onChanged: (v) => setState(() {
            if (field == 'Legal name') {
              name = v.trim();
            } else if (field == 'Registration number') {
              reg = v.trim();
            } else {
              country = v.trim().toUpperCase();
            }
            revision++;
          }),
        ),
      NativeDecision(
        'Create firm',
        (key) async {
          if (name.length < 2 || country.length != 2 || reg.isEmpty) {
            throw const GatewayError(400, 'INVALID_INPUT');
          }
          final firm = await widget.g.sdk.p090(
            key: key,
            body: P090Body({
              'legal_name': name,
              'registration_number': reg,
              'country_code': country,
            }),
          );
          id = firm.id;
        },
        () => widget.select(id),
        key: ValueKey(revision),
      ),
    ],
  );
}

class CompanyView extends StatefulWidget {
  const CompanyView(this.g, this.scope, this.actor, this.reload, {super.key});
  final String actor;
  final Gateway g;
  final FirmScope scope;
  final VoidCallback reload;
  @override
  State<CompanyView> createState() => _CompanyState();
}

class _CompanyState extends State<CompanyView> {
  String email = '', role = '', branch = '', team = '';
  int revision = 0;
  @override
  Widget build(BuildContext context) {
    final sdk = widget.g.sdk, scope = widget.scope;
    final path = {'firm_id': scope.id};
    final canManage = scope.can('staff.manage');
    return ExpansionTile(
      title: const Text('Company & staff'),
      children: [
        Load(
          () => sdk.p091(path: P091Path(path)),
          (f) => Column(
            children: [
              ListTile(
                title: Text(f.legal_name),
                subtitle: Text(title(f.state)),
              ),
              if (f.state == 'ACTIVE') ...[
                if (canManage || scope.can('roles.manage'))
                  _ConfirmIdentity(sdk),
                FirmSettings(sdk, scope, f, widget.reload),
              ],
              if (canManage && f.state == 'ACTIVE') ...[
                ExpansionTile(
                  title: const Text('Invite a colleague'),
                  children: [
                    TextField(
                      keyboardType: TextInputType.emailAddress,
                      decoration: const InputDecoration(
                        labelText: 'Work email',
                      ),
                      onChanged: (v) => setState(() {
                        email = v.trim();
                        revision++;
                      }),
                    ),
                    Load(
                      () => sdk.p098(path: P098Path(path)),
                      (r) => DropdownButtonFormField<String>(
                        decoration: const InputDecoration(labelText: 'Role'),
                        isExpanded: true,
                        items: [
                          for (final x in r.items.where(
                            (x) => x.capabilities?.every(scope.can) ?? false,
                          ))
                            DropdownMenuItem(value: x.id, child: Text(x.name)),
                        ],
                        onChanged: (v) => setState(() {
                          role = v!;
                          revision++;
                        }),
                      ),
                    ),
                    Load(
                      () => sdk.p093(path: P093Path(path)),
                      (r) => DropdownButtonFormField<String>(
                        decoration: const InputDecoration(labelText: 'Branch'),
                        isExpanded: true,
                        items: [
                          const DropdownMenuItem(
                            value: '',
                            child: Text('Unassigned'),
                          ),
                          for (final x in r.items.where((x) => x.active))
                            DropdownMenuItem(value: x.id, child: Text(x.name)),
                        ],
                        onChanged: (v) => setState(() {
                          branch = v!;
                          revision++;
                        }),
                      ),
                    ),
                    Load(
                      () => sdk.p105(path: P105Path(path)),
                      (r) => DropdownButtonFormField<String>(
                        decoration: const InputDecoration(labelText: 'Team'),
                        isExpanded: true,
                        items: [
                          const DropdownMenuItem(
                            value: '',
                            child: Text('Unassigned'),
                          ),
                          for (final x in r.items.where((x) => x.active))
                            DropdownMenuItem(value: x.id, child: Text(x.name)),
                        ],
                        onChanged: (v) => setState(() {
                          team = v!;
                          revision++;
                        }),
                      ),
                    ),
                    NativeDecision(
                      'Send staff invitation',
                      (key) async {
                        if (role.isEmpty || !email.contains('@')) {
                          throw const GatewayError(400, 'INVALID_INPUT');
                        }
                        await sdk.p103(
                          path: P103Path(path),
                          key: key,
                          body: P103Body({
                            'email': email,
                            'role_id': role,
                            if (branch.isNotEmpty) 'branch_id': branch,
                            if (team.isNotEmpty) 'team_id': team,
                          }),
                        );
                      },
                      widget.reload,
                      key: ValueKey(revision),
                    ),
                  ],
                ),
              ],
            ],
          ),
        ),
        if (canManage)
          Load(
            () => sdk.p102(path: P102Path(path)),
            (r) => ExpansionTile(
              title: Text('Invitations · ${r.items.length}'),
              children: [
                for (final x in r.items)
                  Column(
                    children: [
                      ListTile(
                        title: Text(x.email),
                        subtitle: Text(
                          '${title(x.state)} · ${when(x.expires_at)}',
                        ),
                      ),
                      if (x.state == 'PENDING')
                        NativeDecision(
                          'Withdraw invitation',
                          (key) async {
                            await sdk.p104(
                              key: key,
                              path: P104Path({...path, 'invitation_id': x.id}),
                            );
                          },
                          widget.reload,
                          key: ValueKey(x.id),
                        ),
                    ],
                  ),
              ],
            ),
          ),
        Load(
          () => sdk.p095(path: P095Path(path)),
          (m) => Column(
            children: [
              ExpansionTile(
                title: Text('Members · ${m.items.length}'),
                children: [
                  for (final person in m.items)
                    StaffDetail(
                      sdk,
                      scope,
                      person,
                      m.items,
                      widget.actor,
                      widget.reload,
                      key: ValueKey(person.id),
                    ),
                ],
              ),
              Load(
                () => sdk.p255(query: P255Query(path)),
                (s) => ExpansionTile(
                  title: Text('Shifts · ${s.items.length}'),
                  children: [
                    for (final shift in s.items)
                      ListTile(
                        title: Text(
                          m.items
                                  .where((p) => p.id == shift.membership_id)
                                  .firstOrNull
                                  ?.display_name ??
                              'Former member',
                        ),
                        subtitle: Text(
                          '${title(shift.kind)} · ${when(shift.starts_at)} – ${when(shift.ends_at)}',
                        ),
                      ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ],
    );
  }
}
