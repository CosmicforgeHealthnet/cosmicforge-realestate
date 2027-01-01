part of 'gateway.dart';

const _pmAgreements = '/api/v1/owner/manager-agreements';

enum AgreementChoice { sign, end, propose, accept, decline }

InboxRow _managerTerms(InboxRow r, String agreement, {String? change}) {
  if (_id(r, 'id') != (change ?? agreement) ||
      change != null && _id(r, 'agreement_id') != agreement ||
      !RegExp(r'^[a-fA-F0-9]{64}$').hasMatch(_text(r, 'digest'))) {
    throw Problem.contract;
  }
  _revision(r, 'version');
  _text(r, 'state');
  final t = _object(r['terms']),
      parties = _object(t['parties']),
      price = _object(t['price']),
      scope = _object(t['scope']),
      term = _object(t['term']),
      service = _object(t['service']);
  if (t['schema'] != 'pm-management-agreement-v1' ||
      !RegExp(r'^[A-Z]{3}$').hasMatch(_text(price, 'currency'))) {
    throw Problem.contract;
  }
  _id(parties, 'source_party_id');
  _id(_object(parties['manager']), 'profile_id');
  _text(service, 'name');
  _text(price, 'interval');
  _integer(term, 'months');
  DateTime.parse(_text(term, 'starts_on'));
  DateTime.parse(_text(term, 'ends_on'));
  for (final k in ['gross_minor', 'tax_minor', 'total_minor']) {
    if (!_validLimit(price[k])) throw Problem.contract;
  }
  if (price['estimated'] is! bool) throw Problem.contract;
  for (final l in _leaseList(price['lines'])) {
    for (final k in ['quantity', 'unit_amount_minor', 'amount_minor']) {
      _integer(l, k);
    }
  }
  final sites = _leaseList(scope['items']);
  if (sites.isEmpty) throw Problem.contract;
  for (final s in sites) {
    _id(s, 'property_id');
    _text(s, 'region_code');
    if (s['unit_ids'] is! List ||
        (s['unit_ids'] as List).isEmpty ||
        !(s['unit_ids'] as List).every(
          (v) => v is String && uuidV7.hasMatch(v),
        )) {
      throw Problem.contract;
    }
  }
  for (final list in [
    service['inclusions'],
    service['exclusions'],
    price['addons'],
    _object(t['permissions'])['requested_capabilities'],
  ]) {
    if (list != null && (list is! List || !list.every((v) => v is String))) {
      throw Problem.contract;
    }
  }
  _text(_object(t['obligations']), 'owner');
  _text(_object(t['obligations']), 'manager');
  _text(_object(t['termination']), 'handover');
  _integer(_object(t['termination']), 'notice_days');
  for (final k in ['signature', 'fees', 'cancellation', 'reporting']) {
    _text(t, k);
  }
  for (final a in _leaseList(r['acceptances'] ?? [])) {
    _text(a, 'party');
    _text(a, 'digest');
    DateTime.parse(_text(a, 'accepted_at'));
  }
  if (change == null) {
    _id(r, 'current_version_id');
    _revision(r, 'version_number');
    if (r['open_amendment_id'] != null) _id(r, 'open_amendment_id');
    for (final b in _leaseList(r['bindings'] ?? [])) {
      _id(b, 'source_assignment_id');
      _text(b, 'status');
    }
  } else {
    _id(r, 'base_version_id');
    _revision(r, 'number');
    DateTime.parse(_text(r, 'expires_at'));
    DateTime.parse(_text(r, 'effective_on'));
    final pr = _object(r['proration']);
    if (pr['currency'] != price['currency']) throw Problem.contract;
    for (final k in ['credit_minor', 'charge_minor', 'adjustment_minor']) {
      _integer(pr, k);
    }
    for (final k in ['outgoing', 'incoming']) {
      final portion = _object(pr[k]);
      _integer(portion, 'amount_minor');
      _integer(portion, 'total_minor');
    }
  }
  return r;
}

bool ownerSignedTerms(InboxRow r) => _leaseList(
  r['acceptances'] ?? [],
).any((a) => a['party'] == 'OWNER' && a['digest'] == r['digest']);

extension ManagementTermsApi on Gateway {
  Future<InboxRow> managerTerms(
    Session s,
    Workspace w,
    String agreement, {
    String? change,
  }) async {
    if (!uuidV7.hasMatch(agreement) ||
        change != null && !uuidV7.hasMatch(change)) {
      throw Problem.invalid;
    }
    final path = '$_pmAgreements/$agreement';
    return _managerTerms(
      await _request(
        change == null ? path : '$path/amendments/$change',
        method: 'GET',
        bearer: await _titleToken(s, w),
      ),
      agreement,
      change: change,
    );
  }

  Future<InboxRow> decideTerms(
    Session s,
    Workspace w,
    InboxRow reviewed,
    AgreementChoice op,
    String key, {
    String reason = '',
    DateTime? effective,
    int? months,
    String? book,
    List<String> units = const [],
    List<String> extras = const [],
  }) async {
    final amendment =
        op == AgreementChoice.accept || op == AgreementChoice.decline;
    final agreement = _id(reviewed, amendment ? 'agreement_id' : 'id'),
        change = amendment ? _id(reviewed, 'id') : null;
    if (![AgreementChoice.sign, AgreementChoice.accept].contains(op) &&
        (reason.trim().length < 3 || reason.length > 500)) {
      throw Problem.invalid;
    }
    final current = await managerTerms(s, w, agreement, change: change);
    if (current['version'] != reviewed['version'] ||
        current['digest'] != reviewed['digest'] ||
        current['state'] != reviewed['state'] ||
        amendment &&
            !DateTime.parse(current['expires_at']).isAfter(DateTime.now())) {
      throw Problem.conflict;
    }
    final state = current['state'], digest = reviewed['digest'];
    final path = '$_pmAgreements/$agreement';
    final address = change == null ? path : '$path/amendments/$change';
    Future<InboxRow> send(String action, InboxRow body) async => _request(
      '$address/$action',
      key: key,
      bearer: await _titleToken(s, w),
      body: body,
    );
    switch (op) {
      case AgreementChoice.sign:
        if (state != 'PENDING_SIGNATURES' || ownerSignedTerms(current)) {
          throw Problem.conflict;
        }
        final result = await send('accept', {'digest': digest});
        final g = _managerTerms(_object(result['agreement']), agreement);
        if (g['digest'] != digest ||
            !ownerSignedTerms(g) ||
            result['assignment_ids'] is! List ||
            !(result['assignment_ids'] as List).every(
              (v) => v is String && uuidV7.hasMatch(v),
            )) {
          throw Problem.contract;
        }
        return result;
      case AgreementChoice.end:
        if (!['ACTIVE', 'SIGNED'].contains(state)) throw Problem.conflict;
        final r = await send('terminate', {'reason': reason.trim()});
        if (r['agreement_id'] != agreement ||
            !['PENDING', 'RECORDED'].contains(r['pm_termination']) ||
            r['revoked_assignment_ids'] is! List ||
            !(r['revoked_assignment_ids'] as List).every(
              (v) => v is String && uuidV7.hasMatch(v),
            )) {
          throw Problem.contract;
        }
        return r;
      case AgreementChoice.propose:
        if (state != 'ACTIVE' ||
            current['open_amendment_id'] != null ||
            current['termination_effective_on'] != null) {
          throw Problem.conflict;
        }
        if (effective == null ||
            months == null ||
            months < 1 ||
            months > 36 ||
            book != null && !uuidV7.hasMatch(book) ||
            units.length > 1000 ||
            units.any((v) => !uuidV7.hasMatch(v)) ||
            units.toSet().length != units.length ||
            extras.length > 20 ||
            extras.toSet().length != extras.length) {
          throw Problem.invalid;
        }
        final date = effective.toIso8601String().substring(0, 10);
        final r = await send('amend', {
          'reason': reason.trim(),
          'effective_on': date,
          'term_months': months,
          'price_book_id': ?book,
          'unit_ids': units,
          'addons': extras,
        });
        if (r['state'] != 'QUOTED' ||
            r['effective_on'] != date ||
            r['base_version_id'] != current['current_version_id']) {
          throw Problem.contract;
        }
        return _managerTerms(r, agreement, change: _id(r, 'id'));
      case AgreementChoice.accept:
      case AgreementChoice.decline:
        final accept = op == AgreementChoice.accept;
        if (state != 'QUOTED' && (accept || state != 'PENDING_SOURCE') ||
            accept && ownerSignedTerms(current)) {
          throw Problem.conflict;
        }
        final r = _managerTerms(
          accept
              ? await send('accept', {'digest': digest})
              : await send('reject', {'reason': reason.trim()}),
          agreement,
          change: change,
        );
        if (r['digest'] != digest ||
            (accept
                ? !ownerSignedTerms(r)
                : r['state'] !=
                      (state == 'PENDING_SOURCE' ? 'CANCELLED' : 'REJECTED'))) {
          throw Problem.contract;
        }
        return r;
    }
  }
}
