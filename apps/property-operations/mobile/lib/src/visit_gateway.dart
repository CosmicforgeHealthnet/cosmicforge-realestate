part of 'gateway.dart';

enum VisitAction {
  approve('approve'),
  reschedule('reschedule'),
  cancel('cancel'),
  host('representative'),
  consent('occupant-consent'),
  checkIn('check-in'),
  outcome('outcome'),
  notes('notes');

  const VisitAction(this.path);
  final String path;
}

class VisitAttendance {
  VisitAttendance(Map<String, dynamic> o)
    : party = _text(o, 'party'),
      outcome = _text(o, 'outcome'),
      feedback = _optional(o, 'feedback'),
      rating = o['rating'] == null ? null : _integer(o, 'rating'),
      flag = o['safety_flag'] == true,
      at = _localMoment(o, 'occurred_at') ?? (throw Problem.contract);
  final String party, outcome, feedback;
  final int? rating;
  final bool flag;
  final DateTime at;
}

class Viewing extends OperationRecord {
  Viewing(Map<String, dynamic> o)
    : listing = _id(o, 'listing_id'),
      customer = _id(o, 'customer_ref_id'),
      version = _revision(o, 'version'),
      name = _text(o, 'customer_display_name'),
      mode = _text(o, 'mode'),
      host = _text(o, 'host_type'),
      reference = _optional(o, 'host_ref_id'),
      video = _text(o, 'video_session'),
      notes = _optional(o, 'owner_notes'),
      reason = _optional(o, 'cancel_reason'),
      occupied = o['occupied'] == true,
      consent = o['occupant_consent_recorded'] == true,
      issued = o['access_code_issued'] == true,
      start = _localMoment(o, 'starts_at') ?? (throw Problem.contract),
      end = _localMoment(o, 'ends_at') ?? (throw Problem.contract),
      proposed = _localMoment(o, 'proposed_starts_at'),
      until = _localMoment(o, 'proposed_ends_at'),
      super(o) {
    final history = o['attendance'], targets = o['allowed_next_statuses'];
    if (!visitTypes.contains(mode) ||
        !hosts.contains(host) ||
        history is! List ||
        targets is! List ||
        !OwnerTool.viewings.statuses.contains(status) ||
        !targets.every(OwnerTool.viewings.statuses.contains) ||
        !end.isAfter(start) ||
        [
          'occupied',
          'occupant_consent_recorded',
          'access_code_issued',
        ].any((k) => o[k] is! bool)) {
      throw Problem.contract;
    }
    attendance = history.map(_object).map(VisitAttendance.new).toList();
    moves = targets.cast<String>();
  }
  static const hosts = ['OWNER', 'REPRESENTATIVE', 'MANAGER'];
  final String listing,
      customer,
      name,
      mode,
      host,
      reference,
      video,
      notes,
      reason;
  final int version;
  final bool occupied, consent, issued;
  final DateTime start, end;
  final DateTime? proposed, until;
  late final List<VisitAttendance> attendance;
  late final List<String> moves;
  bool get active => ['REQUESTED', 'CONFIRMED', 'RESCHEDULED'].contains(status);
  @override
  String get title => name;
  bool allows(VisitAction a, Map<String, dynamic> input) {
    final keys = switch (a) {
      VisitAction.notes => {'owner_notes'},
      VisitAction.approve => <String>{},
      VisitAction.host => {'host_type', 'host_ref_id'},
      VisitAction.consent => {'consent_ref'},
      VisitAction.checkIn => {'access_code'},
      VisitAction.cancel => {'reason_code'},
      VisitAction.outcome => {'outcome', 'feedback', 'rating', 'safety_flag'},
      VisitAction.reschedule => {'starts_at', 'ends_at'},
    };
    if (!input.keys.every(keys.contains)) return false;
    bool bounded(String key, int max) =>
        input[key] is String &&
        (input[key] as String).trim().isNotEmpty &&
        (input[key] as String).length <= max;
    return switch (a) {
      VisitAction.notes =>
        input['owner_notes'] is String &&
            (input['owner_notes'] as String).length <= 2000,
      VisitAction.approve =>
        status == 'REQUESTED' &&
            moves.contains('CONFIRMED') &&
            start.isAfter(DateTime.now()),
      VisitAction.host =>
        active &&
            hosts.contains(input['host_type']) &&
            (input['host_type'] == 'OWNER'
                ? input['host_ref_id'] == null
                : uuidV7.hasMatch(input['host_ref_id']?.toString() ?? '')),
      VisitAction.consent =>
        active && occupied && !consent && bounded('consent_ref', 128),
      VisitAction.checkIn =>
        moves.contains('CHECKED_IN') &&
            (issued
                ? RegExp(
                    r'^[0-9]{6}$',
                  ).hasMatch(input['access_code']?.toString() ?? '')
                : input.isEmpty),
      VisitAction.cancel =>
        moves.contains('CANCELLED') &&
            visitReasons.contains(input['reason_code']),
      VisitAction.outcome =>
        moves.contains(input['outcome']) &&
            (input['outcome'] == 'COMPLETED' ||
                input['outcome'] == 'NO_SHOW' &&
                    !start.isAfter(DateTime.now())) &&
            (input['rating'] == null ||
                [1, 2, 3, 4, 5].contains(input['rating'])) &&
            (input['feedback'] == null || bounded('feedback', 2000)) &&
            input['safety_flag'] is bool,
      VisitAction.reschedule =>
        moves.contains('RESCHEDULED') && validWindow(input),
    };
  }

  static bool validWindow(Map<String, dynamic> input) {
    final a = DateTime.tryParse(input['starts_at']?.toString() ?? ''),
        b = DateTime.tryParse(input['ends_at']?.toString() ?? '');
    return a != null &&
        b != null &&
        a.isAfter(DateTime.now()) &&
        b.isAfter(a) &&
        b.difference(a) <= const Duration(hours: 4);
  }
}

extension VisitGateway on Gateway {
  Future<Viewing> updateVisit(
    Session s,
    Viewing row,
    VisitAction action,
    Map<String, dynamic> input,
    String intent,
  ) async {
    if (!row.allows(action, input)) throw Problem.invalid;
    final path = '/api/v1/owner/viewings/${row.id}';
    final edit = action == VisitAction.notes;
    final result = Viewing(
      await _request(
        edit ? path : '$path/${action.path}',
        method: edit ? 'PATCH' : 'POST',
        bearer: await _ownerBearer(s),
        key: edit ? null : intent,
        version: edit ? row.version : null,
        body: input,
      ),
    );
    if (row.id != result.id ||
        row.listing != result.listing ||
        row.customer != result.customer ||
        row.propertyId != result.propertyId) {
      throw Problem.contract;
    }
    return result;
  }
}
