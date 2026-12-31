part of 'gateway.dart';

enum AuthorityChoice {
  submit('Submit draft'),
  cancel('Cancel request'),
  approve('Approve request'),
  reject('Reject request');

  const AuthorityChoice(this.label);
  final String label;
  bool get vote => this == approve || this == reject;
}

class MemberAuthority {
  MemberAuthority(this.workspace, this.org, Map<String, dynamic> raw)
    : actor = _id(raw, 'account_id'),
      role = _text(raw, 'role_name') {
    staffId = raw['staff_id'] == null ? null : _id(raw, 'staff_id');
    if (raw['status'] != 'ACTIVE') throw Problem.denied;
    final now = DateTime.now();
    grants = _leaseList(raw['grants']).where((g) {
      _id(g, 'scope_id');
      _text(g, 'scope_kind');
      _text(g, 'capability');
      if (g['deny'] is! bool ||
          g['inherit'] is! bool ||
          g['require_mfa'] is! bool) {
        throw Problem.contract;
      }
      if (g['amount_limit_minor'] != null &&
          (_integer(g, 'amount_limit_minor') < 0 ||
              !RegExp(r'^[A-Z]{3}$').hasMatch(_text(g, 'currency')))) {
        throw Problem.contract;
      }
      return !DateTime.parse(_text(g, 'effective_at')).isAfter(now) &&
          (g['expires_at'] == null ||
              DateTime.parse(_text(g, 'expires_at')).isAfter(now));
    }).toList();
  }
  late final String? staffId;
  bool get readStaff =>
      grants.any((g) => g['capability'] == 'staff:read' && g['deny'] == false);
  final String workspace, org, actor, role;
  late final List<Map<String, dynamic>> grants;
  bool get read => grants.any(
    (g) => g['capability'] == 'approvals:read' && g['deny'] == false,
  );
  bool permits(String code, AuthorityItem item) {
    final matching = grants.where(
      (g) =>
          g['capability'] == code &&
          (g['scope_id'] == item.target && g['scope_kind'] == item.kind ||
              g['inherit'] == true &&
                  g['scope_kind'] == 'COMPANY' &&
                  g['scope_id'] == org),
    );
    return !matching.any((g) => g['deny'] == true) &&
        matching.any(
          (g) =>
              g['amount_limit_minor'] == null ||
              (item.amount != null &&
                  item.currency == g['currency'] &&
                  item.amount! <= _integer(g, 'amount_limit_minor')),
        );
  }
}

class AuthorityItem {
  AuthorityItem(
    Map<String, dynamic> raw,
    this.member, {
    bool detail = false,
    bool receipt = false,
  }) : version = _revision(raw, 'version'),
       digest = receipt ? '' : _text(raw, 'operation_digest') {
    final a = _object(raw['approval']),
        scope = _object(a['scope']),
        policy = _object(a['policy']);
    id = _id(a, 'id');
    actor = _id(a, 'requester_id');
    state = _text(a, 'state');
    level = _integer(a, 'level');
    deadline = DateTime.parse(_text(a, 'deadline')).toLocal();
    kind = _text(scope, 'kind');
    target = _id(scope, 'id');
    action = _text(policy, 'action');
    risk = _text(policy, 'risk');
    policyVersion = _revision(policy, 'version');
    levels = _leaseList(policy['levels']);
    distinct = policy['distinct_across_levels'] as bool;
    decisions = _leaseList(a['decisions'] ?? []);
    if (!member.read ||
        _id(scope, 'organisation_id') != member.org ||
        _id(policy, 'organisation_id') != member.org ||
        kind == 'COMPANY' && target != member.org ||
        level < 0 ||
        level > levels.length ||
        levels.isEmpty ||
        !states.contains(state)) {
      throw Problem.contract;
    }
    for (final l in levels) {
      _text(l, 'capability');
      _revision(l, 'count');
      if (l['require_mfa'] is! bool) throw Problem.contract;
    }
    for (final d in decisions) {
      _id(d, 'actor_id');
      _text(d, 'outcome');
      _text(d, 'reason');
      _integer(d, 'level');
      DateTime.parse(_text(d, 'at'));
    }
    if (detail) {
      final context = _object(raw['context']);
      operation = _object(context['operation']);
      reason = _text(context, 'reason');
      if (context['amount_minor'] != null) {
        amount = _integer(context, 'amount_minor');
        currency = _text(context, 'currency');
        if (amount! < 0 || !RegExp(r'^[A-Z]{3}$').hasMatch(currency!)) {
          throw Problem.contract;
        }
      }
    }
  }
  static const states = [
    'PENDING',
    'DRAFT',
    'APPROVED',
    'REJECTED',
    'CANCELLED',
    'EXPIRED',
  ];
  final MemberAuthority member;
  final int version;
  final String digest;
  late final String id, actor, state, action, risk, kind, target;
  late final int level, policyVersion;
  late final DateTime deadline;
  late final List<Map<String, dynamic>> levels, decisions;
  late final bool distinct;
  String? currency, reason;
  int? amount;
  Map<String, dynamic>? operation;

  List<AuthorityChoice> get choices {
    if (operation == null ||
        !deadline.isAfter(DateTime.now()) ||
        !{'PENDING', 'DRAFT'}.contains(state)) {
      return [];
    }
    if (member.actor == actor) {
      if (!member.permits('approvals:create', this)) return [];
      return [
        if (state == 'DRAFT') AuthorityChoice.submit,
        AuthorityChoice.cancel,
      ];
    }
    if (state != 'PENDING' ||
        level >= levels.length ||
        decisions.any(
          (d) =>
              d['actor_id'] == member.actor &&
              (distinct || d['level'] == level),
        ) ||
        !member.permits('approvals:decide', this) ||
        !member.permits(levels[level]['capability'], this)) {
      return [];
    }
    return [AuthorityChoice.approve, AuthorityChoice.reject];
  }
}

class AuthorityPage {
  AuthorityPage(
    Map<String, dynamic> raw,
    MemberAuthority me,
    String state,
    int offset,
  ) {
    final end = _integer(raw, 'next_offset');
    items = _leaseList(raw['items']).map((v) => AuthorityItem(v, me)).toList();
    if (raw['limit'] != 20 ||
        raw['offset'] != offset ||
        end < offset + items.length ||
        end > offset + 20 ||
        items.any((v) => v.state != state)) {
      throw Problem.contract;
    }
    next = end == offset + 20 ? end : null;
  }
  late final List<AuthorityItem> items;
  late final int? next;
}

extension ApprovalApi on Gateway {
  static const _queue = '${Gateway._po}/business/approvals';
  Future<MemberAuthority> myAuthority(Session account, Workspace ws) async =>
      (await _authorityAccess(account, ws)).me;
  Future<({String bearer, MemberAuthority me})> _authorityAccess(
    Session account,
    Workspace ws,
  ) async {
    if (!ws.active ||
        ws.kind != WorkspaceKind.business ||
        account.workspaceId != null) {
      throw Problem.denied;
    }
    final sources = await workspaceSources(account);
    final org = sources
        .where(
          (s) =>
              s.origin == Origin.business &&
              s.verified &&
              s.workspaceId == ws.id &&
              s.role == ws.role,
        )
        .singleOrNull
        ?.organisationId;
    if (org == null) throw Problem.denied;
    final bearer = await _companyAccess(account, org);
    return (
      bearer: bearer,
      me: MemberAuthority(
        ws.id,
        org,
        await _request(
          '/api/v1/business/staff/me',
          method: 'GET',
          bearer: bearer,
        ),
      ),
    );
  }

  void _authorizeQueue(Session s, MemberAuthority me) {
    if (s.workspaceId != me.workspace || !me.read) throw Problem.denied;
  }

  Future<AuthorityPage> approvalPage(
    Session s,
    MemberAuthority me,
    String state,
    int offset,
  ) async {
    _authorizeQueue(s, me);
    if (!AuthorityItem.states.contains(state) || offset < 0) {
      throw Problem.invalid;
    }
    final data = await _request(
      _queue,
      offset: offset,
      filters: {'limit': 20, 'state': state},
      method: 'GET',
      bearer: s.accessToken,
    );
    return AuthorityPage(data, me, state, offset);
  }

  Future<AuthorityItem> reviewApproval(
    Session s,
    MemberAuthority me,
    String id,
  ) async {
    _authorizeQueue(s, me);
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final data = AuthorityItem(
      await _request('$_queue/$id', method: 'GET', bearer: s.accessToken),
      me,
      detail: true,
    );
    if (data.id != id) throw Problem.contract;
    return data;
  }

  Future<AuthorityItem> updateApproval(
    Session s,
    MemberAuthority me,
    AuthorityItem previous,
    AuthorityChoice choice,
    String reason,
    List<String> evidence,
    String intent,
  ) async {
    if (previous.member.actor != me.actor ||
        previous.member.org != me.org ||
        previous.member.workspace != me.workspace) {
      throw Problem.denied;
    }
    if (reason.trim().length < 3 ||
        reason.length > 2000 ||
        evidence.length > 20 ||
        evidence.any((e) => !uuidV7.hasMatch(e)) ||
        !choice.vote && evidence.isNotEmpty) {
      throw Problem.invalid;
    }
    final latest = await reviewApproval(s, me, previous.id);
    if (latest.version != previous.version ||
        latest.level != previous.level ||
        latest.digest != previous.digest) {
      throw Problem.conflict;
    }
    if (!latest.choices.contains(choice)) throw Problem.denied;
    final response = await _request(
      '$_queue/${latest.id}/${choice.vote ? 'decision' : choice.name}',
      key: intent,
      bearer: s.accessToken,
      body: {
        'version': latest.version,
        'reason': reason.trim(),
        if (choice.vote) ...{
          'level': latest.level,
          'outcome': choice == AuthorityChoice.approve
              ? 'APPROVED'
              : 'REJECTED',
          'evidence': evidence,
        },
      },
    );
    final result = AuthorityItem(response, me, receipt: true);
    if (result.id != latest.id || result.version <= latest.version) {
      throw Problem.contract;
    }
    return result;
  }
}
