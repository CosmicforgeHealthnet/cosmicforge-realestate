import 'models.dart';

enum AccountAction {
  register('register'),
  login('login'),
  verify('otp/verify'),
  sendFactor('mfa/send'),
  verifyFactor('mfa/verify'),
  sendEmail('setup/email/send'),
  confirmEmail('setup/email/confirm'),
  startAuthenticator('setup/mfa/start'),
  confirmAuthenticator('setup/mfa/confirm'),
  startCompanyProof('setup/company/start'),
  companyDecision('setup/company'),
  completeSetup('setup/complete');

  const AccountAction(this.path);
  final String path;
}

class WorkspaceSource {
  const WorkspaceSource({
    required this.origin,
    required this.name,
    required this.role,
    required this.verified,
    this.organisationId,
    this.workspaceId,
  });

  final Origin origin;
  final String name, role;
  final bool verified;
  final String? organisationId, workspaceId;
}
