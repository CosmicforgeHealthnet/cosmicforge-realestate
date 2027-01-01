import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'account_settings.dart';
import 'canonical_models.dart';
import 'company_review.dart';
import 'team.dart';
import 'company_inventory.dart';
import 'company_offers.dart';
import 'my_authority.dart';
import 'customer_inbox.dart';
import 'supply.dart';
import 'projects.dart';
import 'passports.dart';
import 'gateway.dart';
import 'evidence_review.dart';
import 'models.dart';
import 'ownesto_theme.dart';
import 'owner_portfolio.dart';
import 'professional_services.dart';
import 'owner_reports.dart';
import 'owner_operations.dart';
import 'portfolio_home.dart';
import 'passwordless_entry.dart';
import 'account_recovery.dart';
import 'session_controller.dart';
import 'sales.dart';
import 'workspaces.dart';

class OwnestoApp extends StatefulWidget {
  const OwnestoApp({
    super.key,
    required this.gateway,
    required this.preferences,
    this.secureStorage = const FlutterSecureStorage(),
  });

  final Gateway gateway;
  final SharedPreferences preferences;
  final FlutterSecureStorage secureStorage;

  @override
  State<OwnestoApp> createState() => _OwnestoAppState();
}

class _OwnestoAppState extends State<OwnestoApp> with WidgetsBindingObserver {
  static const _refreshKey = 'ownesto.canonical.refresh';
  static const _appearanceKey = 'ownesto.appearance';
  static const _motionKey = 'ownesto.reducedMotion';
  static const _signedOutKey = 'ownesto.signedOut';

  final _navigatorKey = GlobalKey<NavigatorState>();
  late final SessionController _session;
  late ThemeMode _appearance;
  late bool _reducedMotion;
  bool _team = false,
      _claims = false,
      _sales = false,
      _transfers = false,
      _rights = false,
      _disputes = false,
      _managers = false;
  bool _supply = false;
  bool _projects = false;
  bool _passports = false;
  bool _inbox = false;
  bool _inventory = false;
  bool _offers = false;
  bool _authority = false;
  bool _professionals = false;
  bool _reports = false;
  OwnerTool? _tool;
  String? _toolStatus;
  bool _recovering = false;
  bool _review = false, _picking = false, _pickerCovered = false;
  WorkspaceSource? _companyReview;
  OwnerRecord? _property;
  String? _filter;

  void _openPortfolio(String? status) {
    if (_session.busy) return;
    _filter = status;
    unawaited(_session.open(Area.properties));
  }

  void _startReview([OwnerRecord? record]) => setState(() {
    _review = true;
    _property = record;
    _settings = false;
  });

  void _back() {
    if (_supply) {
      setState(() => _supply = false);
      return;
    }
    if (_projects) {
      setState(() => _projects = false);
      return;
    }
    if (_passports) {
      setState(() => _passports = false);
      return;
    }
    if (_inbox) {
      setState(() => _inbox = false);
      return;
    }
    if (_inventory) {
      setState(() => _inventory = false);
      return;
    }
    if (_offers) {
      setState(() => _offers = false);
      return;
    }
    if (_authority) {
      setState(() => _authority = false);
      return;
    }
    if (_professionals) {
      setState(() => _professionals = false);
      return;
    }
    if (_managers) {
      setState(() => _managers = false);
      return;
    }
    if (_disputes) {
      setState(() => _disputes = false);
      return;
    }
    if (_rights) {
      setState(() => _rights = false);
      return;
    }
    if (_transfers) {
      setState(() => _transfers = false);
      return;
    }
    if (_sales) {
      setState(() => _sales = false);
      return;
    }
    if (_claims) {
      setState(() => _claims = false);
      return;
    }
    if (_reports) {
      setState(() => _reports = false);
      return;
    }
    if (_tool != null) {
      setState(() => _tool = null);
      return;
    }
    if (_team) {
      setState(() => _team = false);
      return;
    }
    if (_review || _settings || _recovering || _companyReview != null) {
      setState(() {
        _recovering = false;
        _review = false;
        _property = null;
        _companyReview = null;
        _settings = false;
      });
    } else {
      unawaited(_session.open(Area.dashboard));
    }
  }

  bool _covered = false, _restoring = true, _settings = false;
  bool _hadSession = false, _signingOut = false;
  String? _notice;
  Future<void> _storageQueue = Future<void>.value();

  @override
  void initState() {
    super.initState();
    _appearance =
        ThemeMode.values
            .where(
              (value) =>
                  value.name == widget.preferences.getString(_appearanceKey),
            )
            .firstOrNull ??
        ThemeMode.system;
    _reducedMotion = widget.preferences.getBool(_motionKey) ?? false;
    _session = SessionController(
      widget.gateway,
      persistCanonical: _saveSession,
    );
    _session.addListener(_sessionChanged);
    WidgetsBinding.instance.addObserver(this);
    final route = WidgetsBinding.instance.platformDispatcher.defaultRouteName;
    if (route != '/') unawaited(_session.handleLink(route));
    unawaited(_restore());
  }

  Future<void> _saveSession(Session? value) {
    final work = _storageQueue.then((_) async {
      if (kIsWeb) return;
      if (value == null) {
        await widget.secureStorage.delete(key: _refreshKey);
      } else {
        await widget.secureStorage.write(
          key: _refreshKey,
          value: value.refreshToken,
        );
      }
    });
    _storageQueue = work.catchError((Object _) {});
    return work;
  }

  void _sessionChanged() {
    if (_session.current == null) {
      _filter = null;
      _supply = false;
      _projects = false;
      _passports = false;
      _inbox = false;
      _inventory = false;
      _offers = false;
      _authority = false;
      _professionals = false;
      _reports = false;
      _managers = false;
      _disputes = false;
      _rights = false;
      _transfers = false;
      _sales = false;
      _claims = false;
      _tool = null;
      _toolStatus = null;
      _team = false;
    }
    if (_hadSession && !_session.signedIn) {
      _hadSession = false;
      _review = false;
      _property = null;
      _companyReview = null;
      _settings = false;
      unawaited(
        _saveSession(null).catchError((Object _) {
          if (mounted) {
            setState(() => _notice = 'Secure storage could not be cleared.');
          }
        }),
      );
    } else if (_session.signedIn) {
      _hadSession = true;
    }
  }

  Future<void> _restore() async {
    try {
      if (kIsWeb || widget.preferences.getBool(_signedOutKey) == true) return;
      final refresh = await widget.secureStorage.read(key: _refreshKey);
      if (refresh == null || !mounted) return;
      await _session.adoptCanonical(
        await widget.gateway.restoreCanonical(refresh),
      );
    } on Problem catch (error) {
      if (error == Problem.expired || error == Problem.revoked) {
        await _saveSession(null);
      }
      if (mounted) setState(() => _notice = error.message);
    } catch (_) {
      if (mounted) {
        setState(
          () => _notice =
              'Could not restore secure sign-in. You can sign in again.',
        );
      }
    } finally {
      if (mounted) setState(() => _restoring = false);
    }
  }

  Future<void> _authenticate(Map<String, dynamic> tokens) async {
    final session = widget.gateway.readCanonicalSession(tokens);
    await _session.adoptCanonical(session);
    if (_session.signedIn) {
      await widget.preferences.remove(_signedOutKey);
    }
    if (mounted) setState(() => _notice = null);
  }

  Future<void> _logout() async {
    if (_signingOut) return;
    setState(() {
      _signingOut = true;
      _settings = false;
      _notice = null;
    });
    try {
      await widget.preferences.setBool(_signedOutKey, true);
      await _session.logout();
      await _saveSession(null);
    } catch (_) {
      _session.revoke();
      if (mounted) {
        setState(() => _notice = 'Secure storage could not be cleared.');
      }
    } finally {
      if (mounted) setState(() => _signingOut = false);
    }
  }

  Future<void> _appearanceChanged(ThemeMode mode) async {
    setState(() => _appearance = mode);
    try {
      if (!await widget.preferences.setString(_appearanceKey, mode.name)) {
        throw StateError('save');
      }
    } catch (_) {
      if (mounted) {
        setState(() => _notice = 'Appearance was changed for this session.');
      }
    }
  }

  Future<void> _motionChanged(bool enabled) async {
    setState(() => _reducedMotion = enabled);
    try {
      if (!await widget.preferences.setBool(_motionKey, enabled)) {
        throw StateError('save');
      }
    } catch (_) {
      if (mounted) {
        setState(
          () => _notice = 'Motion preference was changed for this session.',
        );
      }
    }
  }

  @override
  Future<bool> didPushRouteInformation(RouteInformation info) {
    if (info.uri.scheme != 'cosmicforge-po') return Future.value(false);
    return _session.handleLink(info.uri.toString());
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (_picking || _pickerCovered) {
      // The OS file sheet temporarily covers the activity. Keep only the
      // active review mounted and obtain a fresh grant before sending bytes.
      setState(() => _pickerCovered = state != AppLifecycleState.resumed);
      return;
    }
    if (state == AppLifecycleState.inactive ||
        state == AppLifecycleState.paused ||
        state == AppLifecycleState.hidden) {
      if (!_covered) {
        _session.suspend();
        _navigatorKey.currentState?.popUntil((route) => route.isFirst);
        setState(() {
          _covered = true;
          _review = false;
          _property = null;
          _companyReview = null;
          _settings = false;
        });
      }
    } else if (state == AppLifecycleState.resumed && _covered) {
      setState(() => _covered = false);
      if (_session.signedIn) unawaited(_session.chooseWorkspace());
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _session.removeListener(_sessionChanged);
    _session.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => MaterialApp(
    title: 'Ownesto',
    navigatorKey: _navigatorKey,
    debugShowCheckedModeBanner: false,
    theme: ownestoTheme(Brightness.light),
    darkTheme: ownestoTheme(Brightness.dark),
    themeMode: _appearance,
    initialRoute: '/',
    builder: (context, child) {
      final media = MediaQuery.of(context);
      return MediaQuery(
        data: media.copyWith(
          disableAnimations: media.disableAnimations || _reducedMotion,
        ),
        child: Offstage(offstage: _pickerCovered, child: child!),
      );
    },
    home: ListenableBuilder(
      listenable: _session,
      builder: (context, _) {
        if (_covered || _signingOut) return const Scaffold();
        final current = _session.current;
        final guide = _session.scope == null
            ? null
            : WorkspaceGuide(widget.preferences, _session.scope!);
        final inner =
            _supply ||
            _projects ||
            _passports ||
            _inbox ||
            _inventory ||
            _offers ||
            _authority ||
            _professionals ||
            _reports ||
            _managers ||
            _disputes ||
            _rights ||
            _transfers ||
            _sales ||
            _claims ||
            _tool != null ||
            _team ||
            _companyReview != null ||
            _recovering ||
            _review ||
            _settings ||
            (current != null && _session.area != Area.dashboard);
        return PopScope(
          canPop: !inner,
          onPopInvokedWithResult: (popped, _) {
            if (popped || !inner) return;
            _back();
          },
          child: Scaffold(
            appBar: AppBar(
              leading: inner ? BackButton(onPressed: _back) : null,
              title: const OwnestoLogo(),
              actions: [
                if (current != null && !_review)
                  IconButton(
                    onPressed: _session.busy
                        ? null
                        : () {
                            setState(() => _settings = false);
                            unawaited(_session.chooseWorkspace());
                          },
                    icon: const Icon(Icons.swap_horiz),
                    tooltip: 'Switch workspace',
                  ),
                if (!_supply &&
                    !_projects &&
                    !_passports &&
                    !_inbox &&
                    !_inventory &&
                    !_offers &&
                    !_authority &&
                    !_professionals &&
                    !_reports &&
                    !_managers &&
                    !_disputes &&
                    !_rights &&
                    !_transfers &&
                    !_sales &&
                    !_claims &&
                    _tool == null &&
                    !_team &&
                    !_settings &&
                    !_review &&
                    !_recovering &&
                    _companyReview == null)
                  IconButton(
                    onPressed: () => setState(() => _settings = true),
                    icon: const Icon(Icons.settings_outlined),
                    tooltip: 'Settings',
                  ),
                if (_session.signedIn)
                  IconButton(
                    onPressed: _logout,
                    icon: const Icon(Icons.logout),
                    tooltip: 'Sign out',
                  ),
              ],
            ),
            body: SafeArea(
              child: Center(
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 720),
                  child: Column(
                    children: [
                      if (_restoring || _session.busy)
                        const LinearProgressIndicator(),
                      if ((_notice ?? _session.problem?.message)
                          case final message?)
                        Padding(
                          padding: const EdgeInsets.all(16),
                          child: Semantics(
                            liveRegion: true,
                            child: Text(message),
                          ),
                        ),
                      Expanded(
                        child: _restoring
                            ? const Center(
                                child: Text('Checking your session…'),
                              )
                            : _settings
                            ? _deviceSettings(context)
                            : !_session.signedIn && _recovering
                            ? AccountRecovery(
                                api: widget.gateway,
                                storage: widget.secureStorage,
                                picking: (v) => _picking = v,
                                exit: _back,
                              )
                            : !_session.signedIn
                            ? PasswordlessEntry(
                                recover: () =>
                                    setState(() => _recovering = true),
                                request: widget.gateway.canonicalAuth,
                                onAuthenticated: _authenticate,
                              )
                            : _companyReview != null
                            ? CompanyReview(
                                key: ValueKey(_companyReview!.organisationId),
                                source: _companyReview!,
                                session: _session,
                                api: widget.gateway,
                                picking: (v) => _picking = v,
                                back: _back,
                              )
                            : _review
                            ? EvidenceReview(
                                gateway: widget.gateway,
                                session: _session,
                                picking: (v) => _picking = v,
                                property: _property,
                                done: _back,
                              )
                            : current?.kind == WorkspaceKind.individual &&
                                  _session.area == Area.verification
                            ? EvidenceReview(
                                gateway: widget.gateway,
                                session: _session,
                                picking: (v) => _picking = v,
                                done: () =>
                                    unawaited(_session.chooseWorkspace()),
                              )
                            : current?.kind == WorkspaceKind.business &&
                                  current?.role == 'REPRESENTATIVE' &&
                                  _team
                            ? TeamDirectory(
                                key: ValueKey(_session.scope),
                                session: _session,
                                api: widget.gateway,
                                workspace: TeamContext.active(current!),
                              )
                            : current?.kind == WorkspaceKind.individual &&
                                  _tool != null
                            ? OwnerOperations(
                                key: ValueKey(_session.scope),
                                session: _session,
                                api: widget.gateway,
                                tool: _tool!,
                                picking: (v) => _picking = v,
                                status: _toolStatus,
                              )
                            : current != null && _session.area == Area.dashboard
                            ? _managers &&
                                      current.kind ==
                                          WorkspaceKind.individual &&
                                      current.role == 'OWNER'
                                  ? ManagerPanel(
                                      guide: guide,
                                      picking: (v) => _picking = v,
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                    )
                                  : _disputes &&
                                        current.kind ==
                                            WorkspaceKind.individual &&
                                        current.role == 'OWNER'
                                  ? DisputesPanel(
                                      picking: (v) => _picking = v,
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                    )
                                  : _rights &&
                                        current.kind ==
                                            WorkspaceKind.individual &&
                                        current.role == 'OWNER'
                                  ? PartyRightsPanel(
                                      picking: (v) => _picking = v,
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                    )
                                  : _transfers &&
                                        current.kind ==
                                            WorkspaceKind.individual &&
                                        current.role == 'OWNER'
                                  ? TitleTransfersPanel(
                                      picking: (v) => _picking = v,
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                    )
                                  : _sales &&
                                        current.kind ==
                                            WorkspaceKind.individual &&
                                        current.role == 'OWNER'
                                  ? Sales(
                                      picking: (v) => _picking = v,
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                    )
                                  : _claims &&
                                        (current.role == 'OWNER' ||
                                            current.role == 'REPRESENTATIVE')
                                  ? PropertyClaims(
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                      picking: (v) => _picking = v,
                                    )
                                  : _supply
                                  ? Supply(
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                    )
                                  : _projects
                                  ? Projects(
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                    )
                                  : _passports
                                  ? Passports(
                                      picking: (v) => _picking = v,
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                    )
                                  : _inbox
                                  ? CustomerInbox(
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                      picking: (v) => _picking = v,
                                    )
                                  : _inventory &&
                                        current.kind == WorkspaceKind.business
                                  ? CompanyInventory(
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                    )
                                  : _offers &&
                                        current.kind == WorkspaceKind.business
                                  ? CompanyOffers(
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                    )
                                  : _authority &&
                                        current.kind == WorkspaceKind.business
                                  ? MyAuthority(
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                    )
                                  : _professionals
                                  ? ProfessionalServices(
                                      picking: (v) => _picking = v,
                                      guide: guide,
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      workspace: current,
                                    )
                                  : _reports &&
                                        current.kind == WorkspaceKind.individual
                                  ? OwnerReports(
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      picking: (v) => _picking = v,
                                    )
                                  : PortfolioHome(
                                      supply: () =>
                                          setState(() => _supply = true),
                                      projects: () =>
                                          setState(() => _projects = true),
                                      passports: () =>
                                          setState(() => _passports = true),
                                      inbox: () =>
                                          setState(() => _inbox = true),
                                      inventory: () =>
                                          setState(() => _inventory = true),
                                      offers: () =>
                                          setState(() => _offers = true),
                                      authority: () =>
                                          setState(() => _authority = true),
                                      professionals: () =>
                                          setState(() => _professionals = true),
                                      disputes: () =>
                                          setState(() => _disputes = true),
                                      managers: () =>
                                          setState(() => _managers = true),
                                      rights: () =>
                                          setState(() => _rights = true),
                                      transfers: () =>
                                          setState(() => _transfers = true),
                                      sales: () =>
                                          setState(() => _sales = true),
                                      claims: () =>
                                          setState(() => _claims = true),
                                      reports: () =>
                                          setState(() => _reports = true),
                                      operations: (tool, status) =>
                                          setState(() {
                                            _tool = tool;
                                            _toolStatus = status;
                                          }),
                                      team: () => setState(() => _team = true),
                                      key: ValueKey(_session.scope),
                                      session: _session,
                                      api: widget.gateway,
                                      guide: guide!,
                                      open: _openPortfolio,
                                      settings: () =>
                                          setState(() => _settings = true),
                                    )
                            : current?.kind == WorkspaceKind.individual &&
                                  _session.area == Area.properties
                            ? OwnerPortfolio(
                                picking: (v) => _picking = v,
                                guide: guide,
                                status: _filter,
                                onReview: _startReview,
                                key: ValueKey(_session.scope),
                                session: _session,
                                gateway: widget.gateway,
                              )
                            : current != null
                            ? WorkspacePanel(
                                api: widget.gateway,
                                key: ValueKey(_session.scope),
                                session: _session,
                                theme: _appearance,
                                onTheme: _appearanceChanged,
                              )
                            : _CanonicalWorkspaces(
                                verify: _startReview,
                                review: (source) =>
                                    setState(() => _companyReview = source),
                                controller: _session,
                                gateway: widget.gateway,
                              ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        );
      },
    ),
  );

  Widget _deviceSettings(BuildContext context) => ListView(
    padding: const EdgeInsets.all(24),
    children: [
      Text('Settings', style: Theme.of(context).textTheme.headlineMedium),
      const SizedBox(height: 24),
      DropdownButtonFormField<ThemeMode>(
        initialValue: _appearance,
        decoration: const InputDecoration(labelText: 'Appearance'),
        items: const [
          DropdownMenuItem(value: ThemeMode.system, child: Text('System')),
          DropdownMenuItem(value: ThemeMode.light, child: Text('Light')),
          DropdownMenuItem(value: ThemeMode.dark, child: Text('Dark')),
        ],
        onChanged: (mode) {
          if (mode != null) unawaited(_appearanceChanged(mode));
        },
      ),
      const SizedBox(height: 12),
      SwitchListTile(
        contentPadding: EdgeInsets.zero,
        title: const Text('Reduce motion'),
        value: _reducedMotion,
        onChanged: _motionChanged,
      ),
      const SizedBox(height: 12),
      const Text('English (Nigeria) · Metric units'),
      if (_session.signedIn)
        ListTile(
          leading: const Icon(Icons.verified_user_outlined),
          title: const Text('Identity verification'),
          onTap: _session.busy ? null : _startReview,
        ),
      if (_session.signedIn)
        MobileAccountSettings(
          controller: _session,
          gateway: widget.gateway,
          picking: (v) => _picking = v,
        ),
    ],
  );
}

class _CanonicalWorkspaces extends StatefulWidget {
  const _CanonicalWorkspaces({
    required this.controller,
    required this.gateway,
    required this.verify,
    required this.review,
  });
  final VoidCallback verify;
  final ValueChanged<WorkspaceSource> review;
  final SessionController controller;
  final Gateway gateway;

  @override
  State<_CanonicalWorkspaces> createState() => _CanonicalWorkspacesState();
}

class _CanonicalWorkspacesState extends State<_CanonicalWorkspaces> {
  late Future<List<WorkspaceSource>?> _sources;
  bool _working = false;
  String? _notice;
  ({String name, String key})? _companyIntent;

  @override
  void initState() {
    super.initState();
    _sources = _list();
  }

  Future<List<WorkspaceSource>?> _list() async {
    // Defer controller notifications until after the initial widget build.
    await Future<void>.delayed(Duration.zero);
    if (mounted) await widget.controller.waitUntilIdle();
    if (!mounted) return null;
    return widget.controller.canonicalRequest(widget.gateway.workspaceSources);
  }

  Future<void> _select(WorkspaceSource source) async {
    if (_working) return;
    setState(() => _working = true);
    try {
      final workspaceId =
          source.workspaceId ??
          (await widget.controller.canonicalRequest(
            (session) => widget.gateway.adoptOrigin(session, source),
          ))?.id;
      if (workspaceId != null && mounted) {
        await widget.controller.chooseWorkspace();
        await widget.controller.select(workspaceId);
      }
    } finally {
      if (mounted) setState(() => _working = false);
    }
  }

  Future<void> _company({required bool invitation}) async {
    final value = await showModalBottomSheet<String>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      builder: (_) => _CompanySheet(invitation: invitation),
    );
    if (!mounted || value == null) return;
    setState(() => _working = true);
    final result = await widget.controller.canonicalRequest((session) async {
      if (invitation) {
        await widget.gateway.acceptCanonicalInvitation(session, value);
      } else {
        if (_companyIntent?.name != value) {
          _companyIntent = (name: value, key: widget.gateway.newIntent());
        }
        await widget.gateway.createCanonicalCompany(
          session,
          value,
          _companyIntent!.key,
        );
        _companyIntent = null;
      }
      return true;
    });
    if (!mounted) return;
    setState(() {
      _working = false;
      if (result == true) {
        _notice = invitation
            ? 'Invitation accepted.'
            : 'Company created. Check its verification status below.';
        _sources = _list();
      }
    });
  }

  @override
  Widget build(BuildContext context) => FutureBuilder(
    future: _sources,
    builder: (context, snapshot) {
      final disabled = _working || widget.controller.busy;
      return ListView(
        padding: const EdgeInsets.all(24),
        children: [
          Text(
            'Your workspaces',
            style: Theme.of(context).textTheme.headlineMedium,
          ),
          const SizedBox(height: 12),
          const Text(
            'Choose the personal or company workspace you want to open.',
          ),
          const SizedBox(height: 16),
          if (_notice case final notice?)
            Semantics(liveRegion: true, child: Text(notice)),
          if (snapshot.connectionState == ConnectionState.waiting)
            const Text('Checking your workspaces…'),
          if (snapshot.data?.isEmpty == true)
            const Text('No workspaces are available for this account yet.'),
          if (snapshot.data?.any(
                (s) => s.origin == Origin.owner && !s.verified,
              ) ==
              true)
            FilledButton.icon(
              onPressed: disabled ? null : widget.verify,
              icon: const Icon(Icons.verified_user_outlined),
              label: const Text('Verify my identity'),
            ),
          for (final source in snapshot.data ?? const <WorkspaceSource>[])
            Card(
              child: ListTile(
                enabled: !disabled && source.verified,
                onTap: () => _select(source),
                leading: Icon(
                  source.origin == Origin.owner
                      ? Icons.home_outlined
                      : Icons.business_outlined,
                ),
                title: Text(source.name),
                subtitle: Text(
                  source.verified
                      ? source.role.toLowerCase()
                      : 'Verification required',
                ),
                trailing: source.verified
                    ? const Icon(Icons.chevron_right)
                    : null,
              ),
            ),
          for (final source in snapshot.data ?? const <WorkspaceSource>[])
            if (source.origin == Origin.business &&
                source.role == 'REPRESENTATIVE' &&
                source.organisationId != null)
              OutlinedButton.icon(
                icon: const Icon(Icons.verified_outlined),
                label: Text(
                  source.verified
                      ? 'Review verification for ${source.name}'
                      : 'Verify company · ${source.name}',
                ),
                onPressed: disabled ? null : () => widget.review(source),
              ),
          if (widget.controller.problem != null)
            TextButton(
              onPressed: disabled
                  ? null
                  : () => setState(() => _sources = _list()),
              child: const Text('Reload workspaces'),
            ),
          const SizedBox(height: 16),
          OutlinedButton.icon(
            onPressed: disabled ? null : () => _company(invitation: false),
            label: const Text('Create a company'),
            icon: const Icon(Icons.add_business_outlined),
          ),
          OutlinedButton.icon(
            onPressed: disabled ? null : () => _company(invitation: true),
            label: const Text('Accept an invitation'),
            icon: const Icon(Icons.mail_outline),
          ),
        ],
      );
    },
  );
}

class _CompanySheet extends StatefulWidget {
  const _CompanySheet({required this.invitation});
  final bool invitation;

  @override
  State<_CompanySheet> createState() => _CompanySheetState();
}

class _CompanySheetState extends State<_CompanySheet> {
  final _form = GlobalKey<FormState>();
  final _value = TextEditingController();

  @override
  void dispose() {
    _value.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => SafeArea(
    top: false,
    child: Padding(
      padding: EdgeInsets.fromLTRB(
        24,
        24,
        24,
        24 + MediaQuery.viewInsetsOf(context).bottom,
      ),
      child: Form(
        key: _form,
        child: Wrap(
          runSpacing: 16,
          children: [
            Text(
              widget.invitation ? 'Accept an invitation' : 'Create a company',
              style: Theme.of(context).textTheme.titleLarge,
            ),
            TextFormField(
              controller: _value,
              decoration: InputDecoration(
                labelText: widget.invitation
                    ? 'Invitation code'
                    : 'Company name',
              ),
              validator: (value) => value == null || value.trim().isEmpty
                  ? 'Enter the requested information.'
                  : null,
              maxLength: widget.invitation ? 2048 : 160,
            ),
            FilledButton(
              onPressed: () {
                if (_form.currentState!.validate()) {
                  Navigator.of(context).pop(_value.text.trim());
                }
              },
              child: Text(
                widget.invitation ? 'Accept invitation' : 'Create company',
              ),
            ),
          ],
        ),
      ),
    ),
  );
}
