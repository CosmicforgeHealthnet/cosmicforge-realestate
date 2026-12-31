import 'dart:async';

import 'package:flutter/foundation.dart';
import 'models.dart';

enum PortalScreen {
  signIn,
  challenge,
  chooser,
  workspace,
  secondarySignIn,
  businessSelection,
  consent,
}

/// Owned by one successful switch. Replacing a scope invalidates all references
/// held by previous screens. No upload payloads or credentials go into drafts.
class WorkspaceScope {
  WorkspaceScope(this.accountId, this.workspaceId);
  final String accountId, workspaceId;
  bool _closed = false;
  String _query = '';
  final Map<String, String> _drafts = {};
  final Set<String> _uploads = {};
  List<PropertySummary>? _properties;
  PropertySummary? _selected;
  PropertySummary? get selected => _selected;
  PropertyDetails? _details;
  PropertyDetails? get details => _details;
  InventoryPage? _inventory;
  InventoryPage? get inventory => _inventory;

  void _clearDetails() {
    _details = null;
    _inventory = null;
  }

  List<PropertySummary>? get properties => _properties;
  String get query => _query;
  String? draft(String name) => _drafts[name];
  Set<String> get uploadReferences => Set.unmodifiable(_uploads);

  void saveDraft(String name, String value) {
    if (!_closed) _drafts[name] = value;
  }

  void addUploadReference(String id) {
    if (!_closed) _uploads.add(id);
  }

  void _close() {
    _closed = true;
    _properties = null;
    _selected = null;
    _clearDetails();
    _query = '';
    _drafts.clear();
    _uploads.clear();
  }
}

class SessionController extends ChangeNotifier {
  SessionController(
    this._api, {
    DateTime Function()? clock,
    this.persistCanonical,
  }) : _clock = clock ?? DateTime.now;
  final PortalApi _api;

  // Only historical regression adapters implement this separate interface.
  HistoricalEntryApi get _historical {
    final api = _api;
    if (api is! HistoricalEntryApi) {
      throw Problem.denied;
    }
    return api as HistoricalEntryApi;
  }

  final DateTime Function() _clock;
  final Future<void> Function(Session?)? persistCanonical;
  Session? _session;
  Session? _accountCredential;

  Future<void> adoptCanonical(Session session) async {
    if (_session != null) return;
    await _run((epoch) async {
      if (session.workspaceId != null) throw Problem.contract;
      final account = await _api.account(session);
      _guard(epoch);
      await persistCanonical?.call(session);
      _guard(epoch);
      _accountCredential = session;
      _session = session;
      _account = account;
      await _list(epoch);
    });
  }

  Future<void> waitUntilIdle() {
    if (!_busy || _disposed) return Future<void>.value();
    final ready = Completer<void>();
    void settled() {
      if (_busy || ready.isCompleted) return;
      removeListener(settled);
      ready.complete();
    }

    addListener(settled);
    return ready.future;
  }

  Future<T?> scopedRequest<T>(
    Workspace workspace,
    Future<T> Function(Session) action, {
    bool write = false,
  }) async {
    final scope = _scope;
    if (scope == null ||
        workspace != _current ||
        !workspace.active ||
        _session?.workspaceId != workspace.id ||
        _session?.membershipVersion != workspace.membershipVersion) {
      return null;
    }
    T? result;
    await _run((epoch) async {
      result = await _authorized(epoch, action, replayRead: !write);
    });
    return _scope == scope ? result : null;
  }

  Future<T?> workspaceRequest<T>(Future<T> Function(Session) action) async {
    final scope = _scope;
    if (scope == null || _current?.kind != WorkspaceKind.individual) {
      return null;
    }
    // Origin grants require the account credential. The workspace token is
    // restricted to canonical property routes and cannot mint owner grants.
    final result = await canonicalRequest(action);
    return _scope == scope ? result : null;
  }

  Future<T?> canonicalRequest<T>(Future<T> Function(Session) action) async {
    T? value;
    await _run((epoch) async {
      final account = _accountCredential;
      if (account == null) throw Problem.expired;
      final active =
          account.expiresAt.isAfter(_clock().add(const Duration(seconds: 15)))
          ? account
          : await _refreshCanonical(account, epoch);
      final result = await action(active);
      _guard(epoch);
      value = result;
    });
    return value;
  }

  Future<Session> _refreshCanonical(Session previous, int epoch) async {
    final next = await _api.refresh(previous);
    _guard(epoch);
    await persistCanonical?.call(next);
    _guard(epoch);
    _accountCredential = next;
    if (_session?.workspaceId == null) _session = next;
    return next;
  }

  WorkspaceScope? _scope;
  Workspace? _current;
  Challenge? _challenge;
  List<Workspace> _workspaces = const [];
  Area _area = Area.dashboard;
  AccountStatus? _account;
  AccountStatus? get accountStatus => _account;
  Problem? _problem;
  bool _busy = false;
  int _epoch = 0;
  Destination? _destination;
  Enrollment? _enroll;
  EnrollmentReceipt? _receipt;
  bool _disposed = false;
  Origin? _primary;
  OriginProof? _secondary, _businessProof;
  List<Organisation> _organisations = const [];
  List<Organisation> get organisations => _organisations;
  final Set<Origin> _bound = {};
  bool _attaching = false, _create = false, _linked = false;
  bool get signedIn => _session != null;
  bool get attaching => _attaching;
  bool get linked => _linked;
  bool get supportsStaff => _api is BusinessStaffApi;
  bool get existingStaffLogin => _businessProof != null;
  bool get canSetup =>
      supportsStaff &&
      !signedIn &&
      !_attaching &&
      _businessProof?.setupOffered == true;
  bool _settingUp = false;
  bool get settingUp => _settingUp;
  AuthenticatorSetup? _setup;
  AuthenticatorSetup? get setup => _setup;
  List<String> _recovery = const [];
  List<String> get recovery => _recovery;

  bool get canAttach => _bound.length == 1;
  Origin? get primary => _primary;
  Origin? get secondaryOrigin => !_attaching
      ? null
      : _primary == Origin.owner
      ? Origin.business
      : Origin.owner;

  void startAttach() {
    if (_busy ||
        screen != PortalScreen.chooser ||
        _enroll != null ||
        _primary == null ||
        !canAttach) {
      return;
    }
    _destination = null;
    _attaching = true;
    _linked = false;
    _workspaces = const [];
    _problem = null;
    _emit();
  }

  void _clearAttach() {
    _businessProof = null;
    _settingUp = false;
    _setup = null;
    _recovery = const [];
    _organisations = const [];
    _secondary = null;
    _attaching = false;
    _challenge = null;
  }

  Future<void> cancelAttach() async {
    if (_busy || !_attaching) return;
    _clearAttach();
    await chooseWorkspace();
  }

  Future<void> attach({required bool consent}) async {
    final proof = _secondary;
    if (!_attaching ||
        !consent ||
        proof == null ||
        proof.origin != secondaryOrigin) {
      return;
    }
    await _run((epoch) async {
      // Consume the secondary proof once. An uncertain commit requires a
      // deliberate new sign-in, never automatic replay of account linking.
      try {
        await _authorized(
          epoch,
          (s) => _historical.link(s, proof, consent: consent),
          replayRead: false,
        );
        _guard(epoch);
        _linked = true;
        _bound.add(proof.origin);
      } finally {
        if (epoch == _epoch) _clearAttach();
      }
      await _list(epoch);
    });
  }

  WorkspaceScope? get scope => _scope;
  Workspace? get current => _current;
  Challenge? get challenge => _challenge;
  List<Workspace> get workspaces => _workspaces;
  Destination? get destination => _destination;
  Area get area => _area;
  Problem? get problem => _problem;
  bool get busy => _busy;
  Enrollment? get enrollment => _enroll;
  EnrollmentReceipt? get receipt => _receipt;
  bool hasProof(Enrollment kind) => switch (kind) {
    Enrollment.personal => _bound.contains(Origin.owner),
    Enrollment.organisation => _bound.contains(Origin.business),
    _ => true,
  };
  bool supports(Enrollment kind) => kind == Enrollment.invitation
      ? supportsStaff
      : hasProof(kind) &&
            _api is EnrollmentApi &&
            (_api as EnrollmentApi).available.contains(kind);

  void configure(Enrollment? choice) {
    if (_busy ||
        _settingUp ||
        _attaching ||
        _current != null ||
        _challenge != null) {
      return;
    }
    if (choice == Enrollment.invitation ||
        choice == null && _enroll == Enrollment.invitation) {
      if (!supportsStaff && !signedIn) return;
      _problem = null;
      _enroll = choice;
      _receipt = null;
      _destination = null;
      _emit();
      return;
    }
    if (_businessProof != null || _enroll == Enrollment.invitation) {
      return;
    }
    if (choice != null &&
        (choice == Enrollment.register) != (_session == null)) {
      return;
    }
    _problem = null;
    _enroll = choice;
    _receipt = null;
    _emit();
  }

  Future<void> acceptInvitation(
    StaffInvite invitation, {
    required bool confirmed,
  }) async {
    if (!confirmed ||
        !supportsStaff ||
        signedIn ||
        _attaching ||
        _settingUp ||
        _enroll != Enrollment.invitation ||
        _receipt != null) {
      return;
    }
    final proof = _businessProof;
    await _run((epoch) async {
      if (!invitation.valid(existing: proof != null)) throw Problem.invalid;
      await (_api as BusinessStaffApi).acceptStaffInvite(
        invitation,
        existing: proof,
      );
      _guard(epoch);
      // The origin requires a fresh login. Keep no credential, token, IDs or
      // inferred grants from an accepted invitation, even for an existing user.
      _reset(null);
      _enroll = Enrollment.invitation;
      _receipt = const EnrollmentReceipt('ACTIVE');
      _emit();
    });
  }

  void beginSetup() {
    if (!canSetup || _busy || _enroll != null || _settingUp) return;
    _settingUp = true;
    _problem = null;
    _emit();
  }

  Future<void> requestSetup(String password) async {
    if (!canSetup || !_settingUp || _setup != null || recovery.isNotEmpty) {
      return;
    }
    await _run((epoch) async {
      final result = await (_api as BusinessStaffApi).startAuthenticator(
        _businessProof!,
        password,
      );
      _guard(epoch);
      if (!result.expiresAt.isAfter(_clock())) throw Problem.expired;
      _setup = result;
    });
  }

  Future<void> confirmSetup(String code) async {
    if (!canSetup || !_settingUp || _setup == null || recovery.isNotEmpty) {
      return;
    }
    await _run((epoch) async {
      if (!_setup!.expiresAt.isAfter(_clock())) throw Problem.expired;
      final codes = await (_api as BusinessStaffApi).confirmAuthenticator(
        _businessProof!,
        code,
      );
      _guard(epoch);
      if (codes.isEmpty) throw Problem.contract;
      _setup = null;
      _recovery = List.unmodifiable(codes);
    });
  }

  void finishSetup() {
    if (!_settingUp || _busy) return;
    if (_setup != null || recovery.isNotEmpty) {
      _reset(null);
    } else {
      _settingUp = false;
      _problem = null;
    }
    _emit();
  }

  Future<void> enroll() async {
    final choice = _enroll;
    if (choice == null ||
        choice == Enrollment.register ||
        choice == Enrollment.invitation ||
        !supports(choice)) {
      return;
    }
    final personal = choice == Enrollment.personal;
    await _run((epoch) async {
      final result = await _authorized(
        epoch,
        (s) => (_api as EnrollmentApi).importWorkspace(
          s,
          personal ? Origin.owner : Origin.business,
        ),
        replayRead: false,
      );
      _guard(epoch);
      if (result.kind !=
              (personal ? WorkspaceKind.individual : WorkspaceKind.business) ||
          !result.active ||
          (personal
              ? result.role != 'OWNER'
              : !{'STAFF', 'REPRESENTATIVE'}.contains(result.role))) {
        throw Problem.contract;
      }
      _workspaces = const [];
      _enroll = null;
      _receipt = null;
      await _list(epoch);
      _guard(epoch);
      if (!_workspaces.any(
        (w) =>
            w.id == result.id &&
            w.active &&
            w.kind == result.kind &&
            w.role == result.role &&
            w.membershipVersion == result.membershipVersion,
      )) {
        throw Problem.denied;
      }
    });
  }

  Future<void> register(Registration details) async {
    if (_enroll != Enrollment.register || !supports(Enrollment.register)) {
      return;
    }
    await _run((epoch) async {
      if (details.name.isEmpty ||
          details.email.isEmpty ||
          details.password.isEmpty ||
          details.origin == Origin.business && details.organisation.isEmpty) {
        throw Problem.invalid;
      }
      _create = false;
      final result = await (_api as EnrollmentApi).register(details);
      _guard(epoch);
      if (result.challenge case final challenge?) {
        _enroll = null;
        _challenge = challenge;
      } else {
        _receipt = result;
      }
    });
  }

  PortalScreen get screen => _businessProof != null
      ? PortalScreen.businessSelection
      : _attaching && _challenge == null
      ? (_secondary == null
            ? PortalScreen.secondarySignIn
            : PortalScreen.consent)
      : switch ((_challenge, _session, _current)) {
          (Challenge _, _, _) => PortalScreen.challenge,
          (_, null, _) => PortalScreen.signIn,
          (_, _, null) => PortalScreen.chooser,
          _ => PortalScreen.workspace,
        };

  void _clearWorkspace() {
    _scope?._close();
    if (_accountCredential != null) _session = _accountCredential;
    _scope = null;
    _account = null;
    _current = null;
    _area = Area.dashboard;
  }

  void _reset(Problem? problem) {
    _epoch++;
    _busy = false;
    _clearWorkspace();
    _session = null;
    _accountCredential = null;
    _primary = null;
    _bound.clear();
    _clearAttach();
    _create = false;
    _linked = false;
    _workspaces = const [];
    _enroll = null;
    _receipt = null;
    _destination = null;
    _problem = problem;
  }

  void _emit() {
    if (!_disposed) notifyListeners();
  }

  // A delayed network completion cannot reinstall an earlier workspace
  // after logout, revocation, a link change or a new sign-in.
  void _guard(int epoch) {
    if (epoch != _epoch || _disposed) throw Problem.revoked;
  }

  Future<void> _run(Future<void> Function(int) operation) async {
    if (_busy || _disposed) return;
    final epoch = ++_epoch;
    _busy = true;
    _problem = null;
    _emit();
    try {
      await operation(epoch);
    } on Problem catch (error) {
      if (epoch != _epoch) return;
      if ({
        Problem.expired,
        Problem.revoked,
        Problem.contract,
        Problem.linking,
      }.contains(error)) {
        _reset(error);
        _emit();
      } else {
        _problem = error;
        if (error == Problem.denied) {
          _clearWorkspace();
          _workspaces = const [];
          _destination = null;
        }
      }
    } catch (_) {
      if (epoch == _epoch) {
        _reset(Problem.contract);
        _emit();
      }
    } finally {
      if (epoch == _epoch) {
        _busy = false;
        _emit();
      }
    }
  }

  Future<void> signIn(
    Origin origin,
    String email,
    String password, {
    bool createAccount = false,
  }) async {
    if (_enroll != null ||
        screen != PortalScreen.signIn &&
            screen != PortalScreen.secondarySignIn) {
      return;
    }
    if (_attaching && (origin != secondaryOrigin || createAccount)) return;
    await _run((epoch) async {
      if (email.trim().isEmpty || password.isEmpty) throw Problem.invalid;
      _create = createAccount;
      final step = await _historical.signIn(origin, email.trim(), password);
      _guard(epoch);
      switch (step) {
        case Challenge():
          if (step.origin != origin ||
              step.token.isEmpty ||
              step.methods.isEmpty) {
            throw Problem.contract;
          }
          _challenge = step;
        case OriginProof():
          await _acceptProof(origin, step, epoch);
      }
    });
  }

  Future<void> requestCode(String method) async {
    final pending = _challenge;
    if (pending == null || !pending.methods.contains(method)) return;
    await _run((_) => _historical.sendCode(pending, method));
  }

  Future<void> verify(String method, String code) async {
    final pending = _challenge;
    if (pending == null) return;
    await _run((epoch) async {
      if (code.trim().isEmpty || !pending.methods.contains(method)) {
        throw Problem.invalid;
      }
      final proof = await _historical.verify(pending, method, code.trim());
      _guard(epoch);
      await _acceptProof(pending.origin, proof, epoch);
    });
  }

  Future<void> _loadOrganisations(int epoch, OriginProof proof) async {
    final result = await _historical.organisations(proof);
    _guard(epoch);
    _organisations = List.unmodifiable(result);
  }

  Future<void> reloadOrganisations() async {
    final proof = _businessProof;
    if (_settingUp || _enroll != null || proof == null) return;
    _organisations = const [];
    await _run((epoch) => _loadOrganisations(epoch, proof));
  }

  Future<void> selectOrganisation(String id) async {
    final proof = _businessProof;
    if (_settingUp ||
        _enroll != null ||
        proof == null ||
        !_organisations.any((o) => o.id == id)) {
      return;
    }
    await _run((epoch) async {
      final scoped = await _historical.selectOrganisation(proof, id);
      _guard(epoch);
      if (scoped.origin != Origin.business || scoped.organisationId != id) {
        throw Problem.contract;
      }
      _businessProof = null;
      _organisations = const [];
      await _acceptProof(Origin.business, scoped, epoch);
    });
  }

  Future<void> _acceptProof(Origin origin, OriginProof proof, int epoch) async {
    if (proof.origin != origin || proof.accessToken.isEmpty) {
      throw Problem.contract;
    }
    _challenge = null;
    if (origin == Origin.business && proof.organisationId == null) {
      _businessProof = proof;
      await _loadOrganisations(epoch, proof);
      return;
    }
    if (_attaching) {
      if (origin != secondaryOrigin || _session == null || _create) {
        throw Problem.contract;
      }
      _secondary = proof;
      return;
    }
    final create = _create;
    _create = false;
    final session = await _historical.exchange(proof, createAccount: create);
    _guard(epoch);
    _primary = origin;
    _bound.add(origin);
    if (session.workspaceId != null || session.membershipVersion != null) {
      throw Problem.contract;
    }
    _challenge = null;
    _session = session;
    await _list(epoch);
  }

  Future<Session> _rotate(Session old, int epoch) async {
    late Session next;
    try {
      if (_accountCredential case final account?) {
        final renewed = await _refreshCanonical(account, epoch);
        if (old.workspaceId case final id?) {
          final selected = await _api.switchTo(renewed, id);
          _guard(epoch);
          if (selected.workspace.membershipVersion != old.membershipVersion) {
            throw Problem.revoked;
          }
          next = selected.session;
        } else {
          next = renewed;
        }
      } else {
        next = await _api.refresh(old);
      }
    } on Problem catch (e) {
      // A lost rotation response can leave the old refresh token spent.
      if (e == Problem.revoked) rethrow;
      throw Problem.expired;
    }
    _guard(epoch);
    if (next.accountId != old.accountId ||
        next.workspaceId != old.workspaceId ||
        next.membershipVersion != old.membershipVersion ||
        next.refreshToken == old.refreshToken ||
        !next.expiresAt.isAfter(_clock())) {
      throw Problem.contract;
    }
    _session = next;
    return next;
  }

  Future<T> _authorized<T>(
    int epoch,
    Future<T> Function(Session) action, {
    bool replayRead = true,
  }) async {
    final old = _session;
    if (old == null) throw Problem.expired;
    final renew = !old.expiresAt.isAfter(
      _clock().add(const Duration(seconds: 15)),
    );
    final active = renew ? await _rotate(old, epoch) : old;
    _guard(epoch);
    try {
      final result = await action(active);
      _guard(epoch);
      return result;
    } on Problem catch (error) {
      _guard(epoch);
      if (error != Problem.expired || !replayRead || renew) rethrow;
      final rotated = await _rotate(active, epoch);
      _guard(epoch);
      final result = await action(rotated);
      _guard(epoch);
      return result;
    }
  }

  Future<void> _list(int epoch) async {
    final listed = await _authorized(epoch, _api.workspaces);
    _guard(epoch);
    if (listed.map((w) => w.id).toSet().length != listed.length) {
      throw Problem.contract;
    }
    _workspaces = List.unmodifiable(listed);
    final intent = _destination;
    if (intent != null &&
        !listed.any(
          (w) => w.id == intent.workspaceId && w.allows(intent.area),
        )) {
      _destination = null;
      throw Problem.denied;
    }
  }

  Future<void> chooseWorkspace() async {
    if (_session == null || _busy || _attaching) return;
    _clearWorkspace();
    _workspaces = const [];
    _enroll = null;
    _receipt = null;
    await _run(_list);
  }

  Future<void> select(String id) async {
    if (screen != PortalScreen.chooser || _busy || _enroll != null) return;
    await _run((epoch) async {
      final listed = _workspaces
          .where((w) => w.id == id && w.active)
          .firstOrNull;
      if (listed == null) throw Problem.denied;
      final choice = await _authorized(
        epoch,
        (old) => _api.switchTo(old, id),
        replayRead: false,
      );
      _guard(epoch);
      final fresh = choice.workspace;
      if (choice.session.accountId != _session!.accountId ||
          choice.session.id != _session!.id ||
          choice.session.workspaceId != id ||
          choice.session.membershipVersion != fresh.membershipVersion ||
          fresh.id != id ||
          fresh.kind != listed.kind ||
          fresh.role != listed.role ||
          fresh.membershipVersion != listed.membershipVersion ||
          !fresh.active) {
        throw Problem.revoked;
      }
      _linked = false;
      _session = choice.session;
      _current = fresh;
      _scope = WorkspaceScope(choice.session.accountId, id);
      final link = _destination;
      _destination = null;
      if (link != null && link.workspaceId == id) {
        await _show(link.area, epoch);
      }
    });
  }

  Future<void> open(Area area) => _run((epoch) => _show(area, epoch));

  Future<void> _show(Area area, int epoch) async {
    final active = _current;
    final scope = _scope;
    if (active == null ||
        scope == null ||
        !active.allows(area) ||
        _session?.workspaceId != active.id) {
      throw Problem.denied;
    }
    _area = area;
    _account = null;
    if (area == Area.settings) {
      final status = await _authorized(epoch, _api.account);
      _guard(epoch);
      if (!status.origins.containsAll(_bound)) throw Problem.revoked;
      _account = status;
    }
    scope._selected = null;
    scope._clearDetails();
    // The canonical personal app loads one filtered origin page in OwnerPortfolio.
    // Avoid also traversing every page of canonical mappings on that screen.
    if (area == Area.properties &&
        (_accountCredential == null ||
            active.kind != WorkspaceKind.individual)) {
      scope._properties = null;
      _emit();
      final list = await _authorized(epoch, _api.properties);
      _guard(epoch);
      if (list.map((p) => p.id).toSet().length != list.length) {
        throw Problem.contract;
      }
      scope._properties = List.unmodifiable(list);
    }
  }

  Future<void> readProperty(String id) => _run((epoch) async {
    final active = _current;
    final scope = _scope;
    if (scope == null ||
        active == null ||
        _area != Area.properties ||
        scope.workspaceId != active.id ||
        _session?.workspaceId != active.id ||
        scope.properties?.any((p) => p.id == id) != true) {
      throw Problem.denied;
    }
    scope._selected = null;
    scope._clearDetails();
    final item = await _authorized(epoch, (s) => _api.property(s, id));
    _guard(epoch);
    if (item.id != id) throw Problem.contract;
    scope._selected = item;
  });

  Origin? get propertyOrigin {
    final active = _current;
    if (active == null ||
        _area != Area.properties ||
        _session?.workspaceId != active.id ||
        _scope?.workspaceId != active.id) {
      return null;
    }
    final origin = active.kind == WorkspaceKind.individual
        ? Origin.owner
        : Origin.business;
    if (active.role != (origin == Origin.owner ? 'OWNER' : 'REPRESENTATIVE')) {
      return null;
    }
    return _bound.contains(origin) ? origin : null;
  }

  Future<void> importProperty(String rawId, {required bool confirmed}) async {
    final source = propertyOrigin;
    final scope = _scope;
    if (!confirmed ||
        source == null ||
        scope == null ||
        scope.selected != null) {
      return;
    }
    await _run((epoch) async {
      final id = rawId.trim();
      if (!uuidV7.hasMatch(id)) throw Problem.invalid;
      final result = await _authorized(
        epoch,
        (s) => _api.importProperty(s, source, id),
        replayRead: false,
      );
      _guard(epoch);
      await _show(Area.properties, epoch);
      _guard(epoch);
      if (scope.properties?.any((p) => p.id == result.id) != true) {
        throw Problem.denied;
      }
      final record = await _authorized(
        epoch,
        (s) => _api.property(s, result.id),
      );
      _guard(epoch);
      if (record.id != result.id) throw Problem.contract;
      scope._selected = record;
    });
  }

  Future<void> readDetails() => _run((epoch) async {
    final scope = _scope;
    final active = _current;
    final record = scope?.selected;
    if (scope == null ||
        active == null ||
        _area != Area.properties ||
        record == null ||
        scope.workspaceId != active.id ||
        _session?.workspaceId != active.id) {
      throw Problem.denied;
    }
    scope._clearDetails();
    _emit();
    final next = await _authorized(
      epoch,
      (s) => _api.details(s, active.kind, record.id),
    );
    _guard(epoch);
    if (next.id != record.id || next.kind != active.kind) {
      throw Problem.contract;
    }
    scope._details = next;
  });

  bool get supportsInventory =>
      _api is BusinessInventoryApi && _current?.kind == WorkspaceKind.business;

  Future<void> readInventory({int offset = 0}) => _run((epoch) async {
    final active = _current;
    final scope = _scope;
    final details = scope?.details;
    if (!supportsInventory ||
        active == null ||
        scope == null ||
        details == null ||
        _area != Area.properties ||
        !active.allows(Area.properties) ||
        scope.workspaceId != active.id ||
        _session?.workspaceId != active.id ||
        scope.selected?.id != details.id ||
        details.kind != active.kind) {
      throw Problem.denied;
    }
    if (!InventoryPage.validOffset(offset)) throw Problem.invalid;
    scope._inventory = null;
    _emit();
    final page = await _authorized(
      epoch,
      (s) =>
          (_api as BusinessInventoryApi).inventory(s, details, offset: offset),
    );
    _guard(epoch);
    if (page.propertyId != details.id ||
        page.offset != offset ||
        page.nodes.length > InventoryPage.size) {
      throw Problem.contract;
    }
    scope._inventory = page;
  });

  void search(String value) {
    if (_area != Area.properties || _scope == null) return;
    _scope!._query = value;
    _emit();
  }

  /// A link requests navigation only. A change of workspace always requires
  /// the user to select it in a freshly authorized list.
  Future<bool> handleLink(String value, {String? recipient}) async {
    final link = Destination.parse(value);
    if (link == null ||
        _businessProof != null ||
        _attaching ||
        _enroll != null ||
        _challenge != null ||
        _busy ||
        _disposed ||
        recipient != null &&
            (recipient.isEmpty || recipient != _session?.accountId)) {
      return false;
    }
    final current = _current;
    if (_session == null) {
      _destination = link;
      return true;
    }
    final target = _workspaces
        .where((w) => w.id == link.workspaceId)
        .firstOrNull;
    if (target == null || !target.allows(link.area)) return false;
    if (current != null && current.id == link.workspaceId) {
      if (!current.allows(link.area)) return false;
      await open(link.area);
      return _problem == null;
    }
    _destination = link;
    await chooseWorkspace();
    return _problem == null && _destination != null;
  }

  Future<bool> handlePush(Map<String, Object?> payload) async {
    final recipient = payload['recipient_account_id'];
    final link = payload['link'];
    if (recipient is! String || link is! String || _session == null) {
      return false;
    }
    return handleLink(link, recipient: recipient);
  }

  /// Hide active data immediately when a device leaves the foreground.
  void suspend() {
    if (_busy ||
        _challenge != null ||
        _attaching ||
        _businessProof != null ||
        _enroll == Enrollment.invitation) {
      _reset(Problem.expired);
    } else if (_session != null) {
      _epoch++;
      _clearWorkspace();
      _workspaces = const [];
      _destination = null;
      _receipt = null;
      _enroll = null;
    }
    _emit();
  }

  void revoke() {
    _reset(Problem.revoked);
    _emit();
  }

  Future<void> logout() async {
    final previous = _accountCredential ?? _session;
    _reset(null);
    final epoch = _epoch;
    _emit();
    if (previous == null) return;
    try {
      await _api.logout(previous);
    } catch (_) {
      if (epoch == _epoch) {
        _problem = Problem.logout;
        _emit();
      }
    }
  }

  @override
  void dispose() {
    _disposed = true;
    _reset(null);
    super.dispose();
  }
}
