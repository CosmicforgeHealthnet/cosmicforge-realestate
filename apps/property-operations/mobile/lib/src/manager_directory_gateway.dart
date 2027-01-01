part of 'gateway.dart';

const _pmPublic = '/api/v1/property-manager/directory';
const _pmOwner = '/api/v1/owner/managers';
const _pmQuotes = '/api/v1/owner/manager-quotes';
const _pmAppointments = '/api/v1/owner/manager-appointments';
const managerServices = [
  'LONG_LET_MANAGEMENT',
  'SHORT_LET_MANAGEMENT',
  'COMMERCIAL_MANAGEMENT',
  'LAND_MANAGEMENT',
  'HOSPITALITY_OPERATIONS',
  'INSPECTION',
];
const managerCategories = [
  'RESIDENTIAL',
  'COMMERCIAL',
  'LAND',
  'HOSPITALITY',
  'MIXED',
];
const cancellableManagerRequests = [
  'REQUESTED',
  'PENDING_SIGNATURE',
  'PENDING_AUTHORITY',
];

InboxRow _managerProfile(InboxRow row) {
  _id(row, 'profile_id');
  _id(row, 'profile_version_id');
  _text(row, 'display_name');
  _integer(row, 'years_experience');
  if (row['emergency_coverage'] is! bool || row['bio'] is! String) {
    throw Problem.contract;
  }
  for (final k in ['languages', 'specialisations', 'region_codes']) {
    if (row[k] != null &&
        (row[k] is! List || !(row[k] as List).every((v) => v is String))) {
      throw Problem.contract;
    }
  }
  for (final b in _leaseList(row['badges'] ?? [])) {
    _text(b, 'kind');
    _text(b, 'source');
  }
  for (final r in _leaseList(row['offers'] ?? [])) {
    _id(r, 'price_book_id');
    _text(r, 'service_code');
    _text(r, 'region_code');
    _text(r, 'currency');
    _text(r, 'interval');
    if (r['from_price_minor'] != null && !_validLimit(r['from_price_minor'])) {
      throw Problem.contract;
    }
  }
  return row;
}

void _checkRate(InboxRow r) {
  for (final k in ['model', 'currency', 'interval']) {
    _text(r, k);
  }
  if (r['unit_amount_minor'] != null) {
    _integer(r, 'unit_amount_minor');
  }
  for (final v in _leaseList(r['tiers'] ?? [])) {
    _integer(v, 'amount_minor');
    _integer(v, 'from');
  }
  if (r['bundle'] != null) {
    _integer(_object(r['bundle']), 'amount_minor');
  }
  if (r['percent'] != null) {
    _integer(_object(r['percent']), 'basis_points');
  }
}

InboxRow _lockedQuote(InboxRow r) {
  for (final k in [
    'id',
    'profile_id',
    'price_book_id',
    'price_book_version_id',
    'package_id',
  ]) {
    _id(r, k);
  }
  for (final k in ['state', 'scope_digest', 'currency', 'interval']) {
    _text(r, k);
  }
  for (final k in [
    'gross_minor',
    'tax_minor',
    'total_minor',
    'term_months',
    'unit_count',
  ]) {
    if (!_validLimit(r[k])) {
      throw Problem.contract;
    }
  }
  DateTime.parse(_text(r, 'expires_at'));
  DateTime.parse(_text(r, 'billing_start'));
  final sites = _leaseList(r['scope']);
  if (sites.isEmpty) {
    throw Problem.contract;
  }
  for (final site in sites) {
    _id(site, 'property_id');
    _text(site, 'region_code');
    if (site['unit_ids'] is! List ||
        (site['unit_ids'] as List).isEmpty ||
        !(site['unit_ids'] as List).every(
          (v) => v is String && uuidV7.hasMatch(v),
        )) {
      throw Problem.contract;
    }
  }
  for (final line in _leaseList(r['lines'])) {
    _integer(line, 'quantity');
    _integer(line, 'amount_minor');
    _integer(line, 'unit_amount_minor');
  }
  if (r['estimated'] is! bool || r['addons'] != null && r['addons'] is! List) {
    throw Problem.contract;
  }
  return r;
}

InboxRow _appointmentRecord(InboxRow r) {
  for (final k in ['id', 'quote_id', 'profile_id']) {
    _id(r, k);
  }
  _text(r, 'state');
  _revision(r, 'version');
  DateTime.parse(_text(r, 'expires_at'));
  if (r['agreement_id'] != null) {
    _id(r, 'agreement_id');
  }
  if (r['quote'] != null) {
    final q = _lockedQuote(_object(r['quote']));
    if (q['id'] != r['quote_id'] || q['profile_id'] != r['profile_id']) {
      throw Problem.contract;
    }
  }
  return r;
}

extension ManagerDirectoryApi on Gateway {
  Future<({List<InboxRow> items, String? next})> findManagers(
    Session s,
    Workspace w,
    Map<String, String> search, {
    bool published = false,
    String? cursor,
  }) async {
    if (search.keys.any(
          (k) => !{
            'language',
            'service_code',
            'property_category',
            'region_code',
            'emergency',
            'capacity_available',
            'currency',
            'max_from_price_minor',
          }.contains(k),
        ) ||
        search.containsKey('max_from_price_minor') &&
            !search.containsKey('currency')) {
      throw Problem.invalid;
    }
    final r = await _request(
      published ? _pmPublic : '$_pmOwner/search',
      method: 'GET',
      bearer: published ? null : await _titleToken(s, w),
      filters: {...search, 'cursor': ?cursor, 'limit': 12},
    );
    return (
      items: _leaseList(r['items']).map(_managerProfile).toList(),
      next: r['next_cursor'] == null ? null : _text(r, 'next_cursor'),
    );
  }

  Future<InboxRow> viewManager(
    Session s,
    Workspace w,
    String profile, {
    bool published = false,
  }) async {
    if (!uuidV7.hasMatch(profile)) {
      throw Problem.invalid;
    }
    final r = _managerProfile(
      await _request(
        '${published ? _pmPublic : _pmOwner}/$profile',
        method: 'GET',
        bearer: published ? null : await _titleToken(s, w),
      ),
    );
    if (r['profile_id'] != profile) {
      throw Problem.contract;
    }
    return r;
  }

  Future<List<InboxRow>> managerCatalogue(
    String profile, {
    bool capacity = false,
  }) async {
    if (!uuidV7.hasMatch(profile)) {
      throw Problem.invalid;
    }
    final rows = _leaseList(
      (await _request(
        '$_pmPublic/$profile/${capacity ? "availability" : "packages"}',
        method: 'GET',
      ))['items'],
    );
    for (final row in rows) {
      _text(row, 'property_category');
      _text(row, 'service_code');
      if (capacity) {
        _text(row, 'region_code');
        _integer(row, 'units_available');
        continue;
      }
      _id(row, 'package_id');
      _text(row, 'name');
      for (final name in ['inclusions', 'exclusions']) {
        if (row[name] != null && row[name] is! List) {
          throw Problem.contract;
        }
      }
      for (final b in _leaseList(row['price_books'])) {
        _id(b, 'price_book_id');
        _text(b, 'region_code');
        final v = _object(b['version']), rule = _object(v['rule']);
        _checkRate(rule);
        _integer(v, 'number');
        DateTime.parse(_text(v, 'effective_from'));
        if (_id(b, 'price_book_version_id') != _id(v, 'id') ||
            b['currency'] != rule['currency'] ||
            v['state'] != 'PUBLISHED') {
          throw Problem.contract;
        }
        if (v['tax'] != null) {
          _integer(_object(v['tax']), 'basis_points');
        }
        for (final a in _leaseList(v['addons'] ?? [])) {
          _text(a, 'name');
          _text(a, 'key');
          _checkRate(_object(a['rule']));
        }
      }
    }
    return rows;
  }

  Future<InboxRow> lockManagerQuote(
    Session s,
    Workspace w,
    String key, {
    required String profile,
    required String property,
    required InboxRow book,
    required List<String> units,
    required List<String> extras,
    required DateTime start,
    required int months,
  }) async {
    if (!uuidV7.hasMatch(profile) ||
        !uuidV7.hasMatch(property) ||
        units.length > 1000 ||
        units.any((v) => !uuidV7.hasMatch(v)) ||
        units.toSet().length != units.length ||
        extras.toSet().length != extras.length ||
        extras.length > 20 ||
        months < 1 ||
        months > 36) {
      throw Problem.invalid;
    }
    final date = start.toIso8601String().substring(0, 10);
    final input = {
      'profile_id': profile,
      'property_id': property,
      'price_book_id': _id(book, 'price_book_id'),
      'expected_price_book_version_id': _id(book, 'price_book_version_id'),
      'unit_ids': units,
      'addons': extras,
      'billing_start': date,
      'term_months': months,
    };
    final q = _lockedQuote(
      await _request(
        _pmQuotes,
        bearer: await _titleToken(s, w),
        key: key,
        body: input,
      ),
    );
    final sites = _leaseList(q['scope']);
    if (q['state'] != 'LOCKED' ||
        q['billing_start'] != date ||
        q['term_months'] != months ||
        q['profile_id'] != profile ||
        q['price_book_id'] != book['price_book_id'] ||
        q['price_book_version_id'] != book['price_book_version_id'] ||
        sites.length != 1 ||
        sites.single['property_id'] != property ||
        units.isNotEmpty &&
            (units.length != sites.single['unit_ids'].length ||
                !units.every((u) => sites.single['unit_ids'].contains(u))) ||
        (q['addons'] ?? []).length != extras.length ||
        !extras.every((x) => q['addons'].contains(x))) {
      throw Problem.contract;
    }
    return q;
  }

  Future<InboxRow> managerReference(
    Session s,
    Workspace w,
    String ref, {
    bool appointment = false,
  }) async {
    if (!uuidV7.hasMatch(ref)) {
      throw Problem.invalid;
    }
    final r = await _request(
      '${appointment ? _pmAppointments : _pmQuotes}/$ref',
      method: 'GET',
      bearer: await _titleToken(s, w),
    );
    if (r['id'] != ref) {
      throw Problem.contract;
    }
    return appointment ? _appointmentRecord(r) : _lockedQuote(r);
  }

  Future<InboxRow> requestManager(
    Session s,
    Workspace w,
    InboxRow reviewed,
    String key,
  ) async {
    final q = await managerReference(s, w, _id(reviewed, 'id'));
    if (q['state'] != 'LOCKED' ||
        !DateTime.parse(q['expires_at']).isAfter(DateTime.now()) ||
        !DateTime.parse(
          q['expires_at'],
        ).isAtSameMomentAs(DateTime.parse(reviewed['expires_at'])) ||
        [
          'profile_id',
          'scope_digest',
          'price_book_version_id',
          'currency',
          'total_minor',
        ].any((k) => q[k] != reviewed[k])) {
      throw Problem.conflict;
    }
    final r = _appointmentRecord(
      await _request(
        _pmAppointments,
        bearer: await _titleToken(s, w),
        key: key,
        body: {'quote_id': q['id']},
      ),
    );
    if (r['state'] != 'REQUESTED' ||
        r['quote_id'] != q['id'] ||
        r['profile_id'] != q['profile_id']) {
      throw Problem.contract;
    }
    return r;
  }

  Future<InboxRow> cancelManager(
    Session s,
    Workspace w,
    InboxRow before,
    String reason,
    String key,
  ) async {
    if (reason.trim().isEmpty || reason.length > 500) {
      throw Problem.invalid;
    }
    final id = _id(before, 'id'),
        a = await managerReference(s, w, id, appointment: true);
    if (!cancellableManagerRequests.contains(a['state']) ||
        a['version'] != before['version']) {
      throw Problem.conflict;
    }
    final r = _appointmentRecord(
      await _request(
        '$_pmAppointments/$id/cancel',
        bearer: await _titleToken(s, w),
        key: key,
        body: {'reason': reason.trim()},
      ),
    );
    if (r['id'] != id ||
        r['quote_id'] != a['quote_id'] ||
        r['state'] != 'CANCELLED') {
      throw Problem.contract;
    }
    return r;
  }
}
