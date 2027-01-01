part of 'gateway.dart';

enum ManagerOperation {
  propose,
  withdraw,
  assign,
  edit,
  suspend,
  resume,
  revoke,
  approve,
  reject,
}

const _managementBase = '/api/v1/owner/manager-';
const _assignments = '${_managementBase}assignments';
const _proposals = '${_managementBase}proposals';
const _decisions = '${_managementBase}approval-requests';
const managerFees = ['NONE', 'FIXED_MONTHLY', 'PERCENT_OF_RENT', 'PER_TASK'];
const managerRules = ['OWNER_APPROVAL', 'NOTIFY_OWNER', 'ACT_WITHIN_LIMIT'];
const managerReports = ['WEEKLY', 'MONTHLY', 'QUARTERLY'];
const managerDomains = ['property-manager', 'business-operations'];
bool _managerCaps(Object? value, List<String> allowed) =>
    value is List &&
    value.isNotEmpty &&
    value.length <= 30 &&
    value.toSet().length == value.length &&
    value.every(allowed.contains);
bool _validLimit(Object? value) =>
    value is int && value >= 0 && value <= 9007199254740991;
InboxRow _managerRecord(InboxRow r, {bool proposal = false}) {
  for (final k in ['property_id', 'manager_ref_id', 'id']) {
    _id(r, k);
  }
  _text(r, 'status');
  _text(r, 'manager_display_name');
  final role = _text(r, 'role_type');
  if (!managerDomains.contains(r['manager_domain']) ||
      !managerRoles.containsKey(role)) {
    throw Problem.contract;
  }
  if (proposal) {
    if (!_managerCaps(r['capabilities'], managerRoles[role]!) ||
        !managerFees.contains(r['fee_type'])) {
      throw Problem.contract;
    }
    DateTime.parse(_text(r, 'expires_at'));
    if (r['fee_type'] == 'PERCENT_OF_RENT') {
      _integer(r, 'fee_bps');
    }
    if (['PER_TASK', 'FIXED_MONTHLY'].contains(r['fee_type'])) {
      _integer(r, 'fee_amount_minor');
      _text(r, 'fee_currency');
    }
  } else {
    _revision(r, 'version');
    for (final field in ['starts_at', 'ends_at']) {
      DateTime.parse(_text(r, field));
    }
    if (r['allowed_next_statuses'] is! List ||
        !managerReports.contains(r['report_schedule'])) {
      throw Problem.contract;
    }
    for (final p in [
      _object(r['permissions']),
      ..._leaseList(r['permission_history']),
    ]) {
      _revision(p, 'version_no');
      _text(p, 'currency');
      if (!_managerCaps(p['capabilities'], delegable) ||
          !_validLimit(p['spend_limit_minor']) ||
          !_validLimit(p['emergency_limit_minor']) ||
          p['period_limit_minor'] != null &&
              !_validLimit(p['period_limit_minor']) ||
          !managerRules.contains(p['emergency_rule'])) {
        throw Problem.contract;
      }
    }
  }
  return r;
}

InboxRow _managerDecision(InboxRow r, String property) {
  for (final k in ['assignment_id', 'manager_ref_id', 'id']) {
    _id(r, k);
  }
  for (final k in ['action', 'digest', 'summary', 'state']) {
    _text(r, k);
  }
  if (_id(r, 'property_id') != property ||
      r['amount_minor'] != null &&
          (!_validLimit(r['amount_minor']) || r['currency'] is! String)) {
    throw Problem.contract;
  }
  _revision(r, 'version');
  _object(r['payload']);
  DateTime.parse(_text(r, 'expires_at'));
  return r;
}

extension ManagementApi on Gateway {
  Future<({List<InboxRow> items, String? next})> managerPage(
    Session s,
    Workspace w, {
    String? assignment,
    String? cursor,
  }) async {
    if (assignment != null && !uuidV7.hasMatch(assignment)) {
      throw Problem.invalid;
    }
    final raw = await _request(
      assignment == null ? _assignments : '$_assignments/$assignment/activity',
      method: 'GET',
      bearer: await _titleToken(s, w),
      filters: {'cursor': ?cursor, 'limit': 20},
      paginated: true,
    );
    final page = _object(raw['page']), items = _leaseList(raw['data']);
    for (final r in items) {
      if (assignment == null) {
        _managerRecord(r);
      } else {
        _id(r, 'id');
        _text(r, 'activity_type');
        _text(r, 'summary');
        DateTime.parse(_text(r, 'occurred_at'));
      }
    }
    if (page['has_more'] is! bool) {
      throw Problem.contract;
    }
    return (
      items: items,
      next: page['has_more'] == true ? _text(page, 'next_cursor') : null,
    );
  }

  Future<InboxRow> managerAssignment(Session s, Workspace w, String id) async {
    if (!uuidV7.hasMatch(id)) {
      throw Problem.invalid;
    }
    final row = _managerRecord(
      await _request(
        '$_assignments/$id',
        method: 'GET',
        bearer: await _titleToken(s, w),
      ),
    );
    if (row['id'] != id) {
      throw Problem.contract;
    }
    return row;
  }

  Future<List<InboxRow>> managerRecords(
    Session s,
    Workspace w,
    String property, {
    bool approvals = false,
  }) async {
    if (!uuidV7.hasMatch(property)) {
      throw Problem.invalid;
    }
    final response = await _request(
      approvals ? _decisions : _proposals,
      method: 'GET',
      bearer: await _titleToken(s, w),
      filters: {'property_id': property},
      paginated: true,
    );
    if (!approvals && _object(response['page'])['has_more'] != false) {
      throw Problem.contract;
    }
    final rows = _leaseList(response['data']);
    for (final r in rows) {
      if (approvals) {
        _managerDecision(r, property);
      } else {
        _managerRecord(r, proposal: true);
      }
      if (r['property_id'] != property) {
        throw Problem.contract;
      }
    }
    return rows;
  }

  Future<InboxRow> manageAssignment(
    Session s,
    Workspace w,
    ManagerOperation op,
    InboxRow data,
    String key, {
    InboxRow? row,
  }) async {
    final token = await _titleToken(s, w);
    Future<InboxRow> send(String path, InboxRow body) =>
        _request(path, bearer: token, body: body, key: key);
    if (op == ManagerOperation.propose) {
      final fee = data['fee_type'];
      if (!managerDomains.contains(data['manager_domain']) ||
          !managerFees.contains(fee) ||
          !managerRoles.containsKey(data['role_type']) ||
          !_managerCaps(
            data['capabilities'],
            managerRoles[data['role_type']]!,
          ) ||
          !uuidV7.hasMatch(data['manager_ref_id'] ?? '') ||
          !uuidV7.hasMatch(data['property_id'] ?? '') ||
          (data['manager_display_name'] ?? '').toString().trim().isEmpty ||
          data['expires_in_days'] is! int ||
          data['expires_in_days'] < 1 ||
          data['expires_in_days'] > 30 ||
          fee == 'PERCENT_OF_RENT' &&
              (!_validLimit(data['fee_bps']) || data['fee_bps'] > 10000) ||
          ['PER_TASK', 'FIXED_MONTHLY'].contains(fee) &&
              (!_validLimit(data['fee_amount_minor']) ||
                  !RegExp(
                    r'^[A-Z]{3}$',
                  ).hasMatch(data['fee_currency'] ?? ''))) {
        throw Problem.invalid;
      }
      final result = _managerRecord(
        await send(_proposals, data),
        proposal: true,
      );
      if (result['status'] != 'SUBMITTED' ||
          result['property_id'] != data['property_id'] ||
          result['manager_ref_id'] != data['manager_ref_id'] ||
          result['role_type'] != data['role_type'] ||
          !_managerCaps(
            result['capabilities'],
            List<String>.from(data['capabilities']),
          ) ||
          (result['capabilities'] as List).length !=
              (data['capabilities'] as List).length) {
        throw Problem.contract;
      }
      return result;
    }
    if (row == null) {
      throw Problem.invalid;
    }
    final id = _id(row, 'id'), property = _id(row, 'property_id');
    if (op == ManagerOperation.approve || op == ManagerOperation.reject) {
      final before = (await managerRecords(
        s,
        w,
        property,
        approvals: true,
      )).where((v) => v['id'] == id).firstOrNull;
      if (before == null ||
          before['state'] != 'PENDING' ||
          before['version'] != row['version'] ||
          before['digest'] != row['digest']) {
        throw Problem.conflict;
      }
      final result = _managerDecision(
        await send('$_decisions/$id/decision', {
          'decision': op.name.toUpperCase(),
          'version': before['version'],
          if (data['note'] != null) 'note': data['note'],
        }),
        property,
      );
      if (result['id'] != id ||
          result['digest'] != before['digest'] ||
          result['state'] !=
              (op == ManagerOperation.approve ? 'APPROVED' : 'REJECTED')) {
        throw Problem.contract;
      }
      return result;
    }
    if (op == ManagerOperation.assign || op == ManagerOperation.edit) {
      if (!_validLimit(data['spend_limit_minor']) ||
          !_validLimit(data['emergency_limit_minor']) ||
          data['emergency_limit_minor'] > data['spend_limit_minor'] ||
          data['period_limit_minor'] != null &&
              !_validLimit(data['period_limit_minor']) ||
          !managerRules.contains(data['emergency_rule']) ||
          !managerReports.contains(data['report_schedule'])) {
        throw Problem.invalid;
      }
    }
    if (op == ManagerOperation.withdraw || op == ManagerOperation.assign) {
      final before = (await managerRecords(
        s,
        w,
        property,
      )).where((v) => v['id'] == id).firstOrNull;
      if (before == null ||
          before['status'] != 'SUBMITTED' ||
          row['manager_ref_id'] != before['manager_ref_id']) {
        throw Problem.conflict;
      }
      if (op == ManagerOperation.withdraw) {
        final result = _managerRecord(
          await send('$_proposals/$id/withdraw', {}),
          proposal: true,
        );
        if (result['id'] != id || result['status'] != 'WITHDRAWN') {
          throw Problem.contract;
        }
        return result;
      }
      if (!_managerCaps(
            data['capabilities'],
            List<String>.from(before['capabilities']),
          ) ||
          !RegExp(r'^[A-Z]{3}$').hasMatch(data['currency'] ?? '') ||
          !DateTime.parse(
            data['ends_at'],
          ).isAfter(DateTime.parse(data['starts_at']))) {
        throw Problem.invalid;
      }
      final result = _managerRecord(
        await send(_assignments, {...data, 'proposal_id': id}),
      );
      if (result['proposal_id'] != id ||
          result['status'] != 'PROPOSED' ||
          result['property_id'] != property ||
          result['manager_ref_id'] != before['manager_ref_id']) {
        throw Problem.contract;
      }
      return result;
    }
    final before = await managerAssignment(s, w, id);
    final allowed = before['allowed_next_statuses'] as List;
    if (before['version'] != row['version'] ||
        before['property_id'] != property ||
        allowed.isEmpty) {
      throw Problem.conflict;
    }
    final path = '$_assignments/$id';
    InboxRow result;
    if (op == ManagerOperation.edit) {
      if (!_managerCaps(
        data['capabilities'],
        managerRoles[before['role_type']]!,
      )) {
        throw Problem.invalid;
      }
      result = _managerRecord(
        await _request(
          path,
          method: 'PATCH',
          bearer: token,
          body: data,
          key: key,
          version: before['version'],
        ),
      );
    } else {
      final target = op == ManagerOperation.suspend
          ? 'SUSPENDED'
          : op == ManagerOperation.resume
          ? 'ACTIVE'
          : before['status'] == 'PROPOSED'
          ? 'TERMINATED'
          : 'REVOKED';
      if (!allowed.contains(target) ||
          op == ManagerOperation.resume && before['status'] != 'SUSPENDED') {
        throw Problem.conflict;
      }
      if (!RegExp(
        r'^[A-Z][A-Z0-9_]{1,63}$',
      ).hasMatch(data['reason_code'] ?? '')) {
        throw Problem.invalid;
      }
      result = _managerRecord(await send('$path/${op.name}', data));
      if (result['status'] != target) {
        throw Problem.contract;
      }
    }
    if (result['id'] != id ||
        result['property_id'] != property ||
        result['version'] <= before['version']) {
      throw Problem.contract;
    }
    return result;
  }
}
