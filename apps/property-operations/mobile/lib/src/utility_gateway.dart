part of 'gateway.dart';

const utilityTypes = [
  'ELECTRICITY',
  'WATER',
  'GAS',
  'INTERNET',
  'WASTE',
  'SECURITY',
  'DIESEL_GENERATOR',
  'OTHER',
];
const meterTypes = ['PREPAID', 'POSTPAID', 'SHARED', 'NONE'];
const utilityParties = ['OWNER', 'TENANT', 'SHARED'];
const allocationMethods = ['EQUAL', 'PERCENTAGE', 'FIXED', 'SUB_METER'];

class UtilityAccount {
  UtilityAccount(Map<String, dynamic> o, String propertyId)
    : id = _id(o, 'id'),
      property = _id(o, 'property_id'),
      unit = _optional(o, 'unit_id'),
      type = _text(o, 'utility_type'),
      provider = _text(o, 'provider_name'),
      meter = _text(o, 'meter_type'),
      number = _optional(o, 'meter_number'),
      party = _text(o, 'responsibility'),
      suffix = _optional(o, 'account_ref_last4'),
      status = _text(o, 'status'),
      version = _revision(o, 'version'),
      rule = _integer(o, 'allocation_rule_version') {
    if (property != propertyId ||
        !utilityTypes.contains(type) ||
        !meterTypes.contains(meter) ||
        !utilityParties.contains(party) ||
        !['ACTIVE', 'CLOSED'].contains(status) ||
        !validSuffix(suffix) ||
        rule < 0 ||
        unit.isNotEmpty && !uuidV7.hasMatch(unit)) {
      throw Problem.contract;
    }
  }
  final String id,
      property,
      unit,
      type,
      provider,
      meter,
      number,
      party,
      suffix,
      status;
  final int version, rule;
  static bool validSuffix(String suffix) =>
      RegExp(r'^[a-zA-Z0-9]{0,4}$').hasMatch(suffix);
}

class AllocationPlan {
  AllocationPlan(this.method, List<({String party, int value})> input)
    : shares = List.unmodifiable(input) {
    final names = shares.map((s) => s.party.trim().toLowerCase()).toSet();
    final sum = shares.fold<int>(0, (n, s) => n + s.value);
    if (!allocationMethods.contains(method) ||
        shares.isEmpty ||
        shares.length > 50 ||
        names.length != shares.length ||
        shares.any(
          (s) =>
              s.party.trim().isEmpty ||
              s.party.length > 64 ||
              s.value < 0 ||
              s.value > 9007199254740991,
        ) ||
        sum < 0 ||
        sum > 9007199254740991 ||
        (method == 'EQUAL' && sum != 0) ||
        (method == 'PERCENTAGE' && sum != 10000) ||
        (method == 'SUB_METER' && sum == 0)) {
      throw Problem.invalid;
    }
  }
  final String method;
  final List<({String party, int value})> shares;
  Map<String, dynamic> get body => {
    'method': method,
    'shares': [
      for (final s in shares) {'party': s.party.trim(), 'value': s.value},
    ],
  };
}

extension UtilityGateway on Gateway {
  Future<List<UtilityAccount>> utilityAccounts(
    Session s,
    String property,
  ) async {
    if (!uuidV7.hasMatch(property)) {
      throw Problem.invalid;
    }
    final raw = await _request(
      '/api/v1/owner/properties/$property/utilities',
      method: 'GET',
      bearer: await _ownerBearer(s),
      paginated: true,
    );
    if (_object(raw['page'])['has_more'] != false) {
      throw Problem.contract;
    }
    return _leaseList(
      raw['data'],
    ).map((v) => UtilityAccount(v, property)).toList();
  }

  Future<UtilityAccount> saveUtility(
    Session s,
    String property,
    UtilityAccount? item,
    Map<String, dynamic> draft,
    String intent,
  ) async {
    if (!uuidV7.hasMatch(property) ||
        item != null &&
            (item.property != property || item.type != draft['utility_type']) ||
        !UtilityAccount.validSuffix(_optional(draft, 'account_ref_last4')) ||
        !utilityTypes.contains(draft['utility_type']) ||
        !meterTypes.contains(draft['meter_type']) ||
        !utilityParties.contains(draft['responsibility']) ||
        !{
          'unit_id',
          'utility_type',
          'provider_name',
          'account_ref_last4',
          'meter_number',
          'meter_type',
          'responsibility',
          'status',
        }.containsAll(draft.keys)) {
      throw Problem.invalid;
    }
    final raw = await _request(
      item == null
          ? '/api/v1/owner/properties/$property/utilities'
          : '/api/v1/owner/utilities/${item.id}',
      method: item == null ? 'POST' : 'PATCH',
      body: draft,
      bearer: await _ownerBearer(s),
      key: item == null ? intent : null,
      version: item?.version,
    );
    final updated = UtilityAccount(raw, property);
    if (updated.type != draft['utility_type'] ||
        (item == null
            ? updated.unit != _optional(draft, 'unit_id')
            : updated.id != item.id ||
                  updated.version <= item.version ||
                  updated.status != draft['status'] ||
                  updated.unit != item.unit)) {
      throw Problem.contract;
    }
    return updated;
  }

  Future<int> setUtilityRule(
    Session s,
    UtilityAccount item,
    AllocationPlan plan,
    String intent,
  ) async {
    if (item.status != 'ACTIVE') {
      throw Problem.invalid;
    }
    final latest = await utilityAccounts(s, item.property);
    if (!latest.any(
      (v) =>
          v.id == item.id &&
          v.version == item.version &&
          v.rule == item.rule &&
          v.status == 'ACTIVE',
    )) {
      throw Problem.invalid;
    }
    final raw = await _request(
      '/api/v1/owner/utilities/${item.id}/allocation-rule',
      bearer: await _ownerBearer(s),
      key: intent,
      body: plan.body,
    );
    final next = _revision(raw, 'version_no');
    final shares = _leaseList(raw['shares']);
    if (next <= item.rule ||
        raw['method'] != plan.method ||
        shares.length != plan.shares.length) {
      throw Problem.contract;
    }
    for (final (i, share) in shares.indexed) {
      if (share['party'] != plan.shares[i].party.trim() ||
          share['value'] != plan.shares[i].value) {
        throw Problem.contract;
      }
    }
    return next;
  }
}

const readingTypes = ['PERIODIC', 'MOVE_IN', 'MOVE_OUT', 'CORRECTION'];
const readingUnits = ['KWH', 'M3', 'LITRE', 'UNIT', 'OTHER'];

class UtilityReading {
  UtilityReading(Map<String, dynamic> o, UtilityAccount a)
    : id = _id(o, 'id'),
      account = _id(o, 'utility_account_id'),
      type = _text(o, 'reading_type'),
      unit = _text(o, 'unit'),
      date = _text(o, 'read_at'),
      party = _text(o, 'recorded_by_party'),
      corrects = _optional(o, 'corrects_id'),
      media = _optional(o, 'media_id') {
    final raw = o['value'];
    if (raw is! num ||
        !raw.isFinite ||
        raw < 0 ||
        account != a.id ||
        !readingTypes.contains(type) ||
        !readingUnits.contains(unit) ||
        DateTime.tryParse(date) == null) {
      throw Problem.contract;
    }
    value = raw;
  }
  final String id, account, type, unit, date, party, corrects, media;
  late final num value;
}

class UtilityBill {
  UtilityBill(Map<String, dynamic> o, UtilityAccount a)
    : id = _id(o, 'id'),
      account = _id(o, 'utility_account_id'),
      start = _day(o, 'period_start'),
      end = _day(o, 'period_end'),
      currency = _currency(o),
      amount = _integer(o, 'amount_minor'),
      status = _text(o, 'status'),
      reason = _optional(o, 'dispute_reason'),
      file = _optional(o, 'bill_media_id'),
      version = _revision(o, 'version'),
      rule = o['allocation_rule_version'] == null
          ? null
          : _revision(o, 'allocation_rule_version'),
      allocation = lines(o['allocation']),
      original = lines(o['original_allocation']) {
    if (account != a.id ||
        amount < 0 ||
        end.compareTo(start) < 0 ||
        !['RECORDED', 'ALLOCATED', 'DISPUTED', 'RESOLVED'].contains(status)) {
      throw Problem.contract;
    }
  }
  final String id, account, start, end, currency, status, reason, file;
  final int amount, version;
  final int? rule;
  final List<({String party, int amount})> allocation, original;
  static List<({String party, int amount})> lines(dynamic raw) =>
      _leaseList(raw ?? [])
          .map(
            (v) =>
                (party: _text(v, 'party'), amount: _integer(v, 'amount_minor')),
          )
          .toList();
  String? get action => const {
    'RECORDED': 'ALLOCATE',
    'ALLOCATED': 'DISPUTE',
    'DISPUTED': 'RESOLVE',
  }[status];
}

extension UtilityLedgerGateway on Gateway {
  Future<List<Map<String, dynamic>>> _readAccounts(
    Session s,
    UtilityAccount a,
    String path,
  ) async {
    final raw = await _request(
      '/api/v1/owner/properties/${a.property}/$path',
      method: 'GET',
      bearer: await _ownerBearer(s),
      filters: {'utility_account_id': a.id},
      paginated: true,
    );
    if (_object(raw['page'])['has_more'] != false) {
      throw Problem.contract;
    }
    return _leaseList(raw['data']);
  }

  Future<List<UtilityReading>> readings(Session s, UtilityAccount a) async =>
      (await _readAccounts(
        s,
        a,
        'meter-readings',
      )).map((o) => UtilityReading(o, a)).toList();
  Future<List<UtilityBill>> utilityBills(Session s, UtilityAccount a) async =>
      (await _readAccounts(
        s,
        a,
        'utility-bills',
      )).map((o) => UtilityBill(o, a)).toList();
  Future<UtilityReading> recordReading(
    Session s,
    UtilityAccount a,
    Map<String, dynamic> draft,
    String intent,
  ) async {
    final kind = draft['reading_type'];
    final value = draft['value'];
    if (a.status != 'ACTIVE' ||
        !readingTypes.contains(kind) ||
        !readingUnits.contains(draft['unit']) ||
        value is! num ||
        !value.isFinite ||
        value < 0 ||
        (kind == 'CORRECTION') != (draft['corrects_id'] != null) ||
        (['MOVE_IN', 'MOVE_OUT'].contains(kind) && draft['media_id'] == null)) {
      throw Problem.invalid;
    }
    for (final key in ['media_id', 'tenancy_id', 'corrects_id']) {
      if (draft[key] != null && !uuidV7.hasMatch(draft[key])) {
        throw Problem.invalid;
      }
    }
    final row = UtilityReading(
      await _request(
        '/api/v1/owner/properties/${a.property}/meter-readings',
        bearer: await _ownerBearer(s),
        key: intent,
        body: {...draft, 'utility_account_id': a.id},
      ),
      a,
    );
    if (row.type != kind || row.unit != draft['unit']) {
      throw Problem.contract;
    }
    return row;
  }

  Future<UtilityBill> recordBill(
    Session s,
    UtilityAccount a,
    Map<String, dynamic> draft,
    String intent,
  ) async {
    final start = _day(draft, 'period_start'),
        end = _day(draft, 'period_end'),
        amount = _integer(draft, 'amount_minor');
    if (a.status != 'ACTIVE' || start.compareTo(end) > 0 || amount < 0) {
      throw Problem.invalid;
    }
    final row = UtilityBill(
      await _request(
        '/api/v1/owner/properties/${a.property}/utility-bills',
        bearer: await _ownerBearer(s),
        key: intent,
        body: {...draft, 'utility_account_id': a.id},
      ),
      a,
    );
    if (row.amount != amount ||
        row.currency != draft['currency'] ||
        row.start != start ||
        row.end != end) {
      throw Problem.contract;
    }
    return row;
  }

  Future<UtilityBill> actOnBill(
    Session s,
    UtilityAccount a,
    UtilityBill b,
    String reason,
  ) async {
    final act = b.action;
    if (b.account != a.id ||
        act == null ||
        (act == 'DISPUTE' ? reason.trim().isEmpty : a.rule == 0)) {
      throw Problem.invalid;
    }
    final latest = await utilityAccounts(s, a.property);
    if (!latest.any(
      (v) => v.id == a.id && v.rule == a.rule && v.version == a.version,
    )) {
      throw Problem.conflict;
    }
    final row = UtilityBill(
      await _request(
        '/api/v1/owner/utility-bills/${b.id}/action',
        bearer: await _ownerBearer(s),
        version: b.version,
        body: {'action': act, if (act == 'DISPUTE') 'reason': reason.trim()},
      ),
      a,
    );
    if (row.id != b.id ||
        row.version <= b.version ||
        row.amount != b.amount ||
        row.currency != b.currency ||
        row.status !=
            const {
              'ALLOCATE': 'ALLOCATED',
              'DISPUTE': 'DISPUTED',
              'RESOLVE': 'RESOLVED',
            }[act]) {
      throw Problem.contract;
    }
    return row;
  }
}
