part of 'gateway.dart';

enum StayTab {
  extensions('Extensions'),
  jobs('Turnover'),
  claims('Damage claims');

  const StayTab(this.label);
  final String label;
}

enum StayAction {
  status('Confirm stay decision'),
  extend('Propose extension'),
  answer('Send decision'),
  schedule('Schedule job'),
  progress('Save job'),
  damage('Send damage claim'),
  settle('Confirm claim update');

  const StayAction(this.label);
  final String label;
}

const stayTransitions = {
  'PENDING_APPROVAL': ['APPROVE', 'DECLINE'],
  'PENDING_PAYMENT': ['CANCEL'],
  'HOLD': ['CANCEL'],
  'CONFIRMED': ['CHECK_IN', 'NO_SHOW', 'CANCEL'],
  'CHECKED_IN': ['CHECK_OUT'],
};

class StayEntry {
  StayEntry(this.tab, this.raw, Stay row)
    : id = _id(raw, 'id'),
      booking = _id(raw, 'booking_id'),
      version = _revision(raw, 'version'),
      status = _text(raw, 'status') {
    if (booking != row.id) throw Problem.contract;
    switch (tab) {
      case StayTab.jobs:
        if (_id(raw, 'listing_id') != row.listing ||
            raw['checklist'] is! List) {
          throw Problem.contract;
        }
        _text(raw, 'job_type');
        _text(raw, 'assignee_type');
        _text(raw, 'scheduled_for');
      case StayTab.claims:
        if (_currency(raw) != row.currency) throw Problem.contract;
        _integer(raw, 'claimed_minor');
        _integer(raw, 'paid_minor');
        for (final item in _leaseList(raw['items'])) {
          _text(item, 'description');
          _integer(item, 'amount_minor');
        }
      case StayTab.extensions:
        if (_currency(raw) != row.currency) throw Problem.contract;
        _integer(raw, 'amount_minor');
        _integer(raw, 'paid_minor');
        _day(raw, 'new_check_out');
        _text(raw, 'requested_by');
    }
  }
  final StayTab tab;
  final Map<String, dynamic> raw;
  final String id, booking, status;
  final int version;
}

enum HostTab {
  settings('Stay rules'),
  rates('Nightly rates'),
  calendar('Stay calendar');

  const HostTab(this.label);
  final String label;
}

extension StayGateway on Gateway {
  static const _short = '/api/v1/owner/shortlet';
  String _hostPath(String listing, String part) {
    if (!uuidV7.hasMatch(listing)) throw Problem.invalid;
    return '/api/v1/owner/listings/$listing/shortlet/$part';
  }

  Future<List<StayEntry>> stayRecords(Session s, Stay r, StayTab tab) async {
    final raw = await _request(
      switch (tab) {
        StayTab.extensions => '$_short/bookings/${r.id}/extensions',
        StayTab.claims => '$_short/bookings/${r.id}/damage-claims',
        StayTab.jobs => _hostPath(r.listing, 'turnover'),
      },
      method: 'GET',
      bearer: await _ownerBearer(s),
      paginated: true,
      filters: {if (tab == StayTab.jobs) 'booking_id': r.id},
    );
    if (_object(raw['page'])['has_more'] != false) throw Problem.contract;
    return _leaseList(raw['data']).map((v) => StayEntry(tab, v, r)).toList();
  }

  Future<bool> actOnStay(
    Session s,
    Stay r,
    StayAction action,
    Map<String, dynamic> body,
    String key, {
    StayEntry? target,
  }) async {
    if (target != null && target.booking != r.id) throw Problem.invalid;
    final base = '$_short/bookings/${r.id}';
    String path = base;
    int? version;
    StayTab? type;
    switch (action) {
      case StayAction.status:
        if (stayTransitions[r.status]?.contains(body['action']) != true) {
          throw Problem.invalid;
        }
        version = r.version;
      case StayAction.extend:
        type = StayTab.extensions;
        path += '/extensions';
      case StayAction.answer:
        if (target == null ||
            target.tab != StayTab.extensions ||
            target.raw['awaiting'] != 'OWNER' ||
            target.status != 'REQUESTED') {
          throw Problem.invalid;
        }
        type = StayTab.extensions;
        path = '$_short/extensions/${target.id}/decision';
      case StayAction.schedule:
        type = StayTab.jobs;
        path += '/turnover';
      case StayAction.progress:
        if (target == null ||
            target.tab != StayTab.jobs ||
            target.raw['listing_id'] != r.listing) {
          throw Problem.invalid;
        }
        version = target.version;
        type = StayTab.jobs;
        path = '$_short/turnover/${target.id}';
      case StayAction.damage:
        type = StayTab.claims;
        path += '/damage-claims';
      case StayAction.settle:
        if (target == null ||
            target.tab != StayTab.claims ||
            (body['action'] == 'RECORD_SETTLEMENT' &&
                target.raw['settlement'] != 'OFF_PLATFORM')) {
          throw Problem.invalid;
        }
        type = StayTab.claims;
        path = '$_short/damage-claims/${target.id}/action';
    }
    if (target != null &&
        (action == StayAction.answer || action == StayAction.settle)) {
      final latest = await stayRecords(s, r, target.tab);
      if (!latest.any(
        (entry) =>
            entry.id == target.id &&
            entry.version == target.version &&
            entry.status == target.status &&
            entry.raw['settlement'] == target.raw['settlement'] &&
            entry.raw['awaiting'] == target.raw['awaiting'],
      )) {
        throw Problem.conflict;
      }
    }
    final row = await _request(
      path,
      method: version == null ? 'POST' : 'PATCH',
      version: version,
      key: key,
      body: body,
      bearer: await _ownerBearer(s),
    );
    if (type == null) {
      final next = Stay(row);
      if (next.id != r.id ||
          next.propertyId != r.propertyId ||
          next.listing != r.listing) {
        throw Problem.contract;
      }
    } else {
      final result = StayEntry(type, row, r);
      if (target != null && result.id != target.id) throw Problem.contract;
    }
    return true;
  }

  Future<Map<String, dynamic>> hostData(
    Session s,
    OwnerListing listing,
    HostTab tab, {
    String? from,
    String? to,
    Map<String, dynamic>? draft,
    int? version,
    String? intent,
  }) async {
    if (listing.type != 'SHORT_LET') throw Problem.invalid;
    final rules = tab == HostTab.settings;
    if (rules && draft != null && (version == null || version < 0)) {
      throw Problem.invalid;
    }
    final raw = await _request(
      _hostPath(listing.id, tab.name),
      method: draft == null ? 'GET' : 'PUT',
      version: version,
      body: draft,
      key: intent,
      bearer: await _ownerBearer(s),
      paginated: !rules,
      allowMissingStayRules: rules && draft == null,
      filters: {'from': ?from, 'to': ?to},
    );
    if (rules) {
      if (raw.isEmpty && draft == null) {
        return {'version': 0, 'settings': <String, dynamic>{}};
      }
      if (_id(raw, 'listing_id') != listing.id) throw Problem.contract;
      _revision(raw, 'version');
      final data = _object(raw['settings']);
      _leaseList(data['add_ons'] ?? []);
      for (final name in [
        'max_guests',
        'min_nights',
        'max_nights',
        'damage_claim_window_hours',
      ]) {
        _integer(data, name);
      }
    } else {
      if (draft == null && _object(raw['page'])['has_more'] != false) {
        throw Problem.contract;
      }
      for (final v in _leaseList(raw['data'])) {
        if (tab == HostTab.rates) {
          _day(v, 'start_date');
          _day(v, 'end_date');
          _integer(v, 'nightly_rate_minor');
        } else {
          _day(v, 'day');
          _text(v, 'status');
        }
      }
    }
    return raw;
  }
}
