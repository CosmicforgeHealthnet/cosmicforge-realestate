part of 'gateway.dart';

const chargeKinds = ['BILLED', 'ACTUAL', 'PAID', 'ADJUSTMENT'];
final categoryPattern = RegExp(r'^[A-Z][A-Z0-9_]{1,63}$');

class ChargeLine {
  ChargeLine(Map<String, dynamic> o)
    : category = _text(o, 'category'),
      expected = _integer(o, 'expected_minor'),
      actual = _integer(o, 'actual_minor'),
      paid = _integer(o, 'paid_minor'),
      billed = _integer(o, 'billed_minor'),
      adjusted = _integer(o, 'adjusted_minor') {
    if (!categoryPattern.hasMatch(category) || expected < 0) {
      throw Problem.contract;
    }
  }
  final String category;
  final int expected, actual, billed, paid, adjusted;
  Map<String, dynamic> get draft => {
    'category': category,
    'expected_minor': expected,
  };
}

class ServiceBudget {
  ServiceBudget(Map<String, dynamic> o, String propertyId)
    : id = _id(o, 'id'),
      property = _id(o, 'property_id'),
      start = _day(o, 'period_start'),
      end = _day(o, 'period_end'),
      currency = _currency(o),
      expected = _integer(o, 'total_expected_minor'),
      version = _revision(o, 'version'),
      status = _text(o, 'status'),
      lines = _leaseList(o['lines']).map(ChargeLine.new).toList() {
    if (property != propertyId ||
        !['DRAFT', 'APPROVED', 'CLOSED'].contains(status) ||
        start.compareTo(end) >= 0 ||
        lines.fold<int>(0, (n, l) => n + l.expected) != expected ||
        lines.map((l) => l.category).toSet().length != lines.length) {
      throw Problem.contract;
    }
  }
  final String id, property, start, end, currency, status;
  final int version, expected;
  final List<ChargeLine> lines;
  Map<String, dynamic> get draft => {
    'period_start': start,
    'period_end': end,
    'currency': currency,
    'categories': lines.map((l) => l.draft).toList(),
  };
}

class ChargeEntry {
  ChargeEntry(Map<String, dynamic> o)
    : id = _id(o, 'id'),
      category = _text(o, 'category'),
      type = _text(o, 'item_type'),
      description = _text(o, 'description'),
      date = _day(o, 'incurred_on'),
      amount = _integer(o, 'amount_minor'),
      prior = _optional(o, 'adjusts_id'),
      files = _rentalStrings(o, 'evidence_media_ids') {
    if (!chargeKinds.contains(type) ||
        (type == 'ADJUSTMENT') != prior.isNotEmpty) {
      throw Problem.contract;
    }
  }
  final String id, category, type, description, date, prior;
  final int amount;
  final List<String> files;
}

extension ChargeGateway on Gateway {
  String _budgets(String property) {
    if (!uuidV7.hasMatch(property)) {
      throw Problem.invalid;
    }
    return '/api/v1/owner/properties/$property/service-charge-budgets';
  }

  String _budget(String id) {
    if (!uuidV7.hasMatch(id)) {
      throw Problem.invalid;
    }
    return '/api/v1/owner/service-charge-budgets/$id';
  }

  Future<List<Map<String, dynamic>>> _lines(Session s, String path) async {
    final raw = await _request(
      path,
      bearer: await _ownerBearer(s),
      method: 'GET',
      paginated: true,
    );
    if (_object(raw['page'])['has_more'] != false) {
      throw Problem.contract;
    }
    return _leaseList(raw['data']);
  }

  Future<List<ServiceBudget>> budgets(Session s, String property) async =>
      (await _lines(
        s,
        _budgets(property),
      )).map((o) => ServiceBudget(o, property)).toList();
  Future<ServiceBudget> budget(Session s, String property, String id) async {
    final result = ServiceBudget(
      await _request(_budget(id), bearer: await _ownerBearer(s), method: 'GET'),
      property,
    );
    if (result.id != id) {
      throw Problem.contract;
    }
    return result;
  }

  Future<List<ChargeEntry>> chargeItems(Session s, ServiceBudget b) async =>
      (await _lines(s, '${_budget(b.id)}/items')).map(ChargeEntry.new).toList();
  Future<ServiceBudget> saveBudget(
    Session s,
    String property,
    ServiceBudget? old,
    Map<String, dynamic> draft,
    String intent,
  ) async {
    if (old != null &&
            (old.property != property ||
                old.status != 'DRAFT' ||
                draft['currency'] != old.currency ||
                draft['period_start'] != old.start) ||
        draft.containsKey('status')) {
      throw Problem.invalid;
    }
    final result = ServiceBudget(
      await _request(
        old == null ? _budgets(property) : _budget(old.id),
        method: old == null ? 'POST' : 'PATCH',
        body: draft,
        key: old == null ? intent : null,
        version: old?.version,
        bearer: await _ownerBearer(s),
      ),
      property,
    );
    if (result.status != 'DRAFT' ||
        result.currency != draft['currency'] ||
        old != null && (result.id != old.id || result.version <= old.version)) {
      throw Problem.contract;
    }
    return result;
  }

  Future<ServiceBudget> advanceBudget(Session s, ServiceBudget old) async {
    if (old.status == 'CLOSED') {
      throw Problem.invalid;
    }
    final next = old.status == 'DRAFT' ? 'APPROVED' : 'CLOSED';
    final result = ServiceBudget(
      await _request(
        _budget(old.id),
        method: 'PATCH',
        version: old.version,
        bearer: await _ownerBearer(s),
        body: {...old.draft, 'status': next},
      ),
      old.property,
    );
    if (result.id != old.id ||
        result.status != next ||
        result.version <= old.version ||
        result.expected != old.expected ||
        result.currency != old.currency) {
      throw Problem.contract;
    }
    return result;
  }

  Future<ChargeEntry> addCharge(
    Session s,
    ServiceBudget b,
    Map<String, dynamic> entry,
    String intent,
  ) async {
    final type = entry['item_type'];
    final amount = _integer(entry, 'amount_minor');
    final files = _rentalStrings(entry, 'evidence_media_ids');
    if (b.status != 'APPROVED' ||
        !chargeKinds.contains(type) ||
        !b.lines.any((l) => l.category == entry['category']) ||
        amount == 0 ||
        amount < 0 && type != 'ADJUSTMENT' ||
        (type == 'ADJUSTMENT') != (entry['adjusts_id'] != null) ||
        files.length > 10 ||
        files.any((v) => !uuidV7.hasMatch(v)) ||
        ['PAID', 'ACTUAL'].contains(type) && files.isEmpty) {
      throw Problem.invalid;
    }
    final result = ChargeEntry(
      await _request(
        '${_budget(b.id)}/items',
        body: entry,
        bearer: await _ownerBearer(s),
        key: intent,
      ),
    );
    if (result.amount != amount ||
        result.category != entry['category'] ||
        result.type != type ||
        result.prior != _optional(entry, 'adjusts_id')) {
      throw Problem.contract;
    }
    return result;
  }
}
