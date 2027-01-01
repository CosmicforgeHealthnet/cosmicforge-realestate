part of 'gateway.dart';

class StayDeskTicket {
  StayDeskTicket._(_Json row, InboxProperty place)
    : id = _id(row, 'id'),
      property = _id(row, 'property_id'),
      reservation = _id(row, 'reservation_id'),
      version = _revision(row, 'version'),
      kind = _text(row, 'kind'),
      state = _text(row, 'state'),
      statement = _text(row, 'statement'),
      answer = _optional(row, 'answer'),
      outcome = _optional(row, 'outcome_reference'),
      created = _text(row, 'created_at'),
      task = row['guest_request_id'] == null
          ? null
          : _id(row, 'guest_request_id') {
    if (property != place.source ||
        DateTime.tryParse(created) == null ||
        !const {
          'OPEN',
          'ACKNOWLEDGED',
          'DONE',
          'DECLINED',
          'WITHDRAWN',
        }.contains(state)) {
      throw Problem.contract;
    }
    final details = row['details'] == null
        ? <String, dynamic>{}
        : _object(row['details']);
    notes = [
      if (details['date_from'] is String) 'From ${details["date_from"]}',
      if (details['date_to'] is String) 'To ${details["date_to"]}',
      if (details['rooms'] is int) 'Rooms · ${details["rooms"]}',
    ];
  }
  final String id,
      property,
      reservation,
      kind,
      state,
      statement,
      answer,
      outcome,
      created;
  final String? task;
  final int version;
  late final List<String> notes;
  List<String> get choices => switch (state) {
    'OPEN' => ['ACKNOWLEDGED', 'DONE', 'DECLINED'],
    'ACKNOWLEDGED' => ['DONE', 'DECLINED'],
    _ => [],
  };
}

extension StayDeskOperations on Gateway {
  static const path = '${Gateway._po}/business/stay-desk/requests';
  Future<List<StayDeskTicket>> deskRequests(
    Session session,
    InboxAccess access,
    InboxProperty place, {
    required bool all,
    required int offset,
  }) async {
    access.base(session);
    if (access.member == null ||
        !access.permits('pms:read', place.source) ||
        !uuidV7.hasMatch(place.canonical ?? '') ||
        !uuidV7.hasMatch(place.source)) {
      throw Problem.denied;
    }
    if (offset < 0 || offset > 100000 || offset % 20 != 0) {
      throw Problem.invalid;
    }
    final result = await _request(
      path,
      method: 'GET',
      bearer: session.accessToken,
      canonicalProperty: place.canonical,
      requireCanonicalHeader: true,
      requiredStatus: 200,
      filters: {
        'property_id': place.canonical,
        'limit': 20,
        'offset': offset,
        if (all) 'view': 'ALL',
      },
    );
    final items = _leaseList(
      result['items'],
    ).map((v) => StayDeskTicket._(v, place)).toList();
    if (result['limit'] != 20 ||
        result['offset'] != offset ||
        items.length > 20 ||
        items.map((v) => v.id).toSet().length != items.length ||
        !all && items.any((v) => v.choices.isEmpty)) {
      throw Problem.contract;
    }
    return items;
  }

  Future<StayDeskTicket> answerGuest(
    Session session,
    InboxAccess access,
    InboxProperty place,
    StayDeskTicket item, {
    required bool all,
    required int offset,
    required String state,
    required String answer,
    required String outcome,
    required String intent,
  }) async {
    if (item.property != place.source ||
        !access.permits('pms:write', place.source)) {
      throw Problem.denied;
    }
    if (!item.choices.contains(state) ||
        intent.isEmpty ||
        utf8.encode(answer).length > 2000 ||
        state != 'ACKNOWLEDGED' && answer.trim().length < 3 ||
        utf8.encode(outcome).length > 300) {
      throw Problem.invalid;
    }
    final queue = await deskRequests(
      session,
      access,
      place,
      all: all,
      offset: offset,
    );
    if (!queue.any(
      (v) =>
          v.id == item.id &&
          v.reservation == item.reservation &&
          v.version == item.version &&
          v.choices.contains(state),
    )) {
      throw Problem.conflict;
    }
    final result = await _request(
      '$path/${item.id}/answer',
      key: intent,
      bearer: session.accessToken,
      canonicalProperty: place.canonical,
      requireCanonicalHeader: true,
      requiredStatus: 200,
      body: {
        'state': state,
        'version': item.version,
        'answer': answer.trim(),
        if (outcome.trim().isNotEmpty) 'outcome_reference': outcome.trim(),
      },
    );
    final next = StayDeskTicket._(result, place);
    if (next.id != item.id ||
        next.version != item.version + 1 ||
        next.reservation != item.reservation ||
        next.state != state) {
      throw Problem.contract;
    }
    return next;
  }
}
