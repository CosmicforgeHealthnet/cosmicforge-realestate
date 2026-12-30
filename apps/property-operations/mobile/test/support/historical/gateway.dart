// Historical HTTP contract regression adapter. This fixture can only talk
// to the random local port used by the in-process Dart test server.
import 'dart:math';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';

typedef _Json = Map<String, dynamic>;

_Json _object(dynamic value) {
  if (value is! _Json) throw Problem.contract;
  return value;
}

String _text(_Json o, String key) {
  final v = o[key];
  if (v is! String || v.trim().isEmpty) throw Problem.contract;
  return v;
}

String _id(_Json o, String key) {
  final s = _text(o, key);
  if (!uuidV7.hasMatch(s)) throw Problem.contract;
  return s;
}

String _idempotencyKey() {
  final random = Random.secure();
  return List.generate(
    24,
    (_) => random.nextInt(256).toRadixString(16).padLeft(2, '0'),
  ).join();
}

class HistoricalGateway extends Gateway
    implements HistoricalEntryApi, EnrollmentApi, BusinessStaffApi {
  HistoricalGateway(String origin) : super(_local(origin));
  static String _local(String value) {
    final uri = Uri.tryParse(value);
    return uri != null &&
            uri.scheme == 'http' &&
            uri.host == '127.0.0.1' &&
            uri.hasPort
        ? value
        : '';
  }

  static const _po = '/api/v1/property-operations';
  static const _methods = {'TOTP', 'SMS', 'EMAIL', 'RECOVERY_CODE'};
  late final _request = sendRequest;
  @override
  Future<SignIn> signIn(Origin origin, String email, String password) async {
    final data = await _request(
      '/api/v1/${origin.path}/auth/login',
      body: {'email': email, 'password': password},
      authError: Problem.credentials,
    );
    if (origin == Origin.owner) {
      if (data['status'] == 'MFA_REQUIRED') {
        final challenge = _object(data['mfa']);
        final methods = challenge['methods'];
        if (methods is! List ||
            methods.isEmpty ||
            methods.toSet().length != methods.length ||
            methods.any((m) => !_methods.contains(m))) {
          throw Problem.contract;
        }
        return Challenge(
          origin,
          _text(challenge, 'mfa_token'),
          methods.cast<String>(),
        );
      }
      return _ownerSignIn(data);
    }
    if (data['mfa_required'] == true) {
      final method = _text(data, 'mfa_kind');
      if (!_methods.contains(method) || method == 'RECOVERY_CODE') {
        throw Problem.contract;
      }
      return Challenge(origin, _text(data, 'mfa_token'), [
        method,
        'RECOVERY_CODE',
      ]);
    }
    if (data['mfa_required'] != false) throw Problem.contract;
    return OriginProof(
      origin,
      _text(_object(data['tokens']), 'access_token'),
      setupOffered: true,
    );
  }

  Future<SignIn> _ownerSignIn(_Json data) async {
    if (data['status'] != 'AUTHENTICATED') throw Problem.contract;
    final account = _object(data['account']);
    final tokens = _object(data['tokens']);
    if (account['status'] == 'PENDING_VERIFICATION') {
      final access = _text(tokens, 'access_token');
      final challenge =
          data['email_verification'] ??
          await _request(
            '/api/v1/owner/me/email/verification',
            bearer: access,
            body: {},
          );
      return Challenge(Origin.owner, access, const [
        'EMAIL',
      ], contactId: _id(_object(challenge), 'challenge_id'));
    }
    if (account['status'] != 'ACTIVE') throw Problem.linking;
    return OriginProof(Origin.owner, _text(tokens, 'access_token'));
  }

  @override
  Future<void> sendCode(Challenge challenge, String method) async {
    if (challenge.origin != Origin.owner ||
        challenge.contactId != null ||
        !challenge.methods.contains(method) ||
        !{'SMS', 'EMAIL'}.contains(method)) {
      throw Problem.challenge;
    }
    final result = await _request(
      '/api/v1/owner/auth/mfa/send',
      body: {'mfa_token': challenge.token, 'method': method},
      authError: Problem.challenge,
    );
    _id(result, 'challenge_id');
  }

  @override
  Future<List<Organisation>> organisations(OriginProof proof) async {
    if (proof.origin != Origin.business) throw Problem.denied;
    final options = <String, Organisation>{};
    final now = DateTime.now().toUtc();
    for (var offset = 0; offset <= 100000; offset += 50) {
      final page = await _request(
        '/api/v1/business/memberships',
        method: 'GET',
        bearer: proof.accessToken,
        offset: offset,
      );
      final items = page['items'];
      if (items is! List || items.length > 50) throw Problem.contract;
      for (final item in items) {
        final entry = _object(item);
        if (entry['status'] != 'ACTIVE') continue;
        final effective = DateTime.tryParse(_text(entry, 'effective_at'));
        if (effective == null || !effective.isUtc) throw Problem.contract;
        if (effective.isAfter(now)) continue;
        if (entry['expires_at'] != null) {
          final expires = DateTime.tryParse(_text(entry, 'expires_at'));
          if (expires == null || !expires.isUtc) throw Problem.contract;
          if (!expires.isAfter(now)) continue;
        }
        final id = _id(entry, 'organisation_id');
        options[id] = Organisation(id, _text(entry, 'name'));
      }
      if (items.length < 50) return options.values.toList(growable: false);
    }
    throw Problem.contract;
  }

  void _requireBusiness(OriginProof proof) {
    if (proof.origin != Origin.business ||
        proof.organisationId != null ||
        proof.accessToken.isEmpty) {
      throw Problem.denied;
    }
  }

  @override
  Future<void> acceptStaffInvite(
    StaffInvite invitation, {
    OriginProof? existing,
  }) async {
    if (existing != null) _requireBusiness(existing);
    if (!invitation.valid(existing: existing != null)) throw Problem.invalid;
    final result = await _request(
      '/api/v1/business/staff/invitations/accept',
      requiredStatus: 200,
      bearer: existing?.accessToken,
      body: {
        'invitation_token': invitation.token,
        if (existing == null) ...{
          'password': invitation.password,
          'display_name': invitation.name!.trim(),
        },
      },
      authError: Problem.invitation,
    );
    _id(result, 'account_id');
    _id(result, 'staff_id');
    _id(result, 'organisation_id');
    if (result['status'] != 'ACTIVE' || result['login_required'] != true) {
      throw Problem.contract;
    }
  }

  @override
  Future<AuthenticatorSetup> startAuthenticator(
    OriginProof proof,
    String password,
  ) async {
    _requireBusiness(proof);
    if (!proof.setupOffered || password.isEmpty) throw Problem.invalid;
    final result = await _request(
      '/api/v1/business/auth/mfa/enrol',
      requiredStatus: 201,
      bearer: proof.accessToken,
      body: {'kind': 'TOTP', 'password': password},
      authError: Problem.credentials,
    );
    _id(result, 'method_id');
    final expires = DateTime.tryParse(_text(result, 'expires_at'));
    final secret = _text(result, 'secret');
    if (result['kind'] != 'TOTP' ||
        expires == null ||
        !expires.isUtc ||
        !expires.isAfter(DateTime.now()) ||
        !RegExp(r'^[A-Z2-7]{32}$').hasMatch(secret)) {
      throw Problem.contract;
    }
    return AuthenticatorSetup(secret, expires);
  }

  @override
  Future<List<String>> confirmAuthenticator(
    OriginProof proof,
    String code,
  ) async {
    _requireBusiness(proof);
    if (!proof.setupOffered || !RegExp(r'^\d{6}$').hasMatch(code)) {
      throw Problem.invalid;
    }
    final result = await _request(
      '/api/v1/business/auth/mfa/confirm',
      requiredStatus: 200,
      bearer: proof.accessToken,
      body: {'code': code},
      authError: Problem.challenge,
    );
    final codes = result['recovery_codes'];
    if (codes is! List ||
        codes.length != 8 ||
        codes.toSet().length != codes.length ||
        codes.any(
          (v) =>
              v is! String || !RegExp(r'^[a-z2-7]{5}-[a-z2-7]{5}$').hasMatch(v),
        )) {
      throw Problem.contract;
    }
    return List<String>.unmodifiable(codes);
  }

  @override
  Future<OriginProof> selectOrganisation(OriginProof proof, String id) async {
    if (proof.origin != Origin.business || !uuidV7.hasMatch(id)) {
      throw Problem.denied;
    }
    final data = await _request(
      '/api/v1/business/auth/organisation',
      bearer: proof.accessToken,
      body: {'organisation_id': id},
    );
    return OriginProof(
      Origin.business,
      _text(data, 'access_token'),
      organisationId: id,
    );
  }

  @override
  Future<OriginProof> verify(
    Challenge challenge,
    String method,
    String code,
  ) async {
    if (!challenge.methods.contains(method)) throw Problem.challenge;
    if (challenge.contactId != null) {
      final result = await _request(
        '/api/v1/owner/me/email/verification/confirm',
        bearer: challenge.token,
        body: {'challenge_id': challenge.contactId, 'code': code},
        authError: Problem.challenge,
      );
      if (result['status'] != 'ACTIVE') throw Problem.linking;
      return OriginProof(Origin.owner, challenge.token);
    }
    final owner = challenge.origin == Origin.owner;
    final result = await _request(
      '/api/v1/${challenge.origin.path}/auth/mfa/verify',
      body: {
        'mfa_token': challenge.token,
        'code': code,
        if (owner) 'method': method else 'recovery': method == 'RECOVERY_CODE',
      },
      authError: Problem.challenge,
    );
    if (owner &&
        (result['status'] != 'AUTHENTICATED' ||
            _object(result['account'])['status'] != 'ACTIVE')) {
      throw Problem.linking;
    }
    return OriginProof(
      challenge.origin,
      _text(owner ? _object(result['tokens']) : result, 'access_token'),
    );
  }

  @override
  Future<void> link(
    Session primary,
    OriginProof proof, {
    required bool consent,
  }) async {
    if (!consent || proof.accessToken.isEmpty) throw Problem.invalid;
    await _request(
      '$_po/auth/link',
      bearer: primary.accessToken,
      body: {
        'origin': proof.origin.code,
        'access_token': proof.accessToken,
        'consent': true,
      },
    );
  }

  @override
  Future<Session> exchange(
    OriginProof proof, {
    bool createAccount = false,
  }) async {
    final result = await _request(
      '$_po/auth/exchange',
      body: {
        'origin': proof.origin.code,
        'access_token': proof.accessToken,
        if (createAccount) 'create_account': true,
      },
      authError: Problem.linking,
    );
    return decodeSession(result);
  }

  @override
  Set<Enrollment> get available => const {
    Enrollment.register,
    Enrollment.personal,
    Enrollment.organisation,
  };

  @override
  Future<EnrollmentReceipt> register(Registration input) async {
    final business = input.origin == Origin.business;
    final data = await _request(
      '/api/v1/${input.origin.path}/auth/register',
      key: business ? _idempotencyKey() : null,
      body: {
        'email': input.email,
        'password': input.password,
        'display_name': input.name,
        if (business) 'organisation_name': input.organisation,
      },
    );
    if (business) {
      _id(data, 'account_id');
      _id(data, 'organisation_id');
      return EnrollmentReceipt(_text(data, 'organisation_state'));
    }
    final account = _object(data['account']);
    if (account['status'] != 'PENDING_VERIFICATION') throw Problem.contract;
    final step = await _ownerSignIn(data);
    if (step is! Challenge) throw Problem.contract;
    return EnrollmentReceipt('PENDING_VERIFICATION', challenge: step);
  }
}
