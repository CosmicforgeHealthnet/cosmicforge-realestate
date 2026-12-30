part of 'gateway.dart';

class PracticeVisit {
  PracticeVisit(this.raw)
    : id = _id(raw, 'id'),
      version = _revision(raw, 'version'),
      title = _text(raw, 'title'),
      state = _text(raw, 'state'),
      kind = _text(raw, 'kind'),
      start = DateTime.parse(_text(raw, 'starts_at')).toLocal(),
      end = DateTime.parse(_text(raw, 'ends_at')).toLocal() {
    for (final k in ['mandate_id', 'request_id', 'representative_id']) {
      if (raw[k] != null) _id(raw, k);
    }
    if (raw['mandate_id'] == null && raw['request_id'] == null ||
        !end.isAfter(start) ||
        ![
          'CONSULTATION',
          'DOCUMENT_REVIEW',
          'SITE_VISIT',
          'REGISTRY_VISIT',
          'CLOSING',
        ].contains(kind) ||
        !['REMOTE', 'IN_PERSON'].contains(raw['mode'])) {
      throw Problem.contract;
    }
    _id(raw, 'account_id');
    _text(raw, 'timezone');
    _integer(raw, 'reschedules');
    for (final k in [
      'directions',
      'access_requirements',
      'attendee_name',
      'attendee_authority',
      'reason',
    ]) {
      if (raw[k] is! String) throw Problem.contract;
    }
  }
  final String id, title, state, kind;
  final int version;
  final DateTime start, end;
  final Map<String, dynamic> raw;
  bool get canConfirm => state == 'PROPOSED';
  bool get canCancel =>
      canConfirm || state == 'CONFIRMED' || state == 'IN_PROGRESS';
  String get holder => raw['representative_id'] ?? raw['account_id'];
  Map<String, dynamic> answer(
    bool cancel,
    bool grant,
    String scope,
    String reason,
  ) {
    if (!(cancel ? canCancel : canConfirm)) throw Problem.conflict;
    if (scope.length > 500 ||
        reason.length > 500 ||
        !cancel && reason.isNotEmpty ||
        (grant
            ? (cancel || kind != 'SITE_VISIT' || scope.trim().length < 3)
            : scope.isNotEmpty)) {
      throw Problem.invalid;
    }
    return {
      'version': version,
      'state': cancel ? 'CANCELLED' : 'CONFIRMED',
      'allows_access': grant,
      'scope': scope.trim(),
      'reason': reason.trim(),
    };
  }
}

class PracticeTimeline {
  PracticeTimeline(
    Map<String, dynamic> raw, {
    String? property,
    String? project,
  }) : more = raw['more'] == true,
       decisions = _text(raw, 'decisions'),
       steps = _leaseList(raw['steps'] ?? []),
       money = _leaseList(raw['money'] ?? []) {
    if (steps.length > 300 || raw['more'] is! bool) throw Problem.contract;
    for (final item in _leaseList(raw['mandates'] ?? [])) {
      final id = _id(item, 'id');
      _text(item, 'practice');
      _text(item, 'title');
      if (property != null && item['property_ref'] != property ||
          project != null && item['project_ref'] != project ||
          works.containsKey(id)) {
        throw Problem.contract;
      }
      works[id] = item;
    }
    if (works.length > 200) throw Problem.contract;
    for (final s in steps) {
      _id(s, 'id');
      _text(s, 'kind');
      _text(s, 'state');
      DateTime.parse(_text(s, 'at'));
      _integer(s, 'amount_minor');
      if (!works.containsKey(_id(s, 'mandate_id')) ||
          s['remote'] is! bool ||
          s['action'] is! String ||
          s['title'] is! String) {
        throw Problem.contract;
      }
      if (s['currency'] != '') _currency(s);
    }
    for (final m in money) {
      _currency(m);
      for (final k in amounts.keys) {
        _integer(m, k);
      }
    }
  }
  static const amounts = {
    'awaiting_approval_minor': 'Awaiting approval',
    'approved_minor': 'Approved or collecting',
    'paid_minor': 'Paid',
    'refunded_minor': 'Refunded',
    'disputed_minor': 'Disputed',
  };
  final bool more;
  final String decisions;
  final works = <String, Map<String, dynamic>>{};
  final List<Map<String, dynamic>> steps, money;
}

extension PracticeCalendarGateway on Gateway {
  Future<OwnerPage<PracticeVisit>> visits(
    Session s,
    Workspace ws,
    String? after,
  ) async {
    final data = await _request(
      '${_professionalPath(s, ws)}/bookings',
      method: 'GET',
      bearer: s.accessToken,
      filters: {'limit': 20, 'cursor': ?after},
    );
    final rows = _leaseList(data['items']).map(PracticeVisit.new).toList();
    final next = data['next_cursor'];
    if (rows.length > 20 ||
        next != null &&
            (next is! String ||
                next == after ||
                next.isEmpty ||
                next.length > 512)) {
      throw Problem.contract;
    }
    return (rows: rows, next: next as String?);
  }

  Future<PracticeVisit> answerVisit(
    Session s,
    Workspace ws,
    PracticeVisit chosen,
    String? after,
    bool cancel,
    bool grant,
    String scope,
    String reason,
    String intent,
  ) async {
    final body = chosen.answer(cancel, grant, scope, reason);
    final page = await visits(s, ws, after);
    final current = page.rows
        .where((v) => v.id == chosen.id && v.version == chosen.version)
        .singleOrNull;
    if (current == null ||
        current.holder != chosen.holder ||
        current.start != chosen.start ||
        current.end != chosen.end ||
        current.kind != chosen.kind ||
        current.state != chosen.state ||
        current.raw['mandate_id'] != chosen.raw['mandate_id'] ||
        current.raw['request_id'] != chosen.raw['request_id']) {
      throw Problem.conflict;
    }
    final v = PracticeVisit(
      await _request(
        '${_professionalPath(s, ws)}/bookings/${chosen.id}/answer',
        key: intent,
        bearer: s.accessToken,
        body: body,
      ),
    );
    if (v.id != chosen.id ||
        v.version <= chosen.version ||
        v.state != body['state'] ||
        v.raw['mandate_id'] != chosen.raw['mandate_id'] ||
        v.raw['request_id'] != chosen.raw['request_id']) {
      throw Problem.contract;
    }
    return v;
  }

  Future<PracticeTimeline> timeline(
    Session s,
    Workspace ws,
    String? property,
    String? project,
  ) async {
    final data = await _request(
      '${_professionalPath(s, ws)}/timeline',
      method: 'GET',
      bearer: s.accessToken,
      filters: {'property_ref': ?property, 'project_ref': ?project},
    );
    return PracticeTimeline(data, property: property, project: project);
  }
}
