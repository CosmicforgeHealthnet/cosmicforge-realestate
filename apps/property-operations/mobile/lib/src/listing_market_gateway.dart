part of 'gateway.dart';

String? _marketDate(Map<String, dynamic> o, String key) =>
    o[key] == null ? null : _day(o, key);
DateTime? _localMoment(Map<String, dynamic> o, String key) => o[key] == null
    ? null
    : (DateTime.tryParse(_text(o, key)) ?? (throw Problem.contract)).toLocal();

class MarketWindow {
  MarketWindow(Map<String, dynamic> raw, String type)
    : version = _revision(raw, 'version'),
      status = _text(raw, 'status'),
      start = _marketDate(raw, 'available_from'),
      end = _marketDate(raw, 'available_until'),
      note = _optional(raw, 'note'),
      confirmed = _localMoment(raw, 'last_confirmed_at'),
      due = _localMoment(raw, 'next_confirmation_due') {
    final next = raw['allowed_next_statuses'];
    if (next is! List || next.any((v) => v is! String)) throw Problem.contract;
    choices = [
      'AVAILABLE',
      'TEMP_UNAVAILABLE',
      'OFF_MARKET',
      'OCCUPIED',
      if (type == 'SALE') 'SOLD',
    ].where((v) => v == status || next.contains(v)).toList();
  }
  final String status, note;
  final int version;
  final String? start, end;
  final DateTime? confirmed, due;
  late final List<String> choices;
  bool get canConfirm => status == 'AVAILABLE' || status == 'TEMP_UNAVAILABLE';
  Map<String, dynamic> input(
    String state,
    String? from,
    String? until,
    String text,
  ) {
    if (!choices.contains(state) ||
        text.length > 500 ||
        from != null && until != null && until.compareTo(from) < 0) {
      throw Problem.invalid;
    }
    return {
      'status': state,
      'available_from': ?from,
      'available_until': ?until,
      if (text.trim().isNotEmpty) 'note': text.trim(),
    };
  }
}

class CostItem {
  CostItem(Map<String, dynamic> o)
    : label = _text(o, 'label'),
      timing = _text(o, 'timing'),
      payee = _text(o, 'payable_to'),
      refundable = o['refundable'] == true,
      amount = _integer(o, 'amount_minor');
  final String label, timing, payee;
  final bool refundable;
  final int amount;
}

class ListingEstimate {
  factory ListingEstimate(Map<String, dynamic> raw, String id) {
    if (_id(raw, 'listing_id') != id) throw Problem.contract;
    return ListingEstimate._(
      _object(raw['cost']),
      _id(raw, 'pricing_version_id'),
    );
  }
  ListingEstimate._(Map<String, dynamic> raw, this.reference)
    : currency = _currency(raw),
      upfront = _integer(raw, 'upfront_total_minor'),
      recurring = _integer(raw, 'recurring_per_cycle_minor'),
      refundable = _integer(raw, 'refundable_total_minor'),
      total = _integer(raw, 'term_total_minor'),
      cycle = _text(raw, 'cycle') {
    final lines = raw['lines'],
        extra = raw['optional_lines'] ?? [],
        notes = raw['assumptions'] ?? [];
    if (lines is! List ||
        extra is! List ||
        notes is! List ||
        notes.any((v) => v is! String)) {
      throw Problem.contract;
    }
    items = lines.map(_object).map(CostItem.new).toList();
    optional = extra.map(_object).map(CostItem.new).toList();
    assumptions = notes.cast<String>();
  }
  final String currency, reference, cycle;
  final int upfront, recurring, refundable, total;
  late final List<CostItem> items, optional;
  late final List<String> assumptions;
}

class MarketVersion {
  MarketVersion(Map<String, dynamic> o, bool pricing)
    : number = _revision(o, 'version_no'),
      created = _localMoment(o, 'created_at') ?? (throw Problem.contract) {
    if (pricing) {
      label = _text(o, 'base_period');
      text = _text(o, 'payment_cycle');
      amount = _integer(o, 'base_amount_minor');
      deposit = _integer(o, 'deposit_amount_minor');
      currency = _currency(o);
      active = o['active'] == true;
      accepted = o['accepted'] == true;
    } else {
      label = _text(o, 'reason');
      final snapshot = _object(o['snapshot']);
      text = _text(snapshot, 'title');
      description = _optional(snapshot, 'description');
    }
  }
  final int number;
  final DateTime created;
  late final String label, text;
  String description = '', currency = '';
  bool active = false, accepted = false;
  int? amount, deposit;
}

extension ListingMarketGateway on Gateway {
  static const _owner = OperationsGateway._owner;
  Future<MarketWindow> window(
    Session s,
    OwnerListing listing, {
    int? version,
    Map<String, dynamic>? value,
  }) async {
    if ((version == null) != (value == null)) throw Problem.invalid;
    return MarketWindow(
      await _request(
        '$_owner/listings/${listing.id}/availability',
        bearer: await _ownerBearer(s),
        method: value == null ? 'GET' : 'PUT',
        body: value,
        version: version,
      ),
      listing.type,
    );
  }

  Future<OwnerListing> marketCommand(
    Session s,
    OwnerListing listing,
    String key, {
    required bool copy,
  }) async {
    final raw = await _request(
      '$_owner/listings/${listing.id}/${copy ? 'copy' : 'confirm-availability'}',
      bearer: await _ownerBearer(s),
      body: {},
      key: key,
    );
    final result = OwnerListing(raw, detail: true);
    if (result.propertyId != listing.propertyId ||
        (copy
            ? result.id == listing.id ||
                  result.status != 'DRAFT' ||
                  _id(raw, 'copy_of_listing_id') != listing.id
            : result.id != listing.id)) {
      throw Problem.contract;
    }
    return result;
  }

  Future<ListingEstimate> estimate(
    Session s,
    OwnerListing listing,
    Map<String, dynamic> scenario,
  ) async => ListingEstimate(
    await _request(
      '$_owner/listings/${listing.id}/cost-preview',
      bearer: await _ownerBearer(s),
      body: scenario,
    ),
    listing.id,
  );
  Future<List<MarketVersion>> revisions(
    Session s,
    OwnerListing listing, {
    required bool pricing,
  }) async {
    final result = await _request(
      '$_owner/listings/${listing.id}/${pricing ? 'price-history' : 'versions'}',
      bearer: await _ownerBearer(s),
      method: 'GET',
      paginated: true,
    );
    final rows = result['data'];
    if (rows is! List) throw Problem.contract;
    return rows.map((r) => MarketVersion(_object(r), pricing)).toList();
  }
}
