part of 'gateway.dart';

const companyScopes = [
  'COMPANY',
  'REGION',
  'BRANCH',
  'DEPARTMENT',
  'TEAM',
  'PORTFOLIO',
  'PROPERTY',
  'DEVELOPMENT',
  'UNIT',
  'FACILITY',
  'DEVELOPMENT_PHASE',
  'PARCEL',
  'BUILDING',
  'BLOCK',
  'FLOOR',
  'ROOM_TYPE',
  'ROOM',
  'COMMON_AREA',
  'ASSET',
];

class ApprovalPolicy {
  ApprovalPolicy(InboxRow row, MemberAuthority m)
    : data = _object(row['policy']),
      key = _id(row, 'policy_key') {
    id = _id(data, 'id');
    version = _revision(data, 'version');
    action = _text(data, 'action');
    risk = _text(data, 'risk');
    final scope = _object(data['scope']);
    kind = _text(scope, 'kind');
    target = _id(scope, 'id');
    levels = _leaseList(data['levels']);
    if (scope['organisation_id'] != m.org ||
        data['organisation_id'] != m.org ||
        kind == 'COMPANY' && target != m.org ||
        !companyScopes.contains(kind) ||
        data['active'] is! bool ||
        levels.isEmpty ||
        levels.length > 10) {
      throw Problem.contract;
    }
    DateTime.parse(_text(data, 'effective_at'));
    if (data['expires_at'] != null) DateTime.parse(_text(data, 'expires_at'));
    if (data['threshold_minor'] != null &&
        (_integer(data, 'threshold_minor') < 0 ||
            data['currency'] is! String)) {
      throw Problem.contract;
    }
    for (final l in levels) {
      _text(l, 'capability');
      if (_revision(l, 'count') > 20 || l['require_mfa'] is! bool) {
        throw Problem.contract;
      }
    }
  }
  final InboxRow data;
  final String key;
  late final String id, action, risk, kind, target;
  late final int version;
  late final List<InboxRow> levels;
  bool get active => data['active'] == true;
}

extension PolicyRights on MemberAuthority {
  bool get readPolicies =>
      grants.any((g) => g['capability'] == 'policies:read' && !g['deny']);
  bool get authorPolicies => grants.any(
    (g) =>
        g['capability'] == 'policies:write' &&
        !g['deny'] &&
        g['amount_limit_minor'] == null,
  );
  bool writePolicy(String kind, String target) {
    final rows = grants.where(
      (g) =>
          g['capability'] == 'policies:write' &&
          (g['scope_kind'] == kind && g['scope_id'] == target ||
              g['scope_kind'] == 'COMPANY' &&
                  g['scope_id'] == org &&
                  g['inherit'] == true),
    );
    return !rows.any((g) => g['deny'] == true) &&
        rows.any((g) => g['amount_limit_minor'] == null);
  }
}

extension PolicyGateway on Gateway {
  Future<({String bearer, MemberAuthority me})> policyAccess(
    Session s,
    Workspace ws,
  ) => _authorityAccess(s, ws);
  static const path = '${Gateway._po}/business/approval-policies';
  void _checkPolicy(Session s, MemberAuthority m) {
    if (!m.readPolicies || s.workspaceId != m.workspace) throw Problem.denied;
  }

  Future<List<ApprovalPolicy>> policies(
    Session s,
    MemberAuthority m,
    int offset,
  ) async {
    _checkPolicy(s, m);
    final page = await _request(
      path,
      method: 'GET',
      bearer: s.accessToken,
      filters: {'limit': '25', 'offset': '$offset'},
    );
    final rows = _leaseList(page['items']);
    if (page['offset'] != offset || page['limit'] != 25 || rows.length > 25) {
      throw Problem.contract;
    }
    return rows.map((r) => ApprovalPolicy(r, m)).toList();
  }

  Future<ApprovalPolicy> policy(
    Session s,
    MemberAuthority m,
    String reference,
  ) async {
    _checkPolicy(s, m);
    if (!uuidV7.hasMatch(reference)) throw Problem.invalid;
    final p = ApprovalPolicy(
      await _request('$path/$reference', method: 'GET', bearer: s.accessToken),
      m,
    );
    if (p.id != reference) throw Problem.contract;
    return p;
  }

  Future<ApprovalPolicy> changePolicy(
    Session s,
    MemberAuthority m,
    ApprovalPolicy previous,
    String key,
  ) async {
    if (!m.writePolicy('COMPANY', m.org)) throw Problem.denied;
    final old = await policy(s, m, previous.id);
    if (previous.active != old.active || previous.version != old.version) {
      throw Problem.conflict;
    }
    final result = await _request(
      '$path/${old.id}/activation',
      bearer: s.accessToken,
      key: key,
      body: {'active': !old.active, 'version': old.version},
    );
    if (result['policy_id'] != old.id || result['active'] != !old.active) {
      throw Problem.contract;
    }
    return policy(s, m, old.id);
  }

  Future<ApprovalPolicy> savePolicy(
    Session s,
    MemberAuthority m,
    InboxRow input,
    String key, {
    ApprovalPolicy? previous,
    String? originBearer,
  }) async {
    _checkPolicy(s, m);
    final kind = _text(input, 'scope_kind'),
        target = _id(input, 'scope_id'),
        action = _text(input, 'action');
    if (!m.writePolicy(kind, target) || kind == 'COMPANY' && target != m.org) {
      throw Problem.denied;
    }
    final steps = _leaseList(input['levels']), required = policyActions[action];
    if (required == null ||
        steps.isEmpty ||
        steps.length > 10 ||
        required.isNotEmpty && !steps.any((l) => l['capability'] == required) ||
        steps.any(
          (l) => l['require_mfa'] != true || _revision(l, 'count') > 20,
        ) ||
        !companyScopes.contains(kind) ||
        !['HIGH', 'CRITICAL'].contains(input['risk'])) {
      throw Problem.invalid;
    }
    if (previous != null) {
      final old = await policy(s, m, previous.id);
      if (old.target != target ||
          old.kind != kind ||
          previous.version != old.version ||
          old.action != action) {
        throw Problem.conflict;
      }
    }
    final canonical = [
      'COMPANY',
      'BRANCH',
      'DEPARTMENT',
      'TEAM',
    ].contains(kind);
    if (!canonical && originBearer == null) throw Problem.denied;
    final root = canonical ? path : '/api/v1/business/approval-policies';
    final value = await _request(
      previous == null ? root : '$root/${previous.id}',
      method: previous == null ? 'POST' : 'PATCH',
      key: key,
      bearer: canonical ? s.accessToken : originBearer,
      body: {...input, 'version': ?previous?.version},
    );
    final p = ApprovalPolicy(value, m);
    if (p.version != (previous?.version ?? 0) + 1 ||
        previous != null && p.key != previous.key ||
        p.kind != kind ||
        p.target != target ||
        p.action != action ||
        !p.active ||
        p.data['separation_of_duties'] != true ||
        p.data['distinct_across_levels'] != true ||
        p.levels.any((l) => l['require_mfa'] != true)) {
      throw Problem.contract;
    }
    return p;
  }
}
