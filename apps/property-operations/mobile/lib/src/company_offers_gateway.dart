part of 'gateway.dart';

const offerTypes = <String, List<String>>{
  'PROPERTY': ['RENT', 'SALE', 'COMMERCIAL_LEASE'],
  'PARCEL': ['LAND_SALE', 'LAND_LEASE'],
  'DEVELOPMENT': ['OFF_PLAN'],
};
const offerMoves = <String, ({List<String> from, String to})>{
  'SUBMIT': (from: ['DRAFT', 'PAUSED'], to: 'IN_REVIEW'),
  'RETURN': (from: ['IN_REVIEW'], to: 'DRAFT'),
  'PUBLISH': (from: ['IN_REVIEW'], to: 'PUBLISHED'),
  'PAUSE': (from: ['PUBLISHED'], to: 'PAUSED'),
  'RESUME': (from: ['PAUSED'], to: 'PUBLISHED'),
  'WITHDRAW': (
    from: ['DRAFT', 'IN_REVIEW', 'PUBLISHED', 'PAUSED'],
    to: 'WITHDRAWN',
  ),
  'COMPLETE': (from: ['PAUSED', 'PUBLISHED'], to: 'COMPLETED'),
};

class OfferSite {
  OfferSite(this.scope, this.source, this.place, this.name) {
    if (!offerTypes.containsKey(scope) ||
        !uuidV7.hasMatch(source) ||
        !uuidV7.hasMatch(place) ||
        scope != 'PROPERTY' && source != place) {
      throw Problem.invalid;
    }
  }
  final String scope, source, place, name;
  String? get header => scope == 'PROPERTY' ? place : null;
  String get path =>
      '${Gateway._po}/business/${scope == 'DEVELOPMENT' ? 'development-offers' : 'market-offers'}';
  bool permits(MemberAuthority m, String code) {
    final rows = m.grants.where(
      (g) =>
          g['capability'] == code &&
          (g['scope_kind'] == scope && g['scope_id'] == source ||
              g['scope_kind'] == 'COMPANY' &&
                  g['scope_id'] == m.org &&
                  g['inherit'] == true),
    );
    return !rows.any((g) => g['deny'] == true) &&
        rows.any((g) => g['amount_limit_minor'] == null);
  }

  void check(Session s, InboxAccess access) {
    access.base(s);
    if (access.member == null ||
        s.membershipVersion != access.workspace.membershipVersion ||
        !permits(access.member!, 'content:read')) {
      throw Problem.denied;
    }
  }
}

class CompanyOffer {
  CompanyOffer(this.raw, this.site, MemberAuthority m)
    : id = _id(raw, 'id'),
      state = _text(raw, 'state'),
      title = _text(raw, 'title'),
      kind = _text(raw, 'kind'),
      version = _revision(raw, 'version'),
      amount = _revision(raw, 'amount_minor'),
      currency = _text(raw, 'currency'),
      attributes = _object(raw['attributes']) {
    if (raw['scope_kind'] != site.scope ||
        raw['scope_id'] != site.source ||
        raw['property_id'] != (site.header == null ? null : site.source) ||
        raw['organisation_id'] != null && raw['organisation_id'] != m.org ||
        !offerTypes[site.scope]!.contains(kind) ||
        !offerMoves.values.any((r) => r.to == state) ||
        !RegExp(r'^[A-Z]{3}$').hasMatch(currency) ||
        DateTime.tryParse(_text(raw, 'created_at')) == null) {
      throw Problem.contract;
    }
    for (final k in ['last_actor_id', 'assigned_to', 'subject_id']) {
      if (raw[k] != null) _id(raw, k);
    }
    if (attributes['media'] != null) {
      final files = attributes['media'];
      if (files is! List ||
          files.length > 40 ||
          files.any((v) => v is! String || !uuidV7.hasMatch(v))) {
        throw Problem.contract;
      }
    }
    frequency = _text(_object(attributes['terms']), 'frequency');
    separated =
        state == 'IN_REVIEW' &&
        [raw['last_actor_id'], raw['assigned_to']].contains(m.actor);
    moves = [
      for (final entry in offerMoves.entries)
        if (entry.value.from.contains(state) &&
            site.permits(
              m,
              ['PUBLISH', 'RETURN'].contains(entry.key)
                  ? 'publication:approve'
                  : 'content:write',
            ) &&
            !(entry.key == 'PUBLISH' && separated))
          entry.key,
    ];
  }
  final OfferSite site;
  final String id, state, title, kind, currency;
  final int version, amount;
  final InboxRow raw, attributes;
  late final String frequency;
  late final bool separated;
  late final List<String> moves;
}

extension CompanyOffersApi on Gateway {
  Future<List<OfferSite>> offerNodes(
    Session account,
    Workspace workspace,
    String scope,
    int start,
    String q,
  ) async {
    if (!['DEVELOPMENT', 'PARCEL'].contains(scope) ||
        start < 0 ||
        start > 100000 ||
        start % 20 != 0 ||
        q.length > 120) {
      throw Problem.invalid;
    }
    final auth = await _authorityAccess(account, workspace);
    for (final cap in ['content:read', '${scope.toLowerCase()}:read']) {
      if (!auth.me.grants.any(
        (g) => g['capability'] == cap && g['deny'] == false,
      )) {
        throw Problem.denied;
      }
    }
    final route = scope == 'DEVELOPMENT' ? 'developments' : 'parcels';
    final page = await _request(
      '/api/v1/business/$route',
      method: 'GET',
      bearer: auth.bearer,
      filters: {'limit': 20, 'offset': start, 'q': q},
    );
    final rows = _leaseList(page['items']);
    if (page['offset'] != start || page['limit'] != 20 || rows.length > 20) {
      throw Problem.contract;
    }
    return rows
        .map((n) {
          if (n['organisation_id'] != auth.me.org || n['kind'] != scope) {
            throw Problem.contract;
          }
          return OfferSite(scope, _id(n, 'id'), n['id'], _text(n, 'name'));
        })
        .where((n) => n.permits(auth.me, 'content:read'))
        .toList();
  }

  Future<({List<OfferSite> items, String? next})> offerProperties(
    Session s,
    InboxAccess access,
    String? after,
  ) async {
    if (access.member == null || !access.permits('content:read')) {
      throw Problem.denied;
    }
    final page = InboxPage(
      await _request(
        '${access.base(s)}/properties/origins',
        method: 'GET',
        bearer: s.accessToken,
        after: after,
      ),
      access.workspace,
    );
    if (page.next != null && after == page.next) throw Problem.contract;
    return (
      items: [
        for (final n in page.items)
          if (n.canonical != null && access.permits('content:read', n.source))
            OfferSite('PROPERTY', n.source, n.canonical!, n.label),
      ],
      next: page.next,
    );
  }

  Future<List<CompanyOffer>> offerPage(
    Session s,
    InboxAccess access,
    OfferSite site,
    int start,
    String? filter,
  ) async {
    site.check(s, access);
    if (start < 0 ||
        start > 100000 ||
        start % 20 != 0 ||
        filter != null && !offerMoves.values.any((m) => m.to == filter)) {
      throw Problem.invalid;
    }
    final page = await _request(
      site.path,
      method: 'GET',
      bearer: s.accessToken,
      canonicalProperty: site.header,
      requireCanonicalHeader: site.header != null,
      filters: {
        'scope_id': site.place,
        'offset': start,
        'limit': 20,
        'state': ?filter,
      },
    );
    final rows = _leaseList(
      page['items'],
    ).map((v) => CompanyOffer(v, site, access.member!)).toList();
    if (page['limit'] != 20 ||
        page['offset'] != start ||
        rows.length > 20 ||
        rows.map((r) => r.id).toSet().length != rows.length ||
        filter != null && rows.any((v) => v.state != filter)) {
      throw Problem.contract;
    }
    return rows;
  }

  Future<({CompanyOffer record, List<InboxRow> history})> offerView(
    Session s,
    InboxAccess access,
    OfferSite site,
    String id,
  ) async {
    site.check(s, access);
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final data = await _request(
      '${site.path}/$id',
      method: 'GET',
      bearer: s.accessToken,
      canonicalProperty: site.header,
      requireCanonicalHeader: site.header != null,
    );
    final record = CompanyOffer(_object(data['record']), site, access.member!);
    final history = _leaseList(data['history']);
    if (record.id != id ||
        history.length > 500 ||
        history.any(
          (r) =>
              r['entity_id'] != id ||
              r['entity_type'] !=
                  (site.scope == 'DEVELOPMENT'
                      ? 'development_offer'
                      : 'market_offer') ||
              DateTime.tryParse(_text(r, 'created_at')) == null,
        )) {
      throw Problem.contract;
    }
    return (record: record, history: history);
  }

  Future<CompanyOffer> writeOffer(
    Session s,
    InboxAccess access,
    OfferSite site, {
    required String intent,
    required String reason,
    required String action,
    required bool confirmed,
    CompanyOffer? original,
    String? kind,
    String? title,
    String? unit,
    String? currency,
    int? amount,
    InboxRow? attributes,
    String? reference,
  }) async {
    site.check(s, access);
    if (!confirmed ||
        intent.isEmpty ||
        reason.trim().length < 3 ||
        utf8.encode(reason.trim()).length > 2000) {
      throw Problem.invalid;
    }
    final body = <String, dynamic>{'reason': reason.trim()};
    var path = site.path;
    String expected;
    if (attributes != null) {
      const safe = {
        'description',
        'property_type',
        'city',
        'state_region',
        'country_code',
        'features',
        'media',
        'floor_area_sqm',
        'land_area_sqm',
        'completion_on',
      };
      if (attributes.keys.any(
        (k) => !safe.contains(k) && (original != null || k != 'terms'),
      )) {
        throw Problem.invalid;
      }
      final files = attributes['media'];
      if (files is! List ||
          files.length > 40 ||
          files.toSet().length != files.length ||
          files.any((v) => v is! String || !uuidV7.hasMatch(v))) {
        throw Problem.invalid;
      }
      if (action == 'SUBMIT' &&
          (files.isEmpty ||
              (attributes['description'] as String).trim().length < 40 ||
              site.scope == 'PARCEL' && attributes['land_area_sqm'] == null)) {
        throw Problem.invalid;
      }
      body['attributes'] = attributes;
    }
    if (original == null) {
      if (!site.permits(access.member!, 'content:write')) throw Problem.denied;
      if (action != 'CREATE' ||
          !offerTypes[site.scope]!.contains(kind) ||
          title == null ||
          title.trim().length < 3 ||
          title.length > 200 ||
          currency == null ||
          !RegExp(r'^[A-Z]{3}$').hasMatch(currency) ||
          amount == null ||
          amount < 1 ||
          amount > 1000000000000000 ||
          unit != null && (!uuidV7.hasMatch(unit) || site.scope == 'PARCEL') ||
          unit == null && ['OFF_PLAN', 'RENT'].contains(kind) ||
          attributes?['terms'] == null) {
        throw Problem.invalid;
      }
      if (site.header != null) {
        final target = await _request(
          '${Gateway._po}/business/properties/${site.place}',
          method: 'GET',
          bearer: s.accessToken,
          canonicalProperty: site.header,
          requireCanonicalHeader: true,
        );
        if (target['id'] != site.source || target['kind'] != 'PROPERTY') {
          throw Problem.contract;
        }
      }
      body.addAll({
        'scope_id': site.place,
        'title': title.trim(),
        'kind': kind,
        'subject_id': ?unit,
        'amount_minor': amount,
        'currency': currency,
      });
      expected = 'DRAFT';
    } else {
      if (original.site.place != site.place ||
          original.site.source != site.source ||
          original.site.scope != site.scope) {
        throw Problem.denied;
      }
      final row = (await offerView(s, access, site, original.id)).record;
      if (row.version != original.version ||
          row.amount != original.amount ||
          row.currency != original.currency) {
        throw Problem.conflict;
      }
      if (!row.moves.contains(action)) throw Problem.denied;
      if (attributes != null && action != 'SUBMIT' ||
          action == 'COMPLETE' &&
              (reference == null ||
                  reference.trim().length < 3 ||
                  reference.length > 300)) {
        throw Problem.invalid;
      }
      body.addAll({
        'action': action,
        'version': row.version,
        if (action == 'COMPLETE') 'external_reference': reference!.trim(),
      });
      expected = offerMoves[action]!.to;
      path += '/${row.id}/transitions';
    }
    final result = CompanyOffer(
      await _request(
        path,
        bearer: s.accessToken,
        canonicalProperty: site.header,
        requireCanonicalHeader: site.header != null,
        body: body,
        key: intent,
        requiredStatus: original == null ? 201 : 200,
      ),
      site,
      access.member!,
    );
    if (result.state != expected ||
        result.amount != (original?.amount ?? amount) ||
        result.currency != (original?.currency ?? currency) ||
        original == null &&
            (result.kind != kind ||
                result.title != title!.trim() ||
                result.raw['subject_id'] != unit) ||
        original != null &&
            (result.id != original.id ||
                result.version != original.version + 1)) {
      throw Problem.contract;
    }
    return result;
  }
}
