part of 'gateway.dart';

const visitTypes = ['PHYSICAL', 'VIRTUAL_LIVE', 'OPEN_HOUSE'];
const visitReasons = [
  'OWNER_UNAVAILABLE',
  'PROPERTY_UNAVAILABLE',
  'SAFETY_CONCERN',
  'CUSTOMER_REQUEST',
  'DUPLICATE',
  'OTHER',
];

class VisitWindow {
  VisitWindow(Map<String, dynamic> o, this.listing)
    : id = _id(o, 'id'),
      start = _localMoment(o, 'starts_at') ?? (throw Problem.contract),
      end = _localMoment(o, 'ends_at') ?? (throw Problem.contract),
      mode = _text(o, 'mode'),
      status = _text(o, 'status'),
      host = _text(o, 'host_type'),
      booked = _integer(o, 'booked'),
      capacity = _integer(o, 'capacity'),
      notes = _optional(o, 'notes') {
    if (_id(o, 'listing_id') != listing ||
        !visitTypes.contains(mode) ||
        !['OPEN', 'CANCELLED'].contains(status) ||
        booked < 0 ||
        capacity < 1 ||
        capacity > 200 ||
        !end.isAfter(start)) {
      throw Problem.contract;
    }
  }
  final String listing, id, mode, status, host, notes;
  final DateTime start, end;
  final int booked, capacity;
  static Map<String, dynamic> input(
    DateTime start,
    DateTime end,
    String mode,
    int capacity,
    String note,
  ) {
    if (!visitTypes.contains(mode) ||
        capacity < 1 ||
        capacity > 200 ||
        note.trim().length > 1000 ||
        !end.isAfter(start) ||
        end.difference(start) > const Duration(hours: 8)) {
      throw Problem.invalid;
    }
    return {
      'starts_at': start.toUtc().toIso8601String(),
      'ends_at': end.toUtc().toIso8601String(),
      'mode': mode,
      'capacity': capacity,
      if (note.trim().isNotEmpty) 'notes': note.trim(),
    };
  }
}

extension ViewingSlotsGateway on Gateway {
  static const path = '/api/v1/owner/viewing-slots';
  Future<List<VisitWindow>> viewingSlots(
    Session session,
    OwnerListing listing,
  ) async {
    final result = await _request(
      path,
      method: 'GET',
      bearer: await _ownerBearer(session),
      filters: {'listing_id': listing.id},
      paginated: true,
    );
    final rows = result['data'];
    if (rows is! List || _object(result['page'])['has_more'] != false) {
      throw Problem.contract;
    }
    return rows.map((r) => VisitWindow(_object(r), listing.id)).toList();
  }

  Future<VisitWindow> scheduleVisit(
    Session session,
    OwnerListing listing,
    DateTime start,
    DateTime end,
    String mode,
    int count,
    String note,
    String key,
  ) async {
    if (!['PUBLISHED', 'PAUSED'].contains(listing.status)) {
      throw Problem.invalid;
    }
    final values = VisitWindow.input(start, end, mode, count, note);
    final result = VisitWindow(
      await _request(
        path,
        bearer: await _ownerBearer(session),
        key: key,
        body: {...values, 'listing_id': listing.id},
      ),
      listing.id,
    );
    if (result.mode != mode ||
        result.status != 'OPEN' ||
        !result.start.isAtSameMomentAs(start) ||
        !result.end.isAtSameMomentAs(end) ||
        result.capacity != count) {
      throw Problem.contract;
    }
    return result;
  }

  Future<VisitWindow> cancelSlot(
    Session session,
    OwnerListing listing,
    VisitWindow slot,
    String reason,
    String key,
  ) async {
    if (listing.id != slot.listing ||
        slot.status != 'OPEN' ||
        !visitReasons.contains(reason)) {
      throw Problem.invalid;
    }
    final result = VisitWindow(
      await _request(
        '$path/${slot.id}/cancel',
        bearer: await _ownerBearer(session),
        key: key,
        body: {'reason_code': reason},
      ),
      listing.id,
    );
    if (result.status != 'CANCELLED' || result.id != slot.id) {
      throw Problem.contract;
    }
    return result;
  }
}
