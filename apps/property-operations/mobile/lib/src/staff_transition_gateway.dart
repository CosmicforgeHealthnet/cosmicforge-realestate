part of 'gateway.dart';

enum StaffChange {
  start(
    'Start handover',
    'This moves the employee to handover pending and restricts access. The successor must already have the required scope. No permissions transfer automatically.',
  ),
  acknowledge(
    'Acknowledge handover',
    'Confirm that you received the handover as the designated successor.',
  ),
  complete(
    'Complete handover',
    'Confirm that the handover has been reviewed. Ending membership is a separate action.',
  ),
  suspend(
    'Suspend access',
    'Suspension revokes the employee’s sessions and pending invitations. It can also cancel a pending handover.',
  ),
  terminate(
    'End membership',
    'This permanently ends this membership and revokes sessions and pending invitations.',
  );

  const StaffChange(this.label, this.hint);
  final String label, hint;
}

class MembershipRow {
  MembershipRow(this.raw, this.member)
    : id = _id(raw, 'staff_id'),
      account = _id(raw, 'account_id'),
      version = _revision(raw, 'version'),
      state = _text(raw, 'status'),
      role = _text(raw, 'role_name'),
      scope = _text(raw, 'scope_kind'),
      scopeId = _id(raw, 'scope_id') {
    if (!states.contains(state) ||
        scope == 'COMPANY' && scopeId != member.org ||
        raw['email'] is! String ||
        raw['display_name'] is! String) {
      throw Problem.contract;
    }
  }
  static const states = [
    'ACTIVE',
    'SUSPENDED',
    'HANDOVER_PENDING',
    'INVITED',
    'TERMINATED',
  ];
  final MemberAuthority member;
  final Map<String, dynamic> raw;
  final String id, account, state, role, scope, scopeId;
  final int version;
  String get name =>
      raw['display_name'] == '' ? raw['email'] : raw['display_name'];
  String get email => raw['email'];
  bool get editable {
    final grants = member.grants.where(
      (g) =>
          g['capability'] == 'staff:write' &&
          (g['scope_kind'] == scope && g['scope_id'] == scopeId ||
              g['inherit'] == true &&
                  g['scope_kind'] == 'COMPANY' &&
                  g['scope_id'] == member.org),
    );
    return member.actor != account &&
        grants.any((g) => g['deny'] == false) &&
        !grants.any((g) => g['deny'] == true);
  }
}

class StaffTransition {
  StaffTransition(this.row, this.move) {
    final raw = row.raw;
    _revision(raw, 'role_version');
    _text(raw, 'kind');
    DateTime.parse(_text(raw, 'effective_at'));
    if (raw['expires_at'] != null) DateTime.parse(_text(raw, 'expires_at'));
    grants = _leaseList(raw['grants']);
    for (final g in grants) {
      _id(g, 'scope_id');
      _text(g, 'scope_kind');
      _text(g, 'capability');
      if (g['deny'] is! bool ||
          g['inherit'] is! bool ||
          g['require_mfa'] is! bool) {
        throw Problem.contract;
      }
      if (g['amount_limit_minor'] != null) {
        _integer(g, 'amount_limit_minor');
        _currency(g);
      }
      DateTime.parse(_text(g, 'effective_at'));
      if (g['expires_at'] != null) DateTime.parse(_text(g, 'expires_at'));
    }
    if (move.isNotEmpty) {
      if (_id(move, 'staff_id') != row.id ||
          _id(move, 'successor_membership_id') == row.id ||
          ![
            'PENDING',
            'ACKNOWLEDGED',
            'COMPLETED',
            'CANCELLED',
          ].contains(move['status'])) {
        throw Problem.contract;
      }
      _id(move, 'handover_id');
      _revision(move, 'version');
      _text(move, 'reason');
      DateTime.parse(_text(move, 'created_at'));
      if (move['evidence_ids'] != null &&
          (move['evidence_ids'] is! List ||
              (move['evidence_ids'] as List).any(
                (v) => v is! String || !uuidV7.hasMatch(v),
              ))) {
        throw Problem.contract;
      }
    }
  }
  final MembershipRow row;
  final Map<String, dynamic> move;
  late final List<Map<String, dynamic>> grants;
  List<StaffChange> get choices => [
    if (move['status'] == 'PENDING' &&
        move['successor_membership_id'] == row.member.staffId)
      StaffChange.acknowledge,
    if (row.editable) ...[
      if (['ACTIVE', 'SUSPENDED'].contains(row.state)) StaffChange.start,
      if (move['status'] == 'ACKNOWLEDGED') StaffChange.complete,
      if (['ACTIVE', 'HANDOVER_PENDING'].contains(row.state))
        StaffChange.suspend,
      if (row.state != 'TERMINATED' &&
          (move['status'] == 'COMPLETED' || row.state == 'INVITED'))
        StaffChange.terminate,
    ],
  ];
  void revalidate(StaffTransition other, StaffChange action) {
    if (row.member.org != other.row.member.org ||
        row.id != other.row.id ||
        row.version != other.row.version ||
        row.account != other.row.account ||
        move['handover_id'] != other.move['handover_id'] ||
        move['version'] != other.move['version']) {
      throw Problem.conflict;
    }
    if (!choices.contains(action) || !other.choices.contains(action)) {
      throw Problem.denied;
    }
  }
}

typedef StaffAccess = ({String bearer, MemberAuthority me});

extension StaffExitGateway on Gateway {
  static const _employees = '/api/v1/business/staff';
  Future<StaffAccess> _staffGrant(Session account, Workspace ws) async {
    final grant = await _authorityAccess(account, ws);
    if (!grant.me.readStaff) throw Problem.denied;
    return grant;
  }

  Future<({List<MembershipRow> rows, int? next})> staffDirectory(
    Session account,
    Workspace ws,
    int offset,
    String? status,
  ) async {
    if (offset < 0 ||
        offset > 100000 ||
        status != null && !MembershipRow.states.contains(status)) {
      throw Problem.invalid;
    }
    final grant = await _staffGrant(account, ws);
    final page = await _request(
      _employees,
      bearer: grant.bearer,
      method: 'GET',
      filters: {'limit': 20, 'offset': offset, 'status': ?status},
    );
    final rows = _leaseList(
      page['items'],
    ).map((v) => MembershipRow(v, grant.me)).toList();
    final n = _integer(page, 'next_offset');
    if (n < offset + rows.length ||
        n > offset + 20 ||
        page['limit'] != 20 ||
        page['offset'] != offset ||
        rows.any((v) => status != null && v.state != status)) {
      throw Problem.contract;
    }
    return (rows: rows, next: n == offset + 20 && offset < 100000 ? n : null);
  }

  Future<MembershipRow> _employee(StaffAccess access, String id) async {
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final row = MembershipRow(
      await _request('$_employees/$id', bearer: access.bearer, method: 'GET'),
      access.me,
    );
    if (row.id != id) throw Problem.contract;
    return row;
  }

  Future<StaffTransition> _transition(StaffAccess access, String id) async {
    final row = await _employee(access, id);
    final transfer = await _request(
      '$_employees/$id/handover',
      bearer: access.bearer,
      method: 'GET',
      missingHandoverFor: id,
    );
    return StaffTransition(row, transfer);
  }

  Future<StaffTransition> staffRecord(
    Session account,
    Workspace ws,
    String id,
  ) async => _transition(await _staffGrant(account, ws), id);
  Future<String> staffDecision(
    Session account,
    Workspace ws,
    StaffTransition previous,
    StaffChange action,
    String intent,
    String reason,
    List<String> evidence,
    MembershipRow? successor,
  ) async {
    if (reason.trim().length < 3 ||
        utf8.encode(reason).length > 2000 ||
        evidence.length > 30 ||
        evidence.toSet().length != evidence.length ||
        evidence.any((v) => !uuidV7.hasMatch(v))) {
      throw Problem.invalid;
    }
    final access = await _staffGrant(account, ws);
    final current = await _transition(access, previous.row.id);
    previous.revalidate(current, action);
    final row = current.row, transfer = current.move;
    final path = '$_employees/${row.id}';
    Future<Map<String, dynamic>> send(
      String suffix,
      Map<String, dynamic> fields,
    ) => _request(
      '$path$suffix',
      key: intent,
      bearer: access.bearer,
      method: suffix.isEmpty ? 'PATCH' : 'POST',
      body: {...fields, 'reason': reason.trim()},
    );
    if (action == StaffChange.start) {
      if (successor == null ||
          successor.id == row.id ||
          successor.member.org != row.member.org) {
        throw Problem.invalid;
      }
      final next = await _employee(access, successor.id);
      if (next.state != 'ACTIVE' ||
          next.version != successor.version ||
          next.account != successor.account) {
        throw Problem.conflict;
      }
      final result = await send('/handover', {
        'version': row.version,
        'successor_membership_id': next.id,
        'evidence': evidence,
      });
      if (result['staff_id'] != row.id ||
          result['status'] != 'PENDING' ||
          _revision(result, 'staff_version') <= row.version) {
        throw Problem.contract;
      }
      return 'Pending · ${_id(result, "handover_id")}';
    }
    if (evidence.isNotEmpty || successor != null) throw Problem.invalid;
    if (action == StaffChange.acknowledge || action == StaffChange.complete) {
      final id = transfer['handover_id'],
          version = _revision(transfer, 'version');
      final result = await send('/handover/$id/${action.name}', {
        'version': version,
      });
      final state = action == StaffChange.acknowledge
          ? 'ACKNOWLEDGED'
          : 'COMPLETED';
      if (result['handover_id'] != id ||
          result['status'] != state ||
          _revision(result, 'version') <= version) {
        throw Problem.contract;
      }
      return '${displayState(state)} · $id';
    }
    final state = action == StaffChange.suspend ? 'SUSPENDED' : 'TERMINATED';
    final updated = MembershipRow(
      await send('', {'version': row.version, 'status': state}),
      access.me,
    );
    if (updated.id != row.id ||
        updated.account != row.account ||
        updated.state != state ||
        updated.version <= row.version) {
      throw Problem.contract;
    }
    return '${displayState(state)} · ${row.id}';
  }

  String displayState(String state) =>
      state[0] + state.substring(1).toLowerCase();
}
