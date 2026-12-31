part of 'gateway.dart';

const disputeTargets = [
  "property",
  "account",
  "ownership_record",
  "listing",
  "manager_assignment",
  "tenancy",
  "rent_obligation",
  "deposit_obligation",
  "agreement",
  "sale_transaction",
  "shortlet_booking",
  "damage_claim",
  "maintenance_request",
  "professional_appointment",
  "payout_account",
];
const disputeCategories = [
  "UNAUTHORIZED_MANAGER",
  "FORGED_DOCUMENT",
  "FALSE_OWNERSHIP",
  "DUPLICATE_PROPERTY",
  "PAYMENT_DIVERSION",
  "ABUSE",
  "PRIVACY",
  "SERVICE_QUALITY",
  "BILLING",
  "SAFETY",
  "OTHER",
];
const activeCases = ["OPEN", "UNDER_REVIEW", "AWAITING_INFORMATION"];
const caseStates = [...activeCases, "RESOLVED", "REJECTED", "WITHDRAWN"];

class OwnerDispute {
  OwnerDispute(this.raw)
    : id = _id(raw, 'id'),
      status = _text(raw, 'status'),
      target = _id(raw, 'target_id'),
      version = _revision(raw, 'version'),
      evidence = _leaseList(raw['evidence']) {
    if (!disputeTargets.contains(raw['target_type']) ||
        !disputeCategories.contains(raw['category']) ||
        !caseStates.contains(status) ||
        raw['urgent'] is! bool) {
      throw Problem.contract;
    }
    _text(raw, 'summary');
    DateTime.parse(_text(raw, 'created_at'));
    if (raw['property_id'] != null) {
      _id(raw, 'property_id');
    }
    if (raw['resolved_at'] != null) {
      DateTime.parse(_text(raw, 'resolved_at'));
    }
    for (final field in [
      'desired_outcome',
      'information_request',
      'resolution_code',
      'resolution_note',
      'admin_case_ref',
    ]) {
      if (raw[field] != null && raw[field] is! String) {
        throw Problem.contract;
      }
    }
    for (final v in evidence) {
      if (v['media_id'] != null) {
        _id(v, 'media_id');
      }
      if (v['note'] != null) {
        _text(v, 'note');
      }
      _text(v, 'submitted_by');
      DateTime.parse(_text(v, 'created_at'));
    }
  }
  final InboxRow raw;
  final String id, status, target;
  final int version;
  final List<InboxRow> evidence;
}

const _disputeRoot = '/api/v1/owner/disputes';
void _validateDisputeFiles(List<String> media) {
  if (media.length > 20 ||
      media.toSet().length != media.length ||
      media.any((v) => !uuidV7.hasMatch(v))) {
    throw Problem.invalid;
  }
}

extension DisputeApi on Gateway {
  Future<List<OwnerDispute>> disputes(
    Session s,
    Workspace w, {
    String? status,
  }) async {
    if (status != null && !caseStates.contains(status)) {
      throw Problem.invalid;
    }
    final r = await _request(
      _disputeRoot,
      filters: status == null ? null : {'status': status},
      method: 'GET',
      bearer: await _titleToken(s, w),
      paginated: true,
    );
    if (_object(r['page'])['has_more'] != false) {
      throw Problem.contract;
    }
    final rows = _leaseList(r['data']).map(OwnerDispute.new).toList();
    if (status != null && rows.any((v) => v.status != status)) {
      throw Problem.contract;
    }
    return rows;
  }

  Future<OwnerDispute> dispute(Session s, Workspace w, String id) async {
    if (!uuidV7.hasMatch(id)) {
      throw Problem.invalid;
    }
    final item = OwnerDispute(
      await _request(
        '$_disputeRoot/$id',
        method: 'GET',
        bearer: await _titleToken(s, w),
      ),
    );
    if (item.id != id) {
      throw Problem.contract;
    }
    return item;
  }

  Future<OwnerDispute> openDispute(
    Session s,
    Workspace w,
    String key, {
    required String type,
    String? target,
    required String category,
    required String summary,
    String outcome = '',
    List<String> files = const [],
  }) async {
    if (!disputeTargets.contains(type) ||
        !disputeCategories.contains(category) ||
        summary.trim().isEmpty ||
        summary.length > 4000 ||
        outcome.length > 1000 ||
        (type == 'account' ? target != null : !uuidV7.hasMatch(target ?? ''))) {
      throw Problem.invalid;
    }
    _validateDisputeFiles(files);
    final token = await _titleToken(s, w);
    final related = type == 'account'
        ? _id(
            await _request(
              '/api/v1/owner/profile',
              method: 'GET',
              bearer: token,
            ),
            'account_id',
          )
        : target;
    final result = OwnerDispute(
      await _request(
        _disputeRoot,
        key: key,
        bearer: token,
        body: {
          'target_type': type,
          'target_id': related,
          'category': category,
          'summary': summary.trim(),
          if (outcome.trim().isNotEmpty) 'desired_outcome': outcome.trim(),
          'evidence_media_ids': files,
        },
      ),
    );
    if (result.target != related ||
        result.status != 'OPEN' ||
        result.raw['target_type'] != type ||
        result.raw['category'] != category) {
      throw Problem.contract;
    }
    return result;
  }

  Future<OwnerDispute> updateDispute(
    Session s,
    Workspace w,
    OwnerDispute before,
    String key, {
    bool withdraw = false,
    String note = '',
    List<String> files = const [],
  }) async {
    if (note.length > 2000 ||
        withdraw != (note.trim().isEmpty && files.isEmpty)) {
      throw Problem.invalid;
    }
    _validateDisputeFiles(files);
    final fresh = await dispute(s, w, before.id);
    if (!activeCases.contains(fresh.status) ||
        fresh.target != before.target ||
        fresh.version != before.version) {
      throw Problem.conflict;
    }
    final status = withdraw
        ? 'WITHDRAWN'
        : fresh.status == 'AWAITING_INFORMATION'
        ? 'UNDER_REVIEW'
        : fresh.status;
    final result = OwnerDispute(
      await _request(
        '$_disputeRoot/${before.id}/updates',
        key: key,
        bearer: await _titleToken(s, w),
        body: withdraw
            ? {'action': 'WITHDRAW'}
            : {
                'action': 'ADD_INFORMATION',
                if (note.trim().isNotEmpty) 'note': note.trim(),
                'evidence_media_ids': files,
              },
      ),
    );
    if (result.id != before.id ||
        result.target != before.target ||
        result.version <= before.version ||
        result.status != status) {
      throw Problem.contract;
    }
    return result;
  }
}
