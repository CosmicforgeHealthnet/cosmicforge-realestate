part of 'gateway.dart';

enum SupplyList {
  orders('Order history', 'orders'),
  rentals('Rentals', 'rentals'),
  visits('Service bookings', 'service-bookings'),
  returns('Returns', 'returns'),
  warranties('Warranties', 'warranties'),
  materials('Materials', 'products'),
  artists('Artisan services', 'services'),
  hire('Equipment hire', 'equipment'),
  vendors('Vendors', 'vendors'),
  wholesale('Wholesale', 'wholesale');

  const SupplyList(this.title, this.path);
  final String title, path;
  bool get catalogue => index >= materials.index;
  bool get companyOnly => this == wholesale || (!catalogue && this != orders);
  String get key => switch (this) {
    wholesale => 'wholesale_price_book_id',
    vendors => 'product_id',
    _ => 'id',
  };
}

class SupplySite {
  SupplySite(this.access, this.place);
  final InboxAccess access;
  final InboxProperty place;
  bool get company => access.member != null;
  bool get allowed => access.permits('maintenance:read', place.source);
  bool get read => allowed && ProjectSite.finance(access, 'read');
  bool get write =>
      read &&
      access.permits('maintenance:write', place.source) &&
      ProjectSite.finance(access, 'write');
  bool get approve =>
      read &&
      access.permits('maintenance:write', place.source) &&
      ProjectSite.finance(access, 'approve');
  bool get create => write && access.permits('property:read', place.source);
  void guard() {
    if (!allowed || !uuidV7.hasMatch(place.source)) throw Problem.denied;
  }

  void validate(InboxRow r, {String? reference}) {
    guard();
    final id = _id(r, 'id'), digest = _text(r, 'digest');
    _revision(r, 'version');
    if (reference != null && reference != id ||
        _id(r, 'property_id') != place.source ||
        !RegExp(r'^[0-9a-f]{64}$').hasMatch(digest)) {
      throw Problem.contract;
    }
    if (![
          'SUPPLY_SERVICE',
          'SUPPLY_PURCHASE',
          'SUPPLY_RENTAL',
          'SUPPLY_RETURN',
        ].contains(r['action']) ||
        r['direct'] is! bool) {
      throw Problem.contract;
    }
    final state = _text(r, 'state'), t = _object(r['terms']);
    _id(t, 'listing_id');
    _revision(t, 'listing_version');
    _revision(t, 'source_version');
    DateTime.parse(_text(t, 'deadline'));
    if (t['currency'] != 'NGN' || !validAmount(t['amount_minor'])) {
      throw Problem.contract;
    }
    if (r['handover'] != null) {
      final h = _object(r['handover']);
      _id(h, 'assignment_id');
      _id(h, 'manager_id');
      _revision(h, 'permission_version');
      DateTime.parse(_text(h, 'expires_at'));
      if (r['direct'] == true || r['action'] == 'SUPPLY_RETURN') {
        throw Problem.contract;
      }
    }
    if (r['provider'] != null) {
      final s = _object(r['provider']);
      _revision(s, 'version');
      if (_id(s, 'command_id') != id ||
          s['state'] != state ||
          s['source_digest'] != digest) {
        throw Problem.contract;
      }
      final source = _id(s, 'id');
      if (s['quote'] != null) {
        final q = _object(s['quote']);
        if (q['request_id'] != source ||
            q['currency'] != 'NGN' ||
            !validAmount(q['total_minor'])) {
          throw Problem.contract;
        }
        DateTime.parse(_text(q, 'valid_until'));
        _text(q, 'digest');
        for (final l in _leaseList(q['lines'])) {
          if (!validAmount(l['unit_minor'])) throw Problem.contract;
        }
      }
      if (s['invoice'] != null) {
        final i = _object(s['invoice']);
        if (i['order_id'] != source ||
            i['command_id'] != id ||
            i['source_digest'] != digest ||
            i['currency'] != 'NGN' ||
            i['amount_minor'] != t['amount_minor'] ||
            !validAmount(i['fee_minor']) ||
            !validAmount(i['tax_minor'])) {
          throw Problem.contract;
        }
      }
      for (final d in _leaseList(s['deliveries'] ?? [])) {
        _id(d, 'id');
        _text(d, 'digest');
        DateTime.parse(_text(d, 'dispatched_at'));
      }
    }
    if (r['payment'] != null) checkPayment(_object(r['payment']), r);
  }

  static bool validAmount(dynamic n) =>
      n is int && n >= 0 && n <= 9000000000000000;
  void checkPayment(InboxRow data, InboxRow order) {
    if (data['currency'] != 'NGN' ||
        _id(data, 'intent_id') != order['payment']['intent_id'] ||
        data['amount_minor'] != order['terms']['amount_minor'] ||
        !validAmount(data['refunded_minor']) ||
        !validAmount(data['reversed_minor']) ||
        data['funding_confirmed'] is! bool) {
      throw Problem.contract;
    }
    _text(data, 'state');
    if (data['allocation'] != null) {
      final a = _object(data['allocation']);
      _id(a, 'allocation_id');
      _revision(a, 'version');
      if (!validAmount(a['seller_minor']) ||
          !validAmount(a['released_minor'])) {
        throw Problem.contract;
      }
    }
  }
}

class SupplyPage {
  SupplyPage(this.items, this.next);
  final List<InboxRow> items;
  final String? next;
}

extension SupplyGateway on Gateway {
  Future<InboxPage> supplySites(
    Session s,
    InboxAccess a,
    String? cursor,
  ) async {
    if (!a.permits('maintenance:read')) throw Problem.denied;
    final page = InboxPage(
      await _request(
        '${a.base(s)}/properties/origins',
        method: 'GET',
        bearer: s.accessToken,
        after: cursor,
      ),
      a.workspace,
    );
    if (cursor != null && page.next == cursor) throw Problem.contract;
    page.items.removeWhere((p) => !SupplySite(a, p).allowed);
    return page;
  }

  Future<String> _supplyBearer(Session account, SupplySite site) {
    site.guard();
    return site.company
        ? _companyAccess(account, site.access.member!.org)
        : _ownerBearer(account);
  }

  String _supplyRoot(SupplySite site) =>
      site.company ? '/api/v1/business' : '/api/v1/owner';
  Future<SupplyPage> supplyPage(
    Session account,
    SupplySite site,
    SupplyList list, {
    String? cursor,
    String q = '',
    String region = '',
  }) async {
    if (!site.company && list.companyOnly || !list.catalogue && !site.read) {
      throw Problem.denied;
    }
    final raw = await _request(
      '${_supplyRoot(site)}/supply/${list.catalogue ? "catalogue" : list.path}',
      method: 'GET',
      bearer: await _supplyBearer(account, site),
      filters: {
        'property_id': site.place.source,
        'cursor': ?cursor,
        if (list.catalogue) ...{
          'kind': list.path,
          if (q.isNotEmpty) 'q': q,
          if (region.isNotEmpty) 'region': region,
        },
      },
      paginated: true,
    );
    final page = list.catalogue || site.company
        ? _object(raw['data'])
        : {'items': raw['data']};
    final rows = _leaseList(page['items']);
    if (rows.length > 50) throw Problem.contract;
    for (final row in rows) {
      _id(row, list.key);
      if (!list.catalogue) {
        site.validate(row);
        continue;
      }
      _text(row, list == SupplyList.artists ? 'name' : 'title');
      _revision(
        row,
        list == SupplyList.wholesale ? 'listing_version' : 'version',
      );
      if (list == SupplyList.hire) {
        final t = _object(row['terms']);
        if (t['currency'] != 'NGN' ||
            !SupplySite.validAmount(t['rate_minor']) ||
            !SupplySite.validAmount(t['deposit_minor'])) {
          throw Problem.contract;
        }
        DateTime.parse(_text(row, 'inspected_until'));
      } else if (list != SupplyList.vendors && row['currency'] != 'NGN') {
        throw Problem.contract;
      }
      if (list == SupplyList.materials) {
        for (final v in _leaseList(row['variants'])) {
          _id(v, 'id');
          if (!SupplySite.validAmount(v['price_minor'])) throw Problem.contract;
        }
      }
      if (list == SupplyList.artists) {
        for (final k in ['property_type', 'service_areas']) {
          if (row[k] is! List) throw Problem.contract;
        }
        if (!SupplySite.validAmount(row['rate_minor'])) throw Problem.contract;
      }
      if (list == SupplyList.wholesale) {
        _id(row, 'listing_id');
        _id(row, 'variant_id');
        for (final t in _leaseList(row['tiers'] ?? [])) {
          if (!SupplySite.validAmount(t['unit_price_minor'])) {
            throw Problem.contract;
          }
        }
      }
    }
    final next = page['next_cursor'] != null
        ? _id(page, 'next_cursor')
        : rows.length == 50
        ? _id(rows.last, list.key)
        : null;
    if (cursor != null && next == cursor) throw Problem.contract;
    return SupplyPage(rows, next);
  }

  Future<int> _supplyVersion(SupplySite site, String bearer) async {
    final prop = site.place.source, root = _supplyRoot(site);
    final record = await _request(
      '$root/properties/$prop${site.company ? "" : "/ownership"}',
      method: 'GET',
      bearer: bearer,
    );
    final authority = site.company ? record : _object(record['primary']);
    if (site.company
        ? (record['id'] != prop ||
              record['organisation_id'] != site.access.member!.org ||
              record['kind'] != 'PROPERTY' ||
              record['state'] != 'ACTIVE' ||
              record['currency'] != 'NGN')
        : (record['property_id'] != prop ||
              authority['is_primary'] != true ||
              authority['status'] != 'VERIFIED')) {
      throw Problem.denied;
    }
    return _revision(authority, 'version');
  }

  Future<InboxRow> supplyCreate(
    Session a,
    SupplySite site,
    InboxRow draft,
    String intent, {
    int? requiredVersion,
  }) async {
    if (!site.create ||
        !site.company && draft['terms']['wholesale_price_book_id'] != null) {
      throw Problem.denied;
    }
    final bearer = await _supplyBearer(a, site),
        prop = site.place.source,
        root = _supplyRoot(site);
    final source = await _supplyVersion(site, bearer);
    if (requiredVersion != null && source != requiredVersion) {
      throw Problem.conflict;
    }
    final result = await _request(
      '$root/supply/${site.company ? "purchase-requests" : "orders"}',
      bearer: bearer,
      key: intent,
      body: {
        ...draft,
        'property_id': prop,
        'terms': {..._object(draft['terms']), 'source_version': source},
      },
    );
    site.validate(result);
    if (result['direct'] != true ||
        result['state'] != 'PENDING' ||
        result['action'] != draft['action'] ||
        result['terms']['listing_id'] != draft['terms']['listing_id'] ||
        result['terms']['amount_minor'] != draft['terms']['amount_minor']) {
      throw Problem.contract;
    }
    return result;
  }

  Future<InboxRow> supplyOrder(
    Session a,
    SupplySite site,
    String id, {
    InboxRow? before,
    InboxRow? command,
    String? intent,
    bool payment = false,
  }) async {
    if (!site.read || !uuidV7.hasMatch(id)) throw Problem.denied;
    final bearer = await _supplyBearer(a, site),
        path = '${_supplyRoot(site)}/supply/orders/$id';
    final current = await _request(path, bearer: bearer, method: 'GET');
    site.validate(current, reference: id);
    if (payment) {
      if (current['payment'] == null) throw Problem.conflict;
      final response = await _request(
        '$path/payment',
        method: 'GET',
        bearer: bearer,
      );
      site.checkPayment(response, current);
      return response;
    }
    if (command == null) return current;
    if (intent == null ||
        before == null ||
        current['version'] != before['version'] ||
        current['digest'] != before['digest'] ||
        before['id'] != id) {
      throw Problem.conflict;
    }
    final sync = command['action'] == 'SYNC';
    final transfer = ['GRANT', 'REVOKE'].contains(command['action']);
    bool matches(dynamic target) =>
        target != null &&
        [
          'assignment_id',
          'manager_id',
          'permission_version',
          'expires_at',
        ].every(
          (k) => k == 'expires_at'
              ? DateTime.parse(
                  target[k],
                ).isAtSameMomentAs(DateTime.parse(command['target'][k]))
              : target[k] == command['target'][k],
        );
    if (transfer &&
        (current['direct'] == true ||
            current['action'] == 'SUPPLY_RETURN' ||
            command['digest'] != current['digest'] ||
            command['action'] == 'REVOKE' && !matches(current['handover']))) {
      throw Problem.conflict;
    }
    if (sync ? (!site.write || current['state'] == 'PENDING') : !site.approve) {
      throw Problem.denied;
    }
    final result = await _request(
      '$path/${transfer
          ? "handover"
          : sync
          ? "reconcile"
          : site.company
          ? "approve"
          : "authorize"}',
      key: intent,
      bearer: bearer,
      body: {if (!sync) ...command, 'version': before['version']},
    );
    site.validate(result, reference: id);
    if (transfer &&
        (command['action'] == 'GRANT'
            ? !matches(result['handover'])
            : result['handover'] != null)) {
      throw Problem.contract;
    }
    if (result['version'] <= current['version'] ||
        result['digest'] != current['digest']) {
      throw Problem.contract;
    }
    return result;
  }
}
