part of 'gateway.dart';

const adviceStates = [
  'REQUESTED',
  'QUOTING',
  'APPOINTED',
  'IN_PROGRESS',
  'REPORT_SUBMITTED',
  'ACCEPTED',
  'DISPUTED',
  'CANCELLED',
];
const advicePurposes = [
  'VALUATION',
  'SURVEY',
  'LEGAL_DUE_DILIGENCE',
  'TITLE_SEARCH',
  'INSPECTION',
  'TAX_ADVICE',
  'CONVEYANCING',
  'OTHER',
];
const adviceCategories = [
  'TITLE',
  'SURVEY',
  'PLANNING',
  'VALUATION',
  'INSPECTION',
  'TAX',
  'LEGAL',
  'FINANCIAL',
  'OTHER',
];
const _advice =
    '/api/v1/property-operations/personal/professional-appointments';

class Practitioner {
  Practitioner._(_Json raw)
    : id = _id(raw, 'account_id'),
      name = _text(raw, 'name'),
      profession = _text(raw, 'profession'),
      issuer = _text(raw, 'issuing_body'),
      region = _text(raw, 'region'),
      expiry = DateTime.parse(_text(raw, 'valid_until'));
  final String id, name, profession, issuer, region;
  final DateTime expiry;
}

class AdviceRecord {
  AdviceRecord._(this.raw)
    : id = _id(raw, 'id'),
      professional = _id(raw, 'professional_ref'),
      name = _text(raw, 'professional_label'),
      version = _revision(raw, 'version'),
      state = _text(raw, 'status'),
      currency = _currency(raw),
      purpose = _text(raw, 'purpose'),
      scope = _text(raw, 'scope'),
      findings = _leaseList(raw['findings']) {
    if (!adviceStates.contains(state) ||
        !advicePurposes.contains(purpose) ||
        (raw['property_id'] == null) == (raw['sale_id'] == null) ||
        _integer(raw, 'paid_minor') < 0 ||
        raw['report_signed'] is! bool) {
      throw Problem.contract;
    }
    for (final field in [
      'property_id',
      'sale_id',
      'report_media_id',
      'data_room_grant_id',
    ]) {
      if (raw[field] != null) _id(raw, field);
    }
    if (raw['quote_amount_minor'] != null) _revision(raw, 'quote_amount_minor');
    if (raw['quote_valid_until'] != null) {
      DateTime.parse(_text(raw, 'quote_valid_until'));
    }
    for (final f in findings) {
      _id(f, 'id');
      _text(f, 'category');
      _text(f, 'severity');
      _text(f, 'summary');
      if (f['used_in_id'] != null) _id(f, 'used_in_id');
    }
  }
  final String id, professional, name, state, currency, purpose, scope;
  final int version;
  final Map<String, dynamic> raw;
  final List<Map<String, dynamic>> findings;
  bool matches(AdviceRecord a) =>
      id == a.id &&
      professional == a.professional &&
      raw['sale_id'] == a.raw['sale_id'] &&
      raw['property_id'] == a.raw['property_id'];
  List<String> get choices => [
    if (state == 'QUOTING' &&
        raw['licence_ref'] != null &&
        raw['quote_amount_minor'] != null &&
        (raw['quote_valid_until'] == null ||
            DateTime.parse(raw['quote_valid_until']).isAfter(DateTime.now())))
      'APPOINT',
    if (raw['sale_id'] != null && ['APPOINTED', 'IN_PROGRESS'].contains(state))
      'GRANT_DATA_ROOM',
    if (raw['data_room_grant_id'] != null) 'REVOKE_DATA_ROOM',
    if (['REPORT_SUBMITTED', 'DISPUTED'].contains(state) &&
        raw['report_signed'] == true &&
        raw['report_media_id'] != null)
      'ACCEPT_REPORT',
    if (state == 'REPORT_SUBMITTED') 'DISPUTE_REPORT',
    if (state == 'ACCEPTED') 'RATE',
    if (adviceStates.take(4).contains(state)) 'CANCEL',
  ];
}

extension PropertyAdviceGateway on Gateway {
  void _personalAdvice(Session s, Workspace w) {
    _professionalPath(s, w);
    if (w.kind != WorkspaceKind.individual || w.role != 'OWNER') {
      throw Problem.denied;
    }
  }

  Future<List<AdviceRecord>> adviceList(
    Session s,
    Workspace w,
    String? status,
  ) async {
    _personalAdvice(s, w);
    if (status != null && !adviceStates.contains(status)) throw Problem.invalid;
    final payload = await _request(
      _advice,
      method: 'GET',
      bearer: s.accessToken,
      paginated: true,
      filters: {'limit': 20, 'status': ?status},
    );
    final items = _leaseList(payload['data']).map(AdviceRecord._).toList();
    if (items.length > 200 ||
        items.map((e) => e.id).toSet().length != items.length ||
        _object(payload['page'])['has_more'] != false ||
        status != null && items.any((a) => a.state != status)) {
      throw Problem.contract;
    }
    return items;
  }

  Future<AdviceRecord> requestAdvice(
    Session s,
    Workspace w,
    Offering card,
    Practitioner person, {
    String? property,
    String? sale,
    required String purpose,
    required String scope,
    required String currency,
    String? due,
    required String intent,
  }) async {
    _personalAdvice(s, w);
    if ((property == null) == (sale == null) ||
        !uuidV7.hasMatch((property ?? sale)!) ||
        !advicePurposes.contains(purpose) ||
        scope.trim().isEmpty ||
        scope.length > 4000 ||
        intent.isEmpty ||
        !RegExp(r'^[A-Z]{3}$').hasMatch(currency)) {
      throw Problem.invalid;
    }
    final current = await offering(s, w, card);
    if (!current.accepting ||
        !current.people.any(
          (p) =>
              p.id == person.id &&
              p.name == person.name &&
              p.expiry.isAfter(DateTime.now()),
        )) {
      throw Problem.conflict;
    }
    final result = AdviceRecord._(
      await _request(
        _advice,
        bearer: s.accessToken,
        key: intent,
        requiredStatus: 201,
        canonicalProperty: property,
        requireCanonicalHeader: property != null,
        body: {
          'property_id': ?property,
          'sale_id': ?sale,
          'purpose': purpose,
          'scope': scope.trim(),
          'currency': currency,
          'due_by': ?due,
          'professional_ref': person.id,
          'professional_label': person.name,
        },
      ),
    );
    if (result.state != 'REQUESTED' ||
        result.professional != person.id ||
        result.raw['sale_id'] != sale ||
        result.scope != scope.trim() ||
        result.purpose != purpose ||
        result.currency != currency) {
      throw Problem.contract;
    }
    return result;
  }

  Future<AdviceRecord> adviceRead(
    Session s,
    Workspace w,
    AdviceRecord a,
  ) async {
    _personalAdvice(s, w);
    final current = AdviceRecord._(
      await _request('$_advice/${a.id}', method: 'GET', bearer: s.accessToken),
    );
    if (!current.matches(a)) throw Problem.contract;
    return current;
  }

  Future<AdviceRecord> changeAdvice(
    Session s,
    Workspace w,
    AdviceRecord a,
    String intent,
    Map<String, dynamic> data, {
    String? finding,
  }) async {
    final fresh = await adviceRead(s, w, a);
    if (fresh.version != a.version || intent.isEmpty) throw Problem.conflict;
    final action = data['action'];
    if (finding == null) {
      if (!fresh.choices.contains(action)) throw Problem.conflict;
      if (action == 'APPOINT' &&
          (!['OFF_PLATFORM', 'PLATFORM'].contains(data['fee_collection']) ||
              fresh.raw['conflict_declared'] == true &&
                  data['acknowledge_conflict'] != true)) {
        throw Problem.invalid;
      }
      if (action == 'GRANT_DATA_ROOM' &&
          (data['categories'] is! List ||
              (data['categories'] as List).isEmpty ||
              !(data['categories'] as List).every(adviceCategories.contains) ||
              data['expires_in_days'] is! int ||
              data['expires_in_days'] < 1 ||
              data['expires_in_days'] > 30)) {
        throw Problem.invalid;
      }
    } else if (!['ACCEPTED', 'REPORT_SUBMITTED'].contains(fresh.state) ||
        !fresh.findings.any(
          (f) => f['id'] == finding && f['used_in_id'] == null,
        ) ||
        ![
          'maintenance_request',
          'due_diligence_item',
        ].contains(data['target_type']) ||
        !uuidV7.hasMatch(data['target_id'] ?? '')) {
      throw Problem.invalid;
    }
    final result = AdviceRecord._(
      await _request(
        '$_advice/${a.id}${finding == null ? '' : '/findings/$finding/use'}',
        method: finding == null ? 'PATCH' : 'POST',
        key: intent,
        version: finding == null ? a.version : null,
        bearer: s.accessToken,
        requiredStatus: 200,
        body: data,
      ),
    );
    final valid = finding != null
        ? result.findings.any(
            (f) =>
                f['id'] == finding &&
                f['used_in_id'] == data['target_id'] &&
                f['used_in_type'] == data['target_type'],
          )
        : switch (action) {
            'APPOINT' =>
              result.state == 'APPOINTED' &&
                  result.raw['fee_collection'] == data['fee_collection'],
            'CANCEL' =>
              result.state == 'CANCELLED' &&
                  result.raw['data_room_grant_id'] == null,
            'DISPUTE_REPORT' => result.state == 'DISPUTED',
            'ACCEPT_REPORT' =>
              result.state == 'ACCEPTED' &&
                  result.raw['data_room_grant_id'] == null,
            'RATE' => result.raw['rating'] == data['rating'],
            'GRANT_DATA_ROOM' =>
              result.raw['data_room_grant_id'] != null &&
                  result.raw['data_room_grant_id'] !=
                      a.raw['data_room_grant_id'],
            'REVOKE_DATA_ROOM' => result.raw['data_room_grant_id'] == null,
            _ => false,
          };
    if (!result.matches(a) || !valid) throw Problem.contract;
    return result;
  }
}
