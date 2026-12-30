part of 'gateway.dart';

enum ReviewCommand {
  review('review'),
  evidence('request-info'),
  screening('screening'),
  decision('decision');

  const ReviewCommand(this.path);
  final String path;
}

enum OfferCommand { draft, edit, send, withdraw, check }

class RentalOffer {
  RentalOffer(Map<String, dynamic> o, RentalApplication parent)
    : id = _id(o, 'id'),
      version = _revision(o, 'version'),
      status = _text(o, 'status'),
      start = _text(o, 'start_date'),
      months = _revision(o, 'term_months'),
      expires = _localMoment(o, 'expires_at') ?? (throw Problem.contract),
      cost = ListingEstimate(o, parent.listing),
      conditions = _rentalStrings(o, 'conditions') {
    if (_id(o, 'customer_ref_id') != parent.customer ||
        _id(o, 'application_id') != parent.id ||
        ![
          'DRAFT',
          'SENT',
          'WITHDRAWN',
          'ACCEPTED',
          'DECLINED',
          'EXPIRED',
        ].contains(status) ||
        DateTime.tryParse(start) == null ||
        months > 600) {
      throw Problem.contract;
    }
  }
  final String id, status, start;
  final int months, version;
  final ListingEstimate cost;
  final DateTime expires;
  final List<String> conditions;
}

List<String> _rentalStrings(Map<String, dynamic> o, String key) {
  final values = o[key] ?? [];
  if (values is! List || values.any((x) => x is! String)) {
    throw Problem.contract;
  }
  return values.cast<String>();
}

class Applicant {
  Applicant(Map<String, dynamic> o)
    : id = _id(o, 'id'),
      role = _text(o, 'role'),
      name = _text(o, 'display_name'),
      employment = _optional(o, 'employment_status'),
      relationship = _optional(o, 'relationship'),
      linked = o['identity_verification_linked'] == true,
      income = o['declared_monthly_income_minor'] == null
          ? null
          : _integer(o, 'declared_monthly_income_minor'),
      currency = _optional(o, 'income_currency') {
    if (income != null && !RegExp(r'^[A-Z]{3}$').hasMatch(currency)) {
      throw Problem.contract;
    }
  }
  final String id, name, role, employment, relationship, currency;
  final int? income;
  final bool linked;
}

class ApplicantGrant {
  ApplicantGrant(Map<String, dynamic> o)
    : id = _id(o, 'id'),
      type = _text(o, 'evidence_type'),
      status = _text(o, 'status'),
      note = _optional(o, 'request_note'),
      participant = _optional(o, 'participant_id'),
      expires = _localMoment(o, 'expires_at'),
      due = _localMoment(o, 'due_at'),
      accessCount = _integer(o, 'access_count');
  final String id, type, status, note, participant;
  final int accessCount;
  final DateTime? expires, due;
  bool get available =>
      status == 'GRANTED' &&
      (expires == null || expires!.isAfter(DateTime.now()));
}

class RentalApplication extends OperationRecord {
  RentalApplication(Map<String, dynamic> o)
    : listing = _id(o, 'listing_id'),
      customer = _id(o, 'customer_ref_id'),
      version = _revision(o, 'version'),
      created = _localMoment(o, 'created_at') ?? (throw Problem.contract),
      expires = _localMoment(o, 'expires_at'),
      desired = _optional(o, 'desired_move_in'),
      months = o['term_months'] == null ? null : _revision(o, 'term_months'),
      occupants = o['occupants'] == null ? null : _revision(o, 'occupants'),
      pets = o['has_pets'] as bool?,
      moves = _rentalStrings(o, 'allowed_next_statuses'),
      super(o) {
    List<Map<String, dynamic>> rows(Map<String, dynamic> m, String key) {
      final list = m[key];
      if (list is! List) throw Problem.contract;
      return list.map(_object).toList();
    }

    if (!OwnerTool.applications.statuses.contains(status) ||
        !moves.every(OwnerTool.applications.statuses.contains)) {
      throw Problem.contract;
    }
    applicants = rows(o, 'participants').map(Applicant.new).toList();
    grants = rows(o, 'evidence').map(ApplicantGrant.new).toList();
    offers = rows(o, 'offers').map((raw) => RentalOffer(raw, this)).toList();
    final policy = o['screening_policy'];
    if (policy != null) {
      policyVersion = _revision(_object(policy), 'version_no');
      for (final c in rows(_object(policy), 'criteria')) {
        final type = _text(c, 'type');
        final value = c['int_value'];
        criteria[type] = value is int
            ? (type == 'MIN_INCOME_MULTIPLE'
                  ? '${value / 10000}× monthly rent'
                  : '$value')
            : c['bool_value'] == null
            ? ''
            : c['bool_value'] == true
            ? 'Yes'
            : 'No';
      }
    }
    findings = rows(o, 'screening_results')
        .map(
          (r) => (
            criterion: _text(r, 'criterion'),
            outcome: _text(r, 'outcome'),
            source: _text(r, 'source'),
            note: _optional(r, 'note'),
            at: _localMoment(r, 'recorded_at') ?? (throw Problem.contract),
          ),
        )
        .toList();
    history = rows(o, 'decisions')
        .map(
          (r) => (
            decision: _text(r, 'decision'),
            conditions: _rentalStrings(r, 'conditions'),
            reasons: _rentalStrings(r, 'reason_codes'),
            note: _optional(r, 'note'),
            policy: _text(r, 'policy_version'),
            human: r['human_review'] == true,
            at: _localMoment(r, 'decided_at') ?? (throw Problem.contract),
          ),
        )
        .toList();
  }
  final String listing, customer, desired;
  final int version;
  final int? months, occupants;
  final bool? pets;
  final DateTime created;
  final DateTime? expires;
  final List<String> moves;
  late final List<Applicant> applicants;
  late final List<ApplicantGrant> grants;
  late final List<RentalOffer> offers;
  int? policyVersion;
  final criteria = <String, String>{};
  late final List<
    ({
      String criterion,
      String outcome,
      String source,
      String note,
      DateTime at,
    })
  >
  findings;
  late final List<
    ({
      String decision,
      List<String> conditions,
      List<String> reasons,
      String note,
      String policy,
      bool human,
      DateTime at,
    })
  >
  history;
  @override
  String get title =>
      applicants.where((p) => p.role == 'PRIMARY').firstOrNull?.name ??
      applicants.firstOrNull?.name ??
      'Applicant';
  List<String> get choices => [
    'APPROVED',
    'CONDITIONAL',
    'DECLINED',
    'WAITLISTED',
  ].where(moves.contains).toList();
  bool get mayDraft =>
      ['APPROVED', 'CONDITIONAL'].contains(status) &&
      !offers.any((o) => ['DRAFT', 'SENT', 'ACCEPTED'].contains(o.status));
  static const documents = [
    'PROOF_OF_INCOME',
    'EMPLOYMENT_LETTER',
    'BANK_STATEMENT',
    'ID_DOCUMENT',
    'REFERENCE_LETTER',
    'GUARANTOR_FORM',
    'PREVIOUS_LANDLORD_REFERENCE',
    'OTHER_ALTERNATIVE_EVIDENCE',
  ];
  static const reasons = [
    'INCOME_BELOW_POLICY',
    'INCOMPLETE_APPLICATION',
    'REFERENCES_UNSATISFACTORY',
    'OCCUPANCY_LIMIT',
    'MOVE_IN_DATE_MISMATCH',
    'PROPERTY_NO_LONGER_AVAILABLE',
    'OTHER_LAWFUL_REASON',
  ];
  bool allows(ReviewCommand action, Map<String, dynamic> input) {
    final codes = input['reason_codes'];
    final decision = input['decision'];
    final conditions = input['conditions'];
    final it = input['items'];
    final tests = input['results'];
    return switch (action) {
      ReviewCommand.review =>
        input.isEmpty &&
            (moves.contains('UNDER_REVIEW') || moves.contains('HUMAN_REVIEW')),
      ReviewCommand.evidence =>
        moves.contains('INFO_REQUESTED') &&
            it is List &&
            it.isNotEmpty &&
            it.length <= 10 &&
            it.every(
              (i) =>
                  i is Map &&
                  documents.contains(i['evidence_type']) &&
                  (i['participant_id'] == null ||
                      applicants.any((a) => a.id == i['participant_id'])) &&
                  i['due_in_days'] is int &&
                  i['due_in_days'] >= 1 &&
                  i['due_in_days'] <= 30,
            ),
      ReviewCommand.screening =>
        choices.isNotEmpty &&
            tests is List &&
            tests.isNotEmpty &&
            tests.length <= 10 &&
            tests.every(
              (i) =>
                  i is Map &&
                  criteria.containsKey(i['criterion']) &&
                  [
                    'MET',
                    'NOT_MET',
                    'WAIVED',
                    'UNKNOWN',
                  ].contains(i['outcome']) &&
                  [
                    'APPLICANT_DECLARED',
                    'EVIDENCE_REVIEWED',
                    'OWNER_ASSESSED',
                  ].contains(i['source']),
            ),
      ReviewCommand.decision =>
        choices.contains(decision) &&
            (decision != 'CONDITIONAL' ||
                conditions is List &&
                    conditions.isNotEmpty &&
                    conditions.length <= 10 &&
                    conditions.every(
                      (v) =>
                          v is String && v.trim().isNotEmpty && v.length <= 500,
                    )) &&
            (decision != 'DECLINED' ||
                codes is List &&
                    codes.isNotEmpty &&
                    codes.length <= 5 &&
                    codes.every(reasons.contains) &&
                    (!codes.contains('OTHER_LAWFUL_REASON') ||
                        (input['note']?.toString().trim().length ?? 0) >= 10)),
    };
  }
}

extension RentalGateway on Gateway {
  Future<RentalApplication> reviewRental(
    Session session,
    RentalApplication row,
    ReviewCommand action,
    Map<String, dynamic> input,
    String intent,
  ) async {
    if (!row.allows(action, input)) throw Problem.invalid;
    final result = RentalApplication(
      await _request(
        '/api/v1/owner/applications/${row.id}/${action.path}',
        body: input,
        key: intent,
        bearer: await _ownerBearer(session),
      ),
    );
    if (row.id != result.id ||
        row.propertyId != result.propertyId ||
        row.listing != result.listing ||
        row.customer != result.customer) {
      throw Problem.contract;
    }
    return result;
  }

  Future<RentalOffer> rentalOffer(
    Session session,
    RentalApplication row,
    OfferCommand action,
    RentalOffer? offer,
    Map<String, dynamic> input,
    String intent,
  ) async {
    final creating = action == OfferCommand.draft,
        reading = action == OfferCommand.check,
        editing = action == OfferCommand.edit;
    if (creating
        ? offer != null || !row.mayDraft
        : offer == null || !row.offers.contains(offer)) {
      throw Problem.invalid;
    }
    if (editing || action == OfferCommand.send) {
      if (offer?.status != 'DRAFT') throw Problem.invalid;
    }
    if (action == OfferCommand.withdraw &&
        (!['DRAFT', 'SENT'].contains(offer?.status) ||
            !RegExp(
              r'^[A-Z][A-Z0-9_]{1,63}$',
            ).hasMatch(input['reason_code']?.toString() ?? ''))) {
      throw Problem.invalid;
    }
    if (creating || editing) {
      final months = input['term_months'], expires = input['expires_in_days'];
      if (months is! int ||
          months < 1 ||
          months > 600 ||
          expires != null && (expires is! int || expires < 1 || expires > 30) ||
          DateTime.tryParse(input['start_date']?.toString() ?? '') == null) {
        throw Problem.invalid;
      }
    }
    final path = creating
        ? '/api/v1/owner/applications/${row.id}/offer'
        : '/api/v1/owner/offers/${offer!.id}';
    final suffix =
        action == OfferCommand.send || action == OfferCommand.withdraw
        ? '/${action.name}'
        : '';
    final reply = RentalOffer(
      await _request(
        '$path$suffix',
        method: reading
            ? 'GET'
            : editing
            ? 'PATCH'
            : 'POST',
        version: editing ? offer!.version : null,
        body: reading ? null : input,
        key: reading || editing ? null : intent,
        bearer: await _ownerBearer(session),
      ),
      row,
    );
    if (offer != null && offer.id != reply.id) throw Problem.contract;
    return reply;
  }

  Future<ProofFile> applicantDocument(
    Session session,
    RentalApplication row,
    ApplicantGrant grant,
    CancelToken token,
  ) async {
    if (!row.grants.contains(grant) || !grant.available) throw Problem.invalid;
    final access = await _request(
      '/api/v1/owner/applications/${row.id}/evidence/${grant.id}/download-url',
      body: {},
      bearer: await _ownerBearer(session),
    );
    if (_id(access, 'grant_id') != grant.id ||
        _localMoment(access, 'expires_at')?.isAfter(DateTime.now()) != true) {
      throw Problem.contract;
    }
    final bytes = await _privateDownload(
      _text(access, 'url'),
      token,
      ProofFile.maxBytes,
    );
    final suffix = switch (bytes.first) {
      37 => 'pdf',
      255 => 'jpg',
      137 => 'png',
      _ => throw Problem.invalid,
    };
    return ProofFile('Ownesto-evidence.$suffix', bytes);
  }
}
