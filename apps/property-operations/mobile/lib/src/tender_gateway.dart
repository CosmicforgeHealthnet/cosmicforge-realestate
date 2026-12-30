part of 'gateway.dart';

const _measured = ['KG', 'TONNE', 'M', 'M2', 'ML', 'L', 'M3'];
const quoteUnits = [
  'PIECE',
  'PAIR',
  'BAG',
  'ROLL',
  'SHEET',
  'SET',
  'PACK',
  'CARTON',
  'PALLET',
  ..._measured,
  'HOUR',
  'DAY',
  'WEEK',
  'MONTH',
];

bool _validQuantity(InboxRow row) {
  final q = row['quantity'], unit = row['unit'];
  return q is String &&
      quoteUnits.contains(unit) &&
      RegExp(r'^(0|[1-9][0-9]{0,17})([.][0-9]{1,6})?$').hasMatch(q) &&
      RegExp('[1-9]').hasMatch(q) &&
      (!q.contains('.') || _measured.contains(unit));
}

BigInt _micros(String q) {
  final parts = q.split('.');
  return BigInt.parse(
    parts.first + (parts.length == 1 ? '000000' : parts.last.padRight(6, '0')),
  );
}

({int total, int tax})? quotePrice(InboxRow bid) {
  if (!_validQuantity(bid)) return null;
  final qty = _micros(bid['quantity']), scale = BigInt.from(1000000);
  for (final key in [
    'unit_minor',
    'shipping_per_unit_minor',
    'tax_per_unit_minor',
  ]) {
    if (!SupplySite.validAmount(bid[key])) return null;
  }
  if (bid['unit_minor'] == 0) return null;
  final tax = qty * BigInt.from(bid['tax_per_unit_minor']);
  final total =
      tax +
      qty *
          (BigInt.from(bid['unit_minor']) +
              BigInt.from(bid['shipping_per_unit_minor']));
  if (tax % scale != BigInt.zero ||
      total % scale != BigInt.zero ||
      total > BigInt.from(9000000000000000) * scale) {
    return null;
  }
  return (total: (total ~/ scale).toInt(), tax: (tax ~/ scale).toInt());
}

bool quoteReady(InboxRow request, InboxRow bid, DateTime now) {
  final grant = request['grant'],
      supplier = request['supplier'],
      cost = quotePrice(bid);
  if (cost == null ||
      supplier == null ||
      !['OPEN', 'PARTIALLY_AWARDED'].contains(supplier['state'])) {
    return false;
  }
  final line = _leaseList(
    grant['lines'],
  ).where((l) => l['id'] == bid['rfq']['line_id']).firstOrNull;
  return line != null &&
      now.isBefore(DateTime.parse(grant['deadline'])) &&
      now.isBefore(DateTime.parse(bid['expires_at'])) &&
      !now
          .toUtc()
          .add(Duration(days: bid['lead_days']))
          .isAfter(DateTime.parse(bid['due_at'])) &&
      !now.isAfter(
        DateTime.parse(request['observed_at']).add(const Duration(minutes: 10)),
      ) &&
      _micros(bid['quantity']) <= _micros(line['quantity']) &&
      cost.total <= grant['budget_minor'] - supplier['committed_minor'];
}

void validateQuoteInput(InboxRow data, bool company, DateTime now) {
  final invites = data['invite'] as List,
      lines = _leaseList(data['lines']),
      deadline = DateTime.parse(data['deadline']);
  final region = utf8.encode(data['region']).length;
  if (invites.isEmpty ||
      invites.length > 10 ||
      invites.any((s) => s is! String || !uuidV7.hasMatch(s)) ||
      invites.map((s) => s.toString().toLowerCase()).toSet().length !=
          invites.length ||
      lines.isEmpty ||
      lines.length > 10 ||
      !deadline.isAfter(now) ||
      deadline.isAfter(now.add(const Duration(days: 29))) ||
      region < 2 ||
      region > 32 ||
      !SupplySite.validAmount(data['budget_minor']) ||
      data['budget_minor'] == 0) {
    throw Problem.invalid;
  }
  if (company) {
    _id(data, 'budget_id');
    _revision(data, 'budget_line_no');
  } else if (data['budget_id'] != null || data['budget_line_no'] != null) {
    throw Problem.invalid;
  }
  if (data['replacement'] != null) {
    _id(data['replacement'], 'asset_id');
    _revision(data['replacement'], 'version');
  }
  for (final l in lines) {
    final due = DateTime.parse(l['due_at']),
        bytes = utf8.encode(l['specification'].trim()).length;
    final type = _text(l, 'type_id');
    if (!RegExp(
          r'^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$',
        ).hasMatch(type) ||
        type == '00000000-0000-0000-0000-000000000000' ||
        !due.isAfter(deadline) ||
        due.isAfter(now.add(const Duration(days: 30))) ||
        bytes < 5 ||
        bytes > 500 ||
        !_validQuantity(l)) {
      throw Problem.invalid;
    }
    for (final key in ['allowed_brands', 'allowed_grades']) {
      final labels = l[key] as List;
      if (labels.length > 20 ||
          labels.any(
            (s) =>
                s is! String || s.trim().isEmpty || utf8.encode(s).length > 100,
          )) {
        throw Problem.invalid;
      }
    }
  }
}

void checkQuote(InboxRow q, SupplySite site, {String? reference}) {
  final g = _object(q['grant']),
      id = _id(g, 'id'),
      lines = _leaseList(g['lines']),
      supplier = q['supplier'];
  final digest = RegExp(r'^[a-f0-9]{64}$');
  _revision(q, 'version');
  _revision(g, 'source_version');
  DateTime.parse(_text(g, 'deadline'));
  _text(g, 'region');
  if (reference != null && reference != id ||
      _id(g, 'property_id') != site.place.source ||
      !['PROPOSED', 'APPROVED', 'PUBLISHED'].contains(q['state']) ||
      !digest.hasMatch(_text(g, 'digest')) ||
      !SupplySite.validAmount(g['budget_minor']) ||
      g['budget_minor'] == 0 ||
      lines.isEmpty ||
      lines.length > 10 ||
      g['invite'] is! List ||
      g['invite'].isEmpty ||
      g['invite'].length > 10 ||
      (supplier != null) != (q['state'] == 'PUBLISHED')) {
    throw Problem.contract;
  }
  if (site.company) {
    if (g['organisation_id'] != site.access.member!.org ||
        g['owner_account_id'] != null) {
      throw Problem.contract;
    }
    _id(g, 'budget_id');
    _revision(g, 'budget_line_no');
  } else {
    _id(g, 'owner_account_id');
    if (g['budget_id'] != null ||
        g['organisation_id'] != null ||
        g['budget_line_no'] != 0) {
      throw Problem.contract;
    }
  }
  for (final l in lines) {
    _id(l, 'id');
    _text(l, 'specification');
    _text(l, 'type_id');
    DateTime.parse(_text(l, 'due_at'));
    if (!_validQuantity(l)) throw Problem.contract;
    for (final name in ['allowed_brands', 'allowed_grades']) {
      if (l[name] != null && l[name] is! List) throw Problem.contract;
    }
  }
  if (supplier == null) return;
  final s = _object(supplier),
      offers = _leaseList(s['offers'] ?? []),
      seen = <String>{};
  _revision(s, 'version');
  _text(s, 'state');
  DateTime.parse(_text(q, 'observed_at'));
  if (s['request_id'] != id ||
      s['source_digest'] != g['digest'] ||
      !SupplySite.validAmount(s['committed_minor']) ||
      s['committed_minor'] > g['budget_minor'] ||
      offers.length > 100) {
    throw Problem.contract;
  }
  for (final b in offers) {
    final ref = _object(b['rfq']),
        line = lines.where((l) => l['id'] == ref['line_id']).firstOrNull;
    _id(b, 'product_id');
    _id(b, 'variant_id');
    _revision(b, 'product_version');
    _revision(ref, 'bid_version');
    DateTime.parse(_text(b, 'expires_at'));
    if (line == null ||
        line['due_at'] != b['due_at'] ||
        line['unit'] != b['unit'] ||
        !_validQuantity(b) ||
        !g['invite'].contains(_id(b, 'seller_id')) ||
        !seen.add(_id(ref, 'bid_id')) ||
        ref['request_version'] != s['version'] ||
        ref['request_id'] != id ||
        !digest.hasMatch(_text(ref, 'offer_digest')) ||
        b['lead_days'] is! int ||
        b['lead_days'] < 0 ||
        b['lead_days'] > 1825 ||
        [
          'unit_minor',
          'tax_per_unit_minor',
          'shipping_per_unit_minor',
        ].any((k) => !SupplySite.validAmount(b[k]))) {
      throw Problem.contract;
    }
    for (final attr in ['brand', 'grade']) {
      final labels = (line['allowed_${attr}s'] ?? []) as List;
      if (labels.isNotEmpty && !labels.contains(b[attr])) {
        throw Problem.contract;
      }
    }
  }
}

enum QuoteCommand { approve, sync, select }

extension QuoteGateway on Gateway {
  Future<SupplyPage> quoteList(
    Session a,
    SupplySite site,
    String? cursor,
  ) async {
    if (!site.read || !site.company) throw Problem.denied;
    final page = await _request(
      '${_supplyRoot(site)}/supply/rfqs',
      bearer: await _supplyBearer(a, site),
      method: 'GET',
      filters: {'property_id': site.place.source, 'cursor': ?cursor},
    );
    final rows = _leaseList(page['items']);
    if (rows.length > 50) throw Problem.contract;
    for (final q in rows) {
      checkQuote(q, site);
    }
    final next = rows.length == 50 ? _id(rows.last['grant'], 'id') : null;
    if (next != null && next == cursor) throw Problem.contract;
    return SupplyPage(rows, next);
  }

  Future<InboxRow> quotePropose(
    Session a,
    SupplySite site,
    InboxRow input,
    String key,
  ) async {
    if (!site.create) throw Problem.denied;
    validateQuoteInput(input, site.company, DateTime.now().toUtc());
    final bearer = await _supplyBearer(a, site),
        version = await _supplyVersion(site, bearer);
    final q = await _request(
      '${_supplyRoot(site)}/supply/rfqs',
      bearer: bearer,
      key: key,
      body: {
        ...input,
        'property_id': site.place.source,
        'source_version': version,
      },
    );
    checkQuote(q, site);
    if (q['state'] != 'PROPOSED' ||
        q['grant']['source_version'] != version ||
        q['grant']['budget_minor'] != input['budget_minor']) {
      throw Problem.contract;
    }
    return q;
  }

  Future<InboxRow> quoteRead(
    Session a,
    SupplySite site,
    String reference, {
    InboxRow? before,
    QuoteCommand? action,
    String? key,
    String? approval,
    InboxRow? selected,
  }) async {
    if (!site.read || !uuidV7.hasMatch(reference)) throw Problem.denied;
    final bearer = await _supplyBearer(a, site),
        path = '${_supplyRoot(site)}/supply/rfqs/$reference';
    final q = await _request(path, bearer: bearer, method: 'GET');
    checkQuote(q, site, reference: reference);
    if (action == null) return q;
    final g = _object(q['grant']), now = DateTime.now().toUtc();
    if (key == null ||
        before == null ||
        q['version'] != before['version'] ||
        g['digest'] != before['grant']['digest'] ||
        before['grant']['id'] != reference ||
        !now.isBefore(DateTime.parse(g['deadline']))) {
      throw Problem.conflict;
    }
    if (action == QuoteCommand.select) {
      if (!site.create || selected == null) throw Problem.denied;
      final b = _leaseList(
        q['supplier']?['offers'] ?? [],
      ).where((b) => mapEquals(_object(b['rfq']), selected)).firstOrNull;
      if (b == null || !quoteReady(q, b, now)) throw Problem.conflict;
      final cost = quotePrice(b)!;
      final result = await supplyCreate(
        a,
        site,
        {
          'action': 'SUPPLY_PURCHASE',
          if (site.company) ...{
            'budget_id': g['budget_id'],
            'budget_line_no': g['budget_line_no'],
          },
          'terms': {
            'rfq': b['rfq'],
            'listing_id': b['product_id'],
            'listing_version': b['product_version'],
            'variant_id': b['variant_id'],
            'amount_minor': cost.total,
            'goods_tax_minor': cost.tax,
            'unit': b['unit'],
            'quantity': b['quantity'],
            'currency': 'NGN',
            'deadline': b['due_at'],
          },
        },
        key,
        requiredVersion: g['source_version'],
      );
      if (!mapEquals(_object(result['terms']['rfq']), selected) ||
          result['terms']['quantity'] != b['quantity']) {
        throw Problem.contract;
      }
      return result;
    }
    final publish = action == QuoteCommand.approve;
    if (publish
        ? (!site.approve ||
              q['state'] != 'PROPOSED' ||
              site.company != (approval != null))
        : (!site.write || q['state'] == 'PROPOSED')) {
      throw Problem.denied;
    }
    final suffix = publish
        ? (site.company ? 'approve' : 'authorize')
        : 'reconcile';
    final updated = await _request(
      '$path/$suffix',
      bearer: bearer,
      key: key,
      body: {
        'version': q['version'],
        if (publish) 'digest': g['digest'],
        'approval_id': ?approval,
      },
    );
    checkQuote(updated, site, reference: reference);
    if (updated['version'] <= q['version'] ||
        updated['grant']['digest'] != g['digest'] ||
        updated['state'] != (publish ? 'APPROVED' : 'PUBLISHED')) {
      throw Problem.contract;
    }
    return updated;
  }
}
