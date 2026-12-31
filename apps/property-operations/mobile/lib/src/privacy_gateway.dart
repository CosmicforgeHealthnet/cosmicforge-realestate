part of 'gateway.dart';

const privacyPurposes = [
  'MARKETING_EMAIL',
  'MARKETING_SMS',
  'MARKETING_PUSH',
  'PRODUCT_ANALYTICS',
  'AI_INSIGHTS',
  'PARTNER_FINANCING',
  'PARTNER_INSURANCE',
  'PUBLIC_OWNER_PROFILE',
];
const privacyTypes = [
  'ACCESS',
  'EXPORT',
  'CORRECTION',
  'DELETION',
  'OBJECTION',
  'RESTRICTION',
];
const noticeVersion = String.fromEnvironment('OWNESTO_PRIVACY_VERSION');
const privacyNotice = String.fromEnvironment('OWNESTO_PRIVACY_NOTICE');
bool get noticeAvailable =>
    noticeVersion.trim().isNotEmpty &&
    noticeVersion.length <= 40 &&
    privacyNotice.trim().isNotEmpty &&
    privacyNotice.length <= 50000;
const _privacyRoot = '/api/v1/owner/privacy';

class PrivacyChoice {
  PrivacyChoice(this.raw)
    : purpose = _text(raw, 'purpose'),
      decision = _text(raw, 'decision'),
      version = _text(raw, 'policy_version'),
      made = _text(raw, 'decided_at') {
    DateTime.parse(made);
    if (!privacyPurposes.contains(purpose) ||
        !{'GRANTED', 'WITHDRAWN', 'EXPIRED'}.contains(decision) ||
        version.length > 40) {
      throw Problem.contract;
    }
    if (raw['expires_at'] != null) {
      DateTime.parse(_text(raw, 'expires_at'));
    }
  }
  final InboxRow raw;
  final String purpose, decision, version, made;
}

class PrivacyRecord {
  PrivacyRecord(this.raw)
    : id = _id(raw, 'id'),
      type = _text(raw, 'request_type'),
      status = _text(raw, 'status'),
      version = _revision(raw, 'version') {
    if (!privacyTypes.contains(type) ||
        !{
          'SUBMITTED',
          'VERIFIED_REQUESTER',
          'PROCESSING',
          'PARTIALLY_FULFILLED',
          'FULFILLED',
          'DENIED_WITH_REASON',
          'CLOSED',
        }.contains(status) ||
        raw['retained_categories'] is! List ||
        !(raw['retained_categories'] as List).every((v) => v is String)) {
      throw Problem.contract;
    }
    if (raw['report_id'] != null) {
      _id(raw, 'report_id');
    }
    for (final key in [
      'due_at',
      'created_at',
      if (raw['verified_at'] != null) 'verified_at',
      if (raw['decided_at'] != null) 'decided_at',
    ]) {
      DateTime.parse(_text(raw, key));
    }
    for (final key in ['details', 'decision_reason']) {
      if (raw[key] != null && raw[key] is! String) {
        throw Problem.contract;
      }
    }
  }
  final InboxRow raw;
  final String id, type, status;
  final int version;
}

extension PrivacyApi on Gateway {
  Future<List<InboxRow>> _privacyRows(Session s, String path) async {
    final raw = await _request(
      '$_privacyRoot/$path',
      method: 'GET',
      bearer: await _ownerBearer(s),
      paginated: true,
    );
    if (_object(raw['page'])['has_more'] != false) {
      throw Problem.contract;
    }
    return _leaseList(raw['data']);
  }

  Future<List<PrivacyChoice>> privacyPreferences(Session s) async =>
      (await _privacyRows(s, 'consents')).map(PrivacyChoice.new).toList();
  Future<List<PrivacyRecord>> privacyRequests(Session s) async =>
      (await _privacyRows(s, 'requests')).map(PrivacyRecord.new).toList();
  Future<PrivacyChoice> changePrivacy(
    Session s,
    String purpose,
    PrivacyChoice? previous,
    DateTime? expiry,
    String key,
  ) async {
    final withdrawal = previous?.decision == 'GRANTED';
    if (!privacyPurposes.contains(purpose) ||
        previous != null && previous.purpose != purpose ||
        !withdrawal && !noticeAvailable ||
        expiry != null && (withdrawal || !expiry.isAfter(DateTime.now()))) {
      throw Problem.invalid;
    }
    final current = (await privacyPreferences(
      s,
    )).where((v) => v.purpose == purpose).firstOrNull;
    if (current?.made != previous?.made ||
        current?.version != previous?.version ||
        current?.decision != previous?.decision) {
      throw Problem.conflict;
    }
    final version = withdrawal ? previous!.version : noticeVersion.trim(),
        decision = withdrawal ? 'WITHDRAWN' : 'GRANTED';
    final saved = PrivacyChoice(
      await _request(
        '$_privacyRoot/consents',
        key: key,
        bearer: await _ownerBearer(s),
        body: {
          'purpose': purpose,
          'policy_version': version,
          'decision': decision,
          if (expiry != null) 'expires_at': expiry.toUtc().toIso8601String(),
        },
      ),
    );
    final until = saved.raw['expires_at'];
    if (saved.purpose != purpose ||
        saved.version != version ||
        saved.decision != decision ||
        (expiry == null
            ? until != null
            : until == null ||
                  !DateTime.parse(until).isAtSameMomentAs(expiry))) {
      throw Problem.contract;
    }
    return saved;
  }

  Future<PrivacyRecord> privacyRequest(Session s, String id) async {
    if (!uuidV7.hasMatch(id)) {
      throw Problem.invalid;
    }
    final result = PrivacyRecord(
      await _request(
        '$_privacyRoot/requests/$id',
        method: 'GET',
        bearer: await _ownerBearer(s),
      ),
    );
    if (result.id != id) {
      throw Problem.contract;
    }
    return result;
  }

  Future<PrivacyRecord> openPrivacy(
    Session s,
    String type,
    String details,
    String key,
  ) async {
    if (!privacyTypes.contains(type) || details.length > 4000) {
      throw Problem.invalid;
    }
    final result = PrivacyRecord(
      await _request(
        '$_privacyRoot/requests',
        key: key,
        bearer: await _ownerBearer(s),
        body: {
          'request_type': type,
          if (details.isNotEmpty) 'details': details,
        },
      ),
    );
    if (result.type != type ||
        !{'SUBMITTED', 'VERIFIED_REQUESTER'}.contains(result.status)) {
      throw Problem.contract;
    }
    return result;
  }

  Future<PrivacyRecord> verifyPrivacy(
    Session s,
    PrivacyRecord before,
    String key,
  ) async {
    final current = await privacyRequest(s, before.id);
    if (current.status != 'SUBMITTED' ||
        current.version != before.version ||
        current.type != before.type) {
      throw Problem.conflict;
    }
    final result = PrivacyRecord(
      await _request(
        '$_privacyRoot/requests/${before.id}/verify',
        body: {},
        key: key,
        bearer: await _ownerBearer(s),
      ),
    );
    if (result.status != 'VERIFIED_REQUESTER' ||
        result.raw['verified_at'] == null ||
        result.id != before.id) {
      throw Problem.contract;
    }
    return result;
  }

  Future<SavedReport> privacyReport(Session s, PrivacyRecord before) async {
    final current = await privacyRequest(s, before.id);
    final id = _id(current.raw, 'report_id');
    if (!{'ACCESS', 'EXPORT'}.contains(current.type) ||
        before.raw['report_id'] != id) {
      throw Problem.conflict;
    }
    final report = SavedReport(
      await _request(
        '/api/v1/owner/reports/$id',
        method: 'GET',
        bearer: await _ownerBearer(s),
      ),
    );
    if (report.id != id ||
        report.type != 'PRIVACY_EXPORT' ||
        report.property != null) {
      throw Problem.contract;
    }
    return report;
  }
}
