import 'dart:async';
import 'package:cosmicforge_property_operations/src/models.dart';

const account = '019a5fb0-0000-7000-8000-000000000001';
const testAccount = account;
const personal = '019a5fb0-0000-7000-8000-000000000002';
const business = '019a5fb0-0000-7000-8000-000000000003';
const home = '019a5fb0-0000-7000-8000-000000000004';
const office = '019a5fb0-0000-7000-8000-000000000005';
const sessionId = '019a5fb0-0000-7000-8000-000000000006';

Workspace workspace(String id, {String status = 'ACTIVE', int revision = 1}) =>
    Workspace(
      id: id,
      title: id == personal ? 'Personal portfolio' : 'Office portfolio',
      kind: id == personal ? WorkspaceKind.individual : WorkspaceKind.business,
      status: status,
      role: id == personal ? 'OWNER' : 'STAFF',
      verification: 'VERIFIED',
      membershipVersion: revision,
    );

/// Adversarial inputs for state-machine and widget tests only.
class FakeApi implements PortalApi, HistoricalEntryApi, EnrollmentApi {
  DateTime now = DateTime.now().toUtc();
  int rotations = 0, lists = 0, reads = 0, switches = 0;
  bool challenge = false, failedLogout = false;
  Problem? readFailure, rotationFailure, listFailure, switchFailure;
  Completer<List<PropertySummary>>? deferred;
  String? overrideWorkspace;
  List<Workspace> listed = [workspace(personal), workspace(business)];
  Session session([String? scope]) => Session(
    accountId: testAccount,
    id: sessionId,
    accessToken: 'token-$rotations-$scope',
    refreshToken: 'refresh-$rotations',
    expiresAt: now.add(const Duration(minutes: 5)),
    workspaceId: scope,
    membershipVersion: scope == null
        ? null
        : listed.firstWhere((w) => w.id == scope).membershipVersion,
  );
  @override
  Future<SignIn> signIn(Origin origin, String email, String password) async =>
      challenge
      ? Challenge(origin, 'challenge', ['TOTP'])
      : OriginProof(origin, 'proof');
  @override
  Future<void> sendCode(Challenge challenge, String method) async =>
      throw Problem.challenge;
  @override
  Future<OriginProof> verify(
    Challenge challenge,
    String method,
    String code,
  ) async {
    if (code != '000001') throw Problem.challenge;
    return OriginProof(challenge.origin, 'proof');
  }

  bool bootstrapped = false;
  int exchanges = 0, links = 0;
  Problem? linkFailure;
  @override
  Future<Session> exchange(
    OriginProof proof, {
    bool createAccount = false,
  }) async {
    exchanges++;
    bootstrapped = createAccount;
    return session();
  }

  @override
  Future<void> link(
    Session primary,
    OriginProof proof, {
    required bool consent,
  }) async {
    if (!consent) throw Problem.invalid;
    links++;
    if (linkFailure != null) throw linkFailure!;
  }

  @override
  Future<void> logout(Session session) async {
    if (failedLogout) throw Problem.network;
  }

  @override
  Future<Session> refresh(Session old) async {
    rotations++;
    if (rotationFailure != null) throw rotationFailure!;
    return session(overrideWorkspace ?? old.workspaceId);
  }

  @override
  Future<AccountStatus> account(Session session) async =>
      AccountStatus(1, {Origin.owner});
  @override
  Future<List<Workspace>> workspaces(Session session) async {
    lists++;
    if (listFailure != null) throw listFailure!;
    return listed;
  }

  @override
  Future<Selection> switchTo(Session old, String id) async {
    switches++;
    if (switchFailure != null) throw switchFailure!;
    return Selection(
      listed.firstWhere((w) => w.id == id),
      session(overrideWorkspace ?? id),
    );
  }

  @override
  Future<List<PropertySummary>> properties(Session session) async {
    reads++;
    if (readFailure != null) {
      final error = readFailure!;
      readFailure = null;
      throw error;
    }
    if (deferred != null) return deferred!.future;
    return [
      PropertySummary(
        session.workspaceId == personal ? home : office,
        'VERIFIED',
        1,
      ),
    ];
  }

  @override
  Future<PropertySummary> property(Session session, String id) async =>
      PropertySummary(id, 'VERIFIED', 2);
  int propertyImports = 0;
  Problem? importFailure;
  @override
  Future<PropertySummary> importProperty(
    Session session,
    Origin origin,
    String sourceId,
  ) async {
    propertyImports++;
    if (importFailure != null) throw importFailure!;
    return const PropertySummary(home, 'VERIFIED', 1);
  }

  Problem? detailFailure;
  @override
  Future<PropertyDetails> details(
    Session session,
    WorkspaceKind kind,
    String id,
  ) async {
    if (detailFailure != null) throw detailFailure!;
    return PropertyDetails(
      id: id,
      title: 'Sample unit',
      status: 'ACTIVE',
      timezone: 'Africa/Lagos',
      version: 3,
      kind: kind,
      propertyType: 'FLAT',
      category: 'RESIDENTIAL',
      verification: 'VERIFIED',
    );
  }

  @override
  Set<Enrollment> get available => {
    Enrollment.register,
    Enrollment.personal,
    Enrollment.organisation,
  };
  @override
  Future<EnrollmentReceipt> register(Registration input) async =>
      const EnrollmentReceipt('PENDING_VERIFICATION');
  int imports = 0;
  @override
  Future<Workspace> importWorkspace(Session session, Origin origin) async {
    imports++;
    return workspace(origin == Origin.owner ? personal : business);
  }

  @override
  Future<List<Organisation>> organisations(OriginProof proof) async => [
    const Organisation(office, 'Example organisation'),
  ];
  @override
  Future<OriginProof> selectOrganisation(OriginProof proof, String id) async =>
      OriginProof(Origin.business, 'scoped', organisationId: id);
}
