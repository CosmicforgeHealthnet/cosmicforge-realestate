part of 'gateway.dart';

sealed class LinkResult {}

class IdentityLinked extends LinkResult {}

class CompanyFactor extends LinkResult {
  CompanyFactor(this.token, this.methods);
  final String token;
  final List<String> methods;
}

extension LinkGateway on Gateway {
  Future<String> startLink(Session account, String email) async {
    final result = await _request(
      '${Gateway._po}/auth/identities/login',
      body: {'email': email.trim()},
      bearer: account.accessToken,
      requiredStatus: 202,
    );
    if (result['channel'] != 'EMAIL') throw Problem.contract;
    return _id(result, 'challenge_id');
  }

  Future<LinkResult> confirmLink(
    Session account, {
    required bool consent,
    required String code,
    String? challenge,
    CompanyFactor? factor,
    String? method,
  }) async {
    if (!consent ||
        (challenge == null) == (factor == null) ||
        (factor != null && !factor.methods.contains(method)) ||
        (challenge != null &&
            (!uuidV7.hasMatch(challenge) || method != null))) {
      throw Problem.invalid;
    }
    final result = await _request(
      '${Gateway._po}/auth/identities/verify',
      body: {
        'consent': consent,
        'code': code,
        'challenge_id': ?challenge,
        'mfa_token': ?factor?.token,
        'method': ?method,
      },
      bearer: account.accessToken,
      authError: Problem.invalid,
    );
    if (result['status'] == 'LINKED') return IdentityLinked();
    final methods = result['methods'];
    if (result['status'] != 'MFA_REQUIRED' ||
        methods is! List ||
        methods.isEmpty ||
        !methods.every(Gateway._methods.contains)) {
      throw Problem.contract;
    }
    return CompanyFactor(
      _text(result, 'mfa_token'),
      methods.cast<String>().toSet().toList(),
    );
  }
}
