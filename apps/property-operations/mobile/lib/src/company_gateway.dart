part of 'gateway.dart';

class CompanyProfile {
  CompanyProfile(Map<String, dynamic> row, Map<String, dynamic> review)
    : id = _id(row, 'organisation_id'),
      name = _text(row, 'name'),
      version = _revision(row, 'version'),
      state = _text(row, 'state'),
      registered = row['registered_name'] as String? ?? '',
      number = row['registration_number'] as String? ?? '',
      jurisdiction = row['jurisdiction'] as String? ?? '',
      caseId = review.isEmpty ? null : _id(review, 'case_id'),
      status = review.isEmpty ? null : _text(review, 'provider_status'),
      expires = review['expires_at'] == null
          ? null
          : DateTime.parse(_text(review, 'expires_at')).toLocal();
  final String id, name, state, registered, number, jurisdiction;
  final int version;
  final String? caseId, status;
  final DateTime? expires;
  bool get complete =>
      registered.isNotEmpty && number.isNotEmpty && jurisdiction.isNotEmpty;
  bool get editable => state == 'DRAFT' && caseId == null;
}

enum CompanyAction { details, open, submit, refresh, attach, renew }

extension CompanyApi on Gateway {
  static const _base = '/api/v1/business/organisation';
  Future<String> _companyAccess(Session account, String org) async {
    if (account.workspaceId != null || !uuidV7.hasMatch(org)) {
      throw Problem.denied;
    }
    final grant = await _request(
      '${Gateway._po}/auth/origin-access',
      body: {'origin': 'BUSINESS', 'organisation_id': org},
      bearer: account.accessToken,
    );
    if (grant['origin'] != 'BUSINESS' || grant['organisation_id'] != org) {
      throw Problem.denied;
    }
    return _text(grant, 'access_token');
  }

  Future<CompanyProfile> companyProfile(Session account, String org) async {
    final bearer = await _companyAccess(account, org);
    final profile = await _request(_base, bearer: bearer, method: 'GET');
    if (profile['organisation_id'] != org) throw Problem.denied;
    final link = await _request(
      '$_base/verification',
      bearer: bearer,
      method: 'GET',
      allowMissingCompanyReview: profile['state'] == 'DRAFT',
    );
    return CompanyProfile(profile, link);
  }

  Future<bool> companyAction(
    Session account,
    CompanyProfile profile,
    CompanyAction action,
    String intent, {
    String? registered,
    String? number,
    String? jurisdiction,
    String? media,
  }) async {
    final path = switch (action) {
      CompanyAction.details => '',
      CompanyAction.open => '/verification',
      CompanyAction.attach => '/verification/evidence',
      CompanyAction.refresh => '/verification/refresh',
      CompanyAction.submit => '/verification/submit',
      CompanyAction.renew => '/verification/renew',
    };
    final body = switch (action) {
      CompanyAction.details
          when profile.editable &&
              registered != null &&
              number != null &&
              jurisdiction != null =>
        {
          'version': profile.version,
          'registered_name': registered,
          'registration_number': number,
          'jurisdiction': jurisdiction,
        },
      CompanyAction.attach
          when media != null &&
              uuidV7.hasMatch(media) &&
              profile.status == 'DRAFT' =>
        {'media_id': media, 'evidence_type': 'INCORPORATION_CERTIFICATE'},
      CompanyAction.renew when profile.caseId != null => {
        'previous_verification_id': profile.caseId,
      },
      CompanyAction.open when profile.complete && profile.caseId == null =>
        <String, Object?>{},
      CompanyAction.refresh ||
      CompanyAction.submit when profile.caseId != null => <String, Object?>{},
      _ => throw Problem.invalid,
    };
    final result = await _request(
      '$_base$path',
      method: action == CompanyAction.details ? 'PATCH' : 'POST',
      key: intent,
      body: body,
      bearer: await _companyAccess(account, profile.id),
    );
    if (action == CompanyAction.details) {
      if (_id(result, 'organisation_id') != profile.id ||
          _revision(result, 'version') <= profile.version) {
        throw Problem.contract;
      }
    } else if (action == CompanyAction.attach) {
      _id(result, 'evidence_id');
      if (result['media_id'] != media) throw Problem.contract;
    } else {
      final id = _id(result, 'verification_id');
      if ((action == CompanyAction.refresh || action == CompanyAction.submit) &&
          profile.caseId != id) {
        throw Problem.conflict;
      }
      _text(result, 'status');
    }
    return true;
  }
}
