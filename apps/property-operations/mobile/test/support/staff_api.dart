import 'dart:async';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'fake_api.dart';

const invitationCode = 'cfbi_0123456789012345678901234567890123456789012';

class StaffApi extends FakeApi implements BusinessStaffApi {
  int accepted = 0, setups = 0;
  bool existingLogin = false;
  Problem? invitationFailure;
  Completer<void>? pending;
  @override
  Future<void> acceptStaffInvite(
    StaffInvite invitation, {
    OriginProof? existing,
  }) async {
    accepted++;
    existingLogin = existing != null;
    if (invitationFailure != null) throw invitationFailure!;
    if (pending != null) await pending!.future;
  }

  @override
  Future<SignIn> signIn(Origin origin, String email, String password) async =>
      origin == Origin.business && !challenge
      ? OriginProof(origin, 'password-only', setupOffered: true)
      : super.signIn(origin, email, password);

  @override
  Future<AuthenticatorSetup> startAuthenticator(
    OriginProof proof,
    String password,
  ) async {
    setups++;
    return AuthenticatorSetup(
      'SYNTHETIC',
      now.add(const Duration(minutes: 10)),
    );
  }

  @override
  Future<List<String>> confirmAuthenticator(
    OriginProof proof,
    String code,
  ) async {
    if (code != '000001') throw Problem.challenge;
    return ['unused'];
  }
}
