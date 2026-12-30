part of 'gateway.dart';

enum LeadAction { note, acknowledge, qualify, close }

const leadPriorities = ['LOW', 'NORMAL', 'HIGH'];
const lostReasons = [
  'BUDGET_MISMATCH',
  'DATES_MISMATCH',
  'OCCUPANCY_LIMIT',
  'PETS_NOT_ALLOWED',
  'UNRESPONSIVE',
  'NOT_INTERESTED',
  'LISTING_UNAVAILABLE',
  'DUPLICATE',
];

class Activity {
  Activity(Map<String, dynamic> o)
    : kind = _text(o, 'activity_type'),
      note = _optional(o, 'note'),
      at = _localMoment(o, 'occurred_at') ?? (throw Problem.contract);
  final String kind, note;
  final DateTime at;
}

class Inquiry extends OperationRecord {
  Inquiry(Map<String, dynamic> raw)
    : listing = _id(raw, 'listing_id'),
      customer = _id(raw, 'customer_ref_id'),
      version = _revision(raw, 'version'),
      channel = _text(raw, 'channel'),
      priority = _text(raw, 'priority'),
      name = _optional(raw, 'customer_display_name'),
      follow = _localMoment(raw, 'follow_up_at'),
      created = _localMoment(raw, 'created_at') ?? (throw Problem.contract),
      reason = _optional(raw, 'close_reason'),
      moveIn = _marketDate(raw, 'intended_move_in'),
      people = raw['occupants'] == null ? null : _integer(raw, 'occupants'),
      months = raw['term_months'] == null ? null : _integer(raw, 'term_months'),
      super(raw) {
    final targets = raw['allowed_next_statuses'],
        events = raw['activities'] ?? [],
        budget = raw['budget_within_range'],
        animals = raw['has_pets'];
    if (!leadPriorities.contains(priority) ||
        !OwnerTool.inquiries.statuses.contains(status) ||
        targets is! List ||
        !targets.every(OwnerTool.inquiries.statuses.contains) ||
        events is! List ||
        budget != null && budget is! bool ||
        animals != null && animals is! bool) {
      throw Problem.contract;
    }
    stages = targets.cast<String>();
    activities = events.map(_object).map(Activity.new).toList();
    within = budget as bool?;
    pets = animals as bool?;
  }
  final String listing, customer, channel, priority, name, reason;
  final int version;
  final int? people, months;
  late final bool? within, pets;
  final String? moveIn;
  final DateTime? follow;
  final DateTime created;
  late final List<String> stages;
  late final List<Activity> activities;
  @override
  String get title => name.isEmpty ? 'Customer' : name;
  bool allows(LeadAction action, Map<String, dynamic> input) =>
      switch (action) {
        LeadAction.note => leadPriorities.contains(input['priority']),
        LeadAction.acknowledge =>
          stages.contains('ACKNOWLEDGED') && input.isEmpty,
        LeadAction.qualify =>
          stages.contains('QUALIFIED') && input['outcome'] == 'QUALIFIED',
        LeadAction.close =>
          stages.contains(input['outcome']) &&
              (input['outcome'] == 'CLOSED_LOST'
                  ? lostReasons.contains(input['reason_code'])
                  : input['outcome'] == 'CLOSED_WON' &&
                        RegExp(
                          r'^[A-Z][A-Z0-9_]{1,63}$',
                        ).hasMatch(input['reason_code']?.toString() ?? '')),
      };
}

extension InquiriesGateway on Gateway {
  Future<Inquiry> updateInquiry(
    Session s,
    Inquiry lead,
    LeadAction action,
    Map<String, dynamic> fields,
    String intent,
  ) async {
    if (!lead.allows(action, fields)) throw Problem.invalid;
    final note = action == LeadAction.note;
    final path = '/api/v1/owner/inquiries/${lead.id}';
    final approvedKeys = switch (action) {
      LeadAction.note => {'priority', 'note', 'follow_up_at'},
      LeadAction.acknowledge => <String>{},
      LeadAction.qualify => {
        'outcome',
        'intended_move_in',
        'term_months',
        'occupants',
        'budget_within_range',
        'has_pets',
      },
      LeadAction.close => {'outcome', 'reason_code'},
    };
    if (!fields.keys.every(approvedKeys.contains)) throw Problem.invalid;
    final result = Inquiry(
      await _request(
        note ? path : '$path/${action.name}',
        bearer: await _ownerBearer(s),
        method: note ? 'PATCH' : 'POST',
        key: note ? null : intent,
        version: note ? lead.version : null,
        body: fields,
      ),
    );
    if (result.id != lead.id ||
        result.propertyId != lead.propertyId ||
        result.listing != lead.listing ||
        result.customer != lead.customer) {
      throw Problem.contract;
    }
    return result;
  }
}
