/// Mobile domain types. Only the Gateway adapter deals in wire fields.
final uuidV7 = RegExp(
  r'^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$',
);

enum Origin {
  owner('Individual Owner', 'owner', 'OWNER'),
  business('Business Operations', 'business', 'BUSINESS');

  const Origin(this.label, this.path, this.code);
  final String label, path, code;
}

enum WorkspaceKind {
  individual('Individual'),
  business('Business');

  const WorkspaceKind(this.label);
  final String label;
}

enum Area {
  dashboard('Overview'),
  properties('Properties'),
  verification('Verification'),
  organisation('Organisation', businessOnly: true),
  settings('Settings');

  const Area(this.label, {this.businessOnly = false});
  final String label;
  final bool businessOnly;
}

class Workspace {
  const Workspace({
    required this.id,
    required this.title,
    required this.kind,
    required this.status,
    required this.role,
    required this.verification,
    required this.membershipVersion,
  });
  final String id, title, role, status, verification;
  final int membershipVersion;
  final WorkspaceKind kind;

  bool get active =>
      status == 'ACTIVE' &&
      verification == 'VERIFIED' &&
      membershipVersion > 0 &&
      const {'OWNER', 'STAFF', 'REPRESENTATIVE'}.contains(role);

  // The properties screen can request a scoped list. Each returned record
  // still requires a server-side property grant, regardless of role.
  bool allows(Area area) =>
      active && (!area.businessOnly || kind == WorkspaceKind.business);
}

class PropertySummary {
  const PropertySummary(this.id, this.status, this.version);
  final int version;
  final String id, status;
}

/// Only displayable fields survive normalization of either origin response.
class PropertyDetails {
  const PropertyDetails({
    required this.id,
    required this.title,
    required this.status,
    required this.timezone,
    required this.version,
    required this.kind,
    this.sourceId,
    this.category,
    this.propertyType,
    this.verification,
  });
  final String id, title, status, timezone;
  final int version;
  final WorkspaceKind kind;
  final String? sourceId, category, propertyType, verification;
}

class InventoryNode {
  const InventoryNode(
    this.id,
    this.name,
    this.kind,
    this.state, {
    this.parentId,
    this.roomTypeId,
  });
  final String id, name, kind, state;
  final String? parentId, roomTypeId;
}

class InventoryPage {
  InventoryPage(this.propertyId, this.offset, List<InventoryNode> nodes)
    : nodes = List.unmodifiable(nodes);
  static const size = 50;
  static const maxOffset = 100000;
  static bool validOffset(int offset) =>
      offset >= 0 && offset <= maxOffset && offset % size == 0;
  final String propertyId;
  final int offset;
  final List<InventoryNode> nodes;
  bool get hasPrevious => offset > 0;
  bool get hasNext => nodes.length == size && offset < maxOffset;
}

/// Optional, read-only capability of a Business property details client.
abstract interface class BusinessInventoryApi {
  Future<InventoryPage> inventory(
    Session session,
    PropertyDetails property, {
    required int offset,
  });
}

enum ContactKind {
  email('Email address'),
  phone('Phone number');

  const ContactKind(this.label);
  final String label;

  String? validate(String? value) {
    final text = (value ?? '').trim();
    final valid = switch (this) {
      email =>
        RegExp(r'^[^\s@]+@[^\s@]+\.[^\s@]+$').hasMatch(text) &&
            text.length <= 254,
      phone => RegExp(r'^\+[1-9]\d{7,14}$').hasMatch(text),
    };
    return valid ? null : 'Enter a valid ${label.toLowerCase()}.';
  }
}

class OwnerRecord {
  const OwnerRecord(
    this.id,
    this.title,
    this.status,
    this.type,
    this.category, {
    this.version,
  });
  final int? version;
  final String id, title, status, type, category;
}

/// Bearers live in memory only. Do not retain response or request dumps.
class Session {
  const Session({
    required this.accountId,
    required this.id,
    required this.accessToken,
    required this.refreshToken,
    required this.expiresAt,
    this.workspaceId,
    this.membershipVersion,
  });
  final String accountId, id, accessToken, refreshToken;
  final DateTime expiresAt;
  final String? workspaceId;
  final int? membershipVersion;
  @override
  String toString() => 'Session(redacted)';
}

sealed class SignIn {}

/// A short-lived origin session. Never use as a canonical bearer.
class OriginProof extends SignIn {
  OriginProof(
    this.origin,
    this.accessToken, {
    this.organisationId,
    this.setupOffered = false,
  });
  final bool setupOffered;
  final String? organisationId;
  final Origin origin;
  final String accessToken;
  @override
  String toString() => 'OriginProof(redacted)';
}

class AccountStatus {
  AccountStatus(this.version, Set<Origin> linked)
    : origins = Set.unmodifiable(linked);
  final Set<Origin> origins;
  final int version;
}

class Organisation {
  const Organisation(this.id, this.name);
  final String id, name;
}

class Challenge extends SignIn {
  Challenge(this.origin, this.token, this.methods, {this.contactId});
  final Origin origin;
  final String? contactId;
  final String token;
  final List<String> methods;
  @override
  String toString() => 'Challenge(redacted)';
}

class Selection {
  const Selection(this.workspace, this.session);
  final Workspace workspace;
  final Session session;
}

enum Enrollment {
  register('Create an account'),
  personal('Individual workspace'),
  organisation('Business workspace'),
  invitation('Accept an invitation');

  const Enrollment(this.label);
  final String label;
}

class EnrollmentReceipt {
  const EnrollmentReceipt(this.status, {this.challenge});
  final Challenge? challenge;
  final String status;
}

class Registration {
  const Registration(
    this.origin,
    this.name,
    this.email,
    this.password,
    this.organisation,
  );
  final Origin origin;
  final String name, email, password, organisation;
  @override
  String toString() => 'Registration(redacted)';
}

class StaffInvite {
  const StaffInvite.provisional(this.token, this.name, this.password);
  const StaffInvite.existing(this.token) : name = null, password = null;
  final String token;
  final String? name, password;

  bool valid({required bool existing}) =>
      RegExp(r'^cfbi_[A-Za-z0-9_-]{43}$').hasMatch(token) &&
      (existing
          ? name == null && password == null
          : name?.trim().isNotEmpty == true && password?.isNotEmpty == true);

  @override
  String toString() => 'StaffInvite(redacted)';
}

class AuthenticatorSetup {
  const AuthenticatorSetup(this.secret, this.expiresAt);
  final String secret;
  final DateTime expiresAt;
  @override
  String toString() => 'AuthenticatorSetup(redacted)';
}

abstract interface class BusinessStaffApi {
  Future<void> acceptStaffInvite(
    StaffInvite invitation, {
    OriginProof? existing,
  });
  Future<AuthenticatorSetup> startAuthenticator(
    OriginProof proof,
    String password,
  );
  Future<List<String>> confirmAuthenticator(OriginProof proof, String code);
}

abstract interface class EnrollmentApi {
  Set<Enrollment> get available;
  Future<EnrollmentReceipt> register(Registration input);
  Future<Workspace> importWorkspace(Session session, Origin origin);
}

enum Problem implements Exception {
  projectPhoto(
    'No matching photo is available. Check the phase and photo number before acceptance.',
  ),
  projectCare(
    'No aftercare record is available for this receipt. Check the project and linked work.',
  ),
  leaseFuture(
    'Wait for the start date in the property’s time zone before recording possession.',
  ),
  firstRent(
    'Check the initial rent in Payment history. Move-in requires confirmation from the payment service.',
  ),
  depositMissing(
    'Move-in requires confirmation that the deposit is funded. Check its current status before retrying.',
  ),
  fundsReceived(
    'Payment has been received. Use move-out to reconcile funds before ending the tenancy.',
  ),
  partPaid(
    'This obligation already has a payment. Review the receipt and refund options.',
  ),
  rentChange(
    'Explain the rent change to the tenant in at least ten characters.',
  ),
  rentCycle('Choose a term that contains a whole number of rent cycles.'),
  termination(
    'Serve a termination notice first or choose a date at the end of the term.',
  ),
  accessDue(
    'Record each return in Access inventory before confirming all returns.',
  ),
  inspectionRequired('Complete and submit the departure inspection first.'),
  depositPending(
    'Wait for the payment service to confirm settlement before completing move-out.',
  ),
  ackMissing('Attach the signed tenant checklist before submitting.'),
  signedReport(
    'Open the signed report in Professional records on this passport.',
  ),
  replacementRequired(
    'Give the resident another working way in through the same end date before revoking this pass.',
  ),
  noCustomerAccess(
    'Choose an agreed viewing, active stay or tenancy that has not ended.',
  ),
  documentPending(
    'The document is still being prepared. Request it again shortly.',
  ),
  offerProof(
    'Check company authority, property passport and legal review before publishing.',
  ),
  incompleteOffer(
    'Check the public description, address, area and media before submitting.',
  ),
  placeTaken(
    'Check the active tenancy, sale or development allocation for this place.',
  ),
  offerMedia('Choose a photo or plan belonging to this company.'),
  scanning(
    'Evidence is still being checked. Wait before submitting again, or replace the file.',
  ),
  recoveryEnded(
    'This recovery is unavailable or has ended. Check your code or start again.',
  ),
  configuration('No gateway is configured for this build.'),
  invalid('Check the details and try again.'),
  credentials('Sign-in was unsuccessful. Check your credentials.'),
  challenge('Check the code or start sign-in again.'),
  denied('Access is unavailable. Check your workspace or sign in again.'),
  expired('Sign in again to continue.'),
  revoked('Access has changed. Sign in again to check your workspaces.'),
  network('The gateway could not be reached. Check your connection.'),
  unavailable('This service is temporarily unavailable. Try again later.'),
  contract('The gateway returned an unexpected response. Sign in again.'),
  limited('Too many attempts. Wait before trying again.'),
  invitation(
    'This invitation is unavailable. Check the code and account, or ask your organisation to reissue it.',
  ),
  pending('This action is not connected in this build.'),
  linking(
    'Verify your account and set up two-step sign-in with your original service. '
    'If this sign-in is new here, create an account or link it from your existing account.',
  ),
  outcomeMissing(
    'The booking does not show that change. Update it first, then reload the request.',
  ),
  conflict('The request conflicts with an existing or updated record.'),
  methodUnavailable(
    'This method is unavailable for this sign-in. Choose another security method.',
  ),
  openPrivacy(
    'A request of this type is in progress. Open Data requests to review it.',
  ),
  noConsent(
    'There are no other principals whose consent is required for this property.',
  ),
  excessShare('Reduce the share to leave a remainder for the primary owner.'),
  selfInvite('Enter another person’s verified account email.'),
  transferExpired(
    'This transfer invitation expired. Ask the sender to review the case.',
  ),
  stepUp(
    'Additional authentication is required. Confirm your identity to continue.',
  ),
  logout('Signed out on this device. The gateway did not confirm revocation.');

  const Problem(this.message);
  final String message;
}

abstract interface class HistoricalEntryApi {
  Future<SignIn> signIn(Origin origin, String email, String password);
  Future<void> sendCode(Challenge challenge, String method);
  Future<List<Organisation>> organisations(OriginProof proof);
  Future<OriginProof> selectOrganisation(OriginProof proof, String id);
  Future<OriginProof> verify(Challenge challenge, String method, String code);
  Future<Session> exchange(OriginProof proof, {bool createAccount = false});
  Future<void> link(
    Session primary,
    OriginProof proof, {
    required bool consent,
  });
}

abstract interface class PortalApi {
  Future<Session> refresh(Session session);
  Future<void> logout(Session session);
  Future<AccountStatus> account(Session session);
  Future<List<Workspace>> workspaces(Session session);
  Future<Selection> switchTo(Session session, String id);
  Future<List<PropertySummary>> properties(Session session);
  Future<PropertySummary> property(Session session, String id);
  Future<PropertySummary> importProperty(
    Session session,
    Origin origin,
    String sourceId,
  );
  Future<PropertyDetails> details(
    Session session,
    WorkspaceKind kind,
    String id,
  );
}

/// Links identify one existing, authorized destination, never a credential.
class Destination {
  const Destination(this.workspaceId, this.area);
  final String workspaceId;
  final Area area;

  static Destination? parse(String value) {
    if (value.length > 140) return null;
    final match = RegExp(
      r'^cosmicforge-po://workspace/([0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12})/([a-z]+)$',
    ).firstMatch(value);
    if (match == null) return null;
    for (final area in Area.values) {
      if (area.name == match[2]) return Destination(match[1]!, area);
    }
    return null;
  }
}
