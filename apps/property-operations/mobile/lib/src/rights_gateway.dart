part of 'gateway.dart';

const authorityRoles = [
  'CO_OWNER',
  'AUTHORIZED_REPRESENTATIVE',
  'ESTATE_EXECUTOR',
  'BENEFICIAL_OWNER',
];
const consentActions = [
  'LISTING_PUBLISH',
  'SALE',
  'MANAGER_ASSIGNMENT',
  'OWNERSHIP_TRANSFER',
  'PRICE_CHANGE',
  'LEASE',
];
const consentTargets = [
  'property',
  'listing',
  'sale_transaction',
  'manager_assignment',
  'agreement',
  'price_schedule',
];

enum RightsTask { add, remove, accept, decline, ask, approve, reject }

const _ownerRoot = '/api/v1/owner';

InboxRow _partyRecord(InboxRow r, {bool invitation = false}) {
  _id(r, invitation ? 'party_id' : 'id');
  if (![
        ...authorityRoles,
        if (!invitation) 'OWNER',
      ].contains(r['party_role']) ||
      r['capabilities'] is! List ||
      !(r['capabilities'] as List).every((v) => v is String)) {
    throw Problem.contract;
  }
  if (invitation) {
    _id(r, 'property_id');
    _text(r, 'property_title');
  } else {
    _text(r, 'status');
    _text(r, 'display_name');
    if (r['linked'] is! bool) throw Problem.contract;
  }
  if (r['share_bps'] != null &&
      (_integer(r, 'share_bps') < 0 || _integer(r, 'share_bps') > 10000)) {
    throw Problem.contract;
  }
  if (r['valid_until'] != null) DateTime.parse(_text(r, 'valid_until'));
  return r;
}

InboxRow _consentRecord(InboxRow r) {
  for (final k in ['property_id', 'party_id', 'id', 'target_id']) {
    _id(r, k);
  }
  for (final k in ['action_type', 'target_type', 'decision']) {
    _text(r, k);
  }
  DateTime.parse(_text(r, 'expires_at'));
  return r;
}

extension PartyActions on Gateway {
  Future<List<InboxRow>> _rightsList(String token, String suffix) async {
    final raw = await _request(
      '$_ownerRoot/$suffix',
      method: 'GET',
      bearer: token,
      paginated: true,
    );
    if (_object(raw['page'])['has_more'] != false) throw Problem.contract;
    return _leaseList(raw['data']);
  }

  Future<List<InboxRow>> roleInvitations(Session s, Workspace w) async =>
      (await _rightsList(
        await _titleToken(s, w),
        'co-owner-invitations',
      )).map((r) => _partyRecord(r, invitation: true)).toList();
  Future<List<InboxRow>> consentsFor(
    Session s,
    Workspace w, {
    String? property,
  }) async {
    if (property != null && !uuidV7.hasMatch(property)) throw Problem.invalid;
    final rows = (await _rightsList(
      await _titleToken(s, w),
      property == null ? 'consents' : 'properties/$property/consents',
    )).map(_consentRecord).toList();
    if (property != null && rows.any((r) => r['property_id'] != property)) {
      throw Problem.contract;
    }
    return rows;
  }

  Future<({List<InboxRow> parties, String status})> partiesFor(
    Session s,
    Workspace w,
    String property,
  ) async {
    if (!uuidV7.hasMatch(property)) throw Problem.invalid;
    final raw = await _request(
      '$_ownerRoot/properties/$property/ownership',
      method: 'GET',
      bearer: await _titleToken(s, w),
    );
    if (_id(raw, 'property_id') != property) throw Problem.contract;
    return (
      parties: _leaseList(raw['parties']).map((v) => _partyRecord(v)).toList(),
      status: _text(_object(raw['primary']), 'status'),
    );
  }

  Future<String> updateRights(
    Session s,
    Workspace w,
    String property,
    RightsTask action,
    InboxRow data,
    String key, {
    InboxRow? row,
    String? status,
  }) async {
    if (!uuidV7.hasMatch(property)) throw Problem.invalid;
    final base = '$_ownerRoot/properties/$property';
    var url = '$base/co-owners', method = 'POST';
    switch (action) {
      case RightsTask.add:
        final role = _text(data, 'party_role');
        final allowed = {
          'AUTHORIZED_REPRESENTATIVE',
          'ESTATE_EXECUTOR',
        }.contains(role);
        final selected = data['capabilities'];
        if (!authorityRoles.contains(role) ||
            selected is! List ||
            selected.any((v) => !delegable.contains(v)) ||
            selected.toSet().length != selected.length ||
            (allowed ? data['share_bps'] != null : selected.isNotEmpty) ||
            data['share_bps'] != null && _revision(data, 'share_bps') > 9999 ||
            role != 'BENEFICIAL_OWNER' && data['email'] == null ||
            role == 'AUTHORIZED_REPRESENTATIVE' &&
                data['valid_until'] == null ||
            data['valid_until'] != null &&
                !DateTime.parse(
                  _text(data, 'valid_until'),
                ).isAfter(DateTime.now())) {
          throw Problem.invalid;
        }
        if (data['evidence_media_id'] != null) _id(data, 'evidence_media_id');
        if ({
              'UNDER_VERIFICATION',
              'TRANSFER_PENDING',
              'TRANSFERRED',
              'REJECTED',
            }.contains(status) ||
            (await partiesFor(s, w, property)).status != status) {
          throw Problem.conflict;
        }
      case RightsTask.remove:
        if (row == null ||
            row['party_role'] == 'OWNER' ||
            !{'ACTIVE', 'INVITED'}.contains(row['status']) ||
            data.isNotEmpty) {
          throw Problem.denied;
        }
        if (!(await partiesFor(s, w, property)).parties.any(
          (p) =>
              p['id'] == row['id'] &&
              p['party_role'] == row['party_role'] &&
              p['status'] == row['status'],
        )) {
          throw Problem.conflict;
        }
        url += '/${_id(row, "id")}';
        method = 'DELETE';
      case RightsTask.accept:
      case RightsTask.decline:
        if (row == null ||
            data.isNotEmpty ||
            !(await roleInvitations(s, w)).any(
              (r) =>
                  r['party_id'] == row['party_id'] &&
                  r['property_id'] == property &&
                  r['party_role'] == row['party_role'] &&
                  (action == RightsTask.decline ||
                      r['valid_until'] == null ||
                      DateTime.parse(r['valid_until']).isAfter(DateTime.now())),
            )) {
          throw Problem.conflict;
        }
        url =
            '$_ownerRoot/co-owner-invitations/${_id(row, "party_id")}/${action.name}';
      case RightsTask.ask:
        if (!consentActions.contains(data['action_type']) ||
            !consentTargets.contains(data['target_type']) ||
            data['target_type'] == 'property' &&
                data['target_id'] != property) {
          throw Problem.invalid;
        }
        _id(data, 'target_id');
        url = '$base/consents';
      case RightsTask.approve:
      case RightsTask.reject:
        if (row == null ||
            data['decision'] !=
                (action == RightsTask.approve ? 'APPROVED' : 'REJECTED') ||
            !(await consentsFor(s, w)).any(
              (r) =>
                  r['id'] == row['id'] &&
                  r['target_id'] == row['target_id'] &&
                  r['property_id'] == property &&
                  r['decision'] == 'PENDING' &&
                  DateTime.parse(r['expires_at']).isAfter(DateTime.now()),
            )) {
          throw Problem.conflict;
        }
        url = '$_ownerRoot/consents/${_id(row, "id")}/decision';
    }
    final result = await _request(
      url,
      method: method,
      bearer: await _titleToken(s, w),
      body: method == 'DELETE' ? null : data,
      key: key,
    );
    if (action == RightsTask.ask) {
      if (result['satisfied'] is! bool ||
          result['target_id'] != data['target_id'] ||
          result['action_type'] != data['action_type'] ||
          _leaseList(result['consents'])
              .map(_consentRecord)
              .any(
                (c) =>
                    c['property_id'] != property ||
                    c['target_id'] != data['target_id'] ||
                    c['action_type'] != data['action_type'],
              )) {
        throw Problem.contract;
      }
      return '${_text(result, "threshold")} · ${result["satisfied"] ? "Consent requirement met" : "Awaiting consent"}';
    }
    if (action == RightsTask.approve || action == RightsTask.reject) {
      final r = _consentRecord(result);
      if (r['id'] != row!['id'] ||
          r['property_id'] != property ||
          r['decision'] != data['decision'] ||
          r['target_id'] != row['target_id']) {
        throw Problem.contract;
      }
      return 'Decision · ${r["decision"]}';
    }
    final p = _partyRecord(result);
    if (action == RightsTask.add) {
      if (p['status'] != (data['email'] == null ? 'ACTIVE' : 'INVITED') ||
          p['party_role'] != data['party_role'] ||
          p['share_bps'] != data['share_bps'] ||
          p['invite_email']?.toLowerCase() != data['email']?.toLowerCase() ||
          p['capabilities'].length != data['capabilities'].length ||
          !(data['capabilities'] as List).every(
            (c) => p['capabilities'].contains(c),
          )) {
        throw Problem.contract;
      }
    } else if (p['id'] != (row!['party_id'] ?? row['id']) ||
        p['party_role'] != row['party_role'] ||
        (action == RightsTask.accept
            ? p['status'] != 'ACTIVE' || p['linked'] != true
            : p['status'] != 'REVOKED')) {
      throw Problem.contract;
    }
    return '${p["display_name"]} · ${p["status"]}';
  }
}
