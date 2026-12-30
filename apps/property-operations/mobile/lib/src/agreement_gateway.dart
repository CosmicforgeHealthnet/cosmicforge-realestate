part of 'gateway.dart';

enum AgreementAction {
  create(''),
  edit(''),
  parties('invite-signers'),
  review('submit-review'),
  reopen('reopen'),
  sign('send-for-signature'),
  proof('signatures'),
  activate('activate'),
  cancel('cancel');

  const AgreementAction(this.path);
  final String path;
}

const leaseKinds = ['RESIDENTIAL_LEASE', 'COMMERCIAL_LEASE', 'LAND_LEASE'];
const leaseFrequencies = [
  'MONTHLY',
  'QUARTERLY',
  'BIANNUAL',
  'ANNUAL',
  'ONE_TIME',
];
const leaseRoles = [
  'OWNER',
  'CO_OWNER',
  'REPRESENTATIVE',
  'TENANT',
  'CO_TENANT',
  'GUARANTOR',
  'WITNESS',
];
const leaseParties = ['individual-owner', 'marketplace', 'external'];

List<Map<String, dynamic>> _leaseList(dynamic data) {
  if (data is! List) throw Problem.contract;
  return data.map(_object).toList();
}

class AgreementVersion {
  AgreementVersion(Map<String, dynamic> o)
    : number = _revision(o, 'version_no'),
      note = _optional(o, 'change_note'),
      template = o['template_id'] == null ? null : _id(o, 'template_id'),
      document = o['document_media_id'] == null
          ? null
          : _id(o, 'document_media_id'),
      terms = _object(o['terms']) {
    _day(terms, 'start_date');
    _currency(terms);
    for (final field in ['term_months', 'due_day', 'rent_minor']) {
      _revision(terms, field);
    }
    if (!leaseFrequencies.contains(terms['frequency']) ||
        !['PLATFORM', 'OFF_PLATFORM'].contains(terms['rent_collection']) ||
        ![
          'PLATFORM',
          'OFF_PLATFORM',
          'NONE',
        ].contains(terms['deposit_handling'])) {
      throw Problem.contract;
    }
    for (final name in ['clauses', 'house_rules', 'special_conditions']) {
      if (terms[name] != null) _rentalStrings(terms, name);
    }
    if (terms['commercial'] != null) _object(terms['commercial']);
  }
  final String? template, document;
  final String note;
  final int number;
  final Map<String, dynamic> terms;
}

class LeaseAgreement extends OperationRecord {
  LeaseAgreement(Map<String, dynamic> o)
    : kind = _text(o, 'agreement_kind'),
      version = _revision(o, 'version'),
      offer = _optional(o, 'offer_id'),
      tenancy = _optional(o, 'tenancy_id'),
      method = _optional(o, 'signing_method'),
      reason = _optional(o, 'cancel_reason'),
      revision = o['current_version'] == null
          ? null
          : AgreementVersion(_object(o['current_version'])),
      people = _leaseList(o['participants']),
      super(o) {
    if (!OwnerTool.agreements.statuses.contains(status) ||
        ![...leaseKinds, 'RENEWAL_ADDENDUM'].contains(kind)) {
      throw Problem.contract;
    }
    for (final p in people) {
      _id(p, 'id');
      _text(p, 'display_name');
      if (!leaseRoles.contains(p['role']) ||
          !leaseParties.contains(p['party_domain']) ||
          p['sign_required'] is! bool) {
        throw Problem.contract;
      }
    }
    for (final s in _leaseList(o['signatures'])) {
      final id = _id(s, 'participant_id');
      if (!people.any((p) => p['id'] == id) || signatures.containsKey(id)) {
        throw Problem.contract;
      }
      signatures[id] = _text(s, 'status');
    }
  }
  final String kind, method, tenancy, offer, reason;
  final int version;
  final AgreementVersion? revision;
  final List<Map<String, dynamic>> people;
  final signatures = <String, String>{};
  @override
  String get title =>
      people
          .where((p) => p['role'] == 'TENANT')
          .map((p) => p['display_name'].toString())
          .firstOrNull ??
      kind.replaceAll('_', ' ');
  bool permits(AgreementAction a) => switch (a) {
    AgreementAction.create => false,
    AgreementAction.edit => status == 'DRAFT',
    AgreementAction.parties => status == 'DRAFT',
    AgreementAction.review =>
      status == 'DRAFT' &&
          revision?.document != null &&
          revision?.template != null,
    AgreementAction.reopen || AgreementAction.sign => status == 'REVIEW',
    AgreementAction.proof => status == 'SIGNING' && method == 'OFFLINE',
    AgreementAction.activate => status == 'FULLY_SIGNED',
    AgreementAction.cancel => !['CANCELLED', 'EFFECTIVE'].contains(status),
  };
}

extension AgreementsGateway on Gateway {
  Future<List<Map<String, dynamic>>> agreementTemplates(
    Session s,
    String country,
    String kind,
  ) async {
    if (!RegExp(r'^[A-Z]{2}$').hasMatch(country) ||
        ![...leaseKinds, 'RENEWAL_ADDENDUM'].contains(kind)) {
      throw Problem.invalid;
    }
    final result = await _request(
      '/api/v1/owner/agreement-templates',
      method: 'GET',
      bearer: await _ownerBearer(s),
      paginated: true,
      filters: {'country': country, 'agreement_kind': kind},
    );
    final rows = _leaseList(result['data']);
    for (final r in rows) {
      if (r['country'] != country ||
          r['agreement_kind'] != kind ||
          r['status'] != 'ACTIVE') {
        throw Problem.contract;
      }
      _id(r, 'id');
      _text(r, 'title');
      _revision(r, 'version_no');
      for (final c in _leaseList(r['clauses'] ?? [])) {
        _text(c, 'code');
        _text(c, 'title');
        if (c['required'] is! bool) throw Problem.contract;
      }
    }
    return rows;
  }

  Future<List<AgreementVersion>> agreementHistory(
    Session s,
    LeaseAgreement a,
  ) async {
    final result = await _request(
      '/api/v1/owner/agreements/${a.id}/versions',
      method: 'GET',
      bearer: await _ownerBearer(s),
      paginated: true,
    );
    return _leaseList(result['data']).map(AgreementVersion.new).toList();
  }

  Future<LeaseAgreement> changeAgreement(
    Session s,
    LeaseAgreement? old,
    AgreementAction action,
    Map<String, dynamic> body,
    String intent,
  ) async {
    final edit = action == AgreementAction.edit;
    if (old == null
        ? action != AgreementAction.create ||
              !uuidV7.hasMatch(body['property_id']?.toString() ?? '')
        : !old.permits(action)) {
      throw Problem.invalid;
    }
    if (action == AgreementAction.proof &&
        (!uuidV7.hasMatch(body['evidence_media_id']?.toString() ?? '') ||
            ![
              'PENDING',
              'AWAITING_CONFIRMATION',
            ].contains(old!.signatures[body['participant_id']]))) {
      throw Problem.invalid;
    }
    final route = old == null
        ? ''
        : '/${old.id}${edit ? '' : '/${action.path}'}';
    final reply = LeaseAgreement(
      await _request(
        '/api/v1/owner/agreements$route',
        method: edit ? 'PATCH' : 'POST',
        bearer: await _ownerBearer(s),
        body: body,
        version: edit ? old!.version : null,
        key: edit ? null : intent,
      ),
    );
    if (reply.propertyId != (old?.propertyId ?? body['property_id']) ||
        reply.kind != (old?.kind ?? body['agreement_kind']) ||
        old != null && (reply.id != old.id || reply.offer != old.offer)) {
      throw Problem.contract;
    }
    return reply;
  }
}
