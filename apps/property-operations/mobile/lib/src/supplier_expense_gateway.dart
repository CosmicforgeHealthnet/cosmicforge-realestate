part of 'gateway.dart';

extension SupplyApproval on SupplySite {
  bool get canRequestExpense {
    final m = access.member;
    if (m == null || !approve) return false;
    final rows = m.grants.where(
      (g) =>
          g['scope_kind'] == 'COMPANY' &&
          g['scope_id'] == m.org &&
          g['capability'] == 'approvals:create',
    );
    return !rows.any((g) => g['deny'] == true) &&
        rows.any((g) => g['amount_limit_minor'] == null);
  }
}

class SupplyExpense {
  SupplyExpense(this.id, this.version, this.digest, this.amount, this.decision);
  final String id, digest, decision;
  final int amount, version;
  factory SupplyExpense.request(InboxRow q) {
    final g = _object(q['grant']);
    if (q['state'] != 'PROPOSED' ||
        !DateTime.parse(g['deadline']).isAfter(DateTime.now())) {
      throw Problem.conflict;
    }
    return SupplyExpense(
      _id(g, 'id'),
      _revision(q, 'version'),
      _text(g, 'digest'),
      _revision(g, 'budget_minor'),
      'PUBLISH',
    );
  }
  factory SupplyExpense.order(InboxRow o) {
    if (o['pending'] != null ||
        !DateTime.parse(o['terms']['deadline']).isAfter(DateTime.now())) {
      throw Problem.conflict;
    }
    final id = _id(o, 'id'),
        version = _revision(o, 'version'),
        limit = _revision(o['terms'], 'amount_minor');
    if (o['direct'] == true && o['state'] == 'PENDING') {
      return SupplyExpense(id, version, _text(o, 'digest'), limit, 'AUTHORIZE');
    }
    final q = o['provider']?['quote'];
    if (o['state'] == 'QUOTED' &&
        q != null &&
        DateTime.parse(q['valid_until']).isAfter(DateTime.now()) &&
        _revision(q, 'total_minor') <= limit) {
      return SupplyExpense(
        id,
        version,
        _text(q, 'digest'),
        q['total_minor'],
        'ACCEPT_QUOTE',
      );
    }
    throw Problem.conflict;
  }
  InboxRow get operation => {
    (decision == 'PUBLISH' ? 'supply_rfq_id' : 'supply_order_id'): id,
    'digest': digest,
    'decision': decision,
    'version': version,
  };
}

class ExpenseTerms {
  ExpenseTerms(InboxRow raw, MemberAuthority m, {bool receipt = false}) {
    final data = receipt ? _object(raw['approval']) : raw;
    final scope = _object(data['scope']), policy = _object(data['policy']);
    if (scope['id'] != m.org ||
        scope['organisation_id'] != m.org ||
        scope['kind'] != 'COMPANY' ||
        policy['organisation_id'] != m.org ||
        policy['risk'] != 'HIGH' ||
        policy['action'] != 'COMMERCIAL_EXPENSE_APPROVAL' ||
        policy['distinct_across_levels'] != true ||
        policy['separation_of_duties'] != true) {
      throw Problem.contract;
    }
    levels = _leaseList(policy['levels']);
    if (!levels.any((l) => l['capability'] == 'finance:approve') ||
        levels.length > 10 ||
        levels.any(
          (l) => l['require_mfa'] != true || _revision(l, 'count') > 20,
        )) {
      throw Problem.contract;
    }
    id = _id(policy, 'id');
    version = _revision(policy, 'version');
    digest = _text(raw, 'operation_digest');
    if (!RegExp(r'^[0-9a-f]{64}$').hasMatch(digest)) throw Problem.contract;
    if (receipt) {
      if (data['requester_id'] != m.actor) throw Problem.denied;
      request = _id(data, 'id');
      state = _text(data, 'state');
    } else if (data['required'] != true) {
      throw Problem.contract;
    }
  }
  late final String id, digest;
  late final int version;
  late final List<InboxRow> levels;
  String? request, state;
  bool matches(ExpenseTerms previous) =>
      id == previous.id &&
      version == previous.version &&
      digest == previous.digest;
}

extension SupplierExpenseApi on Gateway {
  Future<SupplyExpense> verifyExpense(
    Session account,
    SupplySite site,
    SupplyExpense exposure,
  ) async {
    if (!site.canRequestExpense) throw Problem.denied;
    final current = exposure.decision == 'PUBLISH'
        ? SupplyExpense.request(await quoteRead(account, site, exposure.id))
        : SupplyExpense.order(await supplyOrder(account, site, exposure.id));
    if (!mapEquals(current.operation, exposure.operation) ||
        current.amount != exposure.amount) {
      throw Problem.conflict;
    }
    return current;
  }

  Future<ExpenseTerms> expense(
    Session s,
    SupplySite site,
    SupplyExpense current,
    String reason,
    String key, {
    ExpenseTerms? preview,
  }) async {
    if (!site.canRequestExpense || s.workspaceId != site.access.workspace.id) {
      throw Problem.denied;
    }
    final m = site.access.member!;
    if (utf8.encode(reason.trim()).length < 3 ||
        utf8.encode(reason.trim()).length > 2000) {
      throw Problem.invalid;
    }
    final payload = {
      'action': 'COMMERCIAL_EXPENSE_APPROVAL',
      'risk': 'HIGH',
      'scope_kind': 'COMPANY',
      'scope_id': m.org,
      'operation': current.operation,
      'amount_minor': current.amount,
      'currency': 'NGN',
      'reason': reason.trim(),
    };
    const root = '${Gateway._po}/business';
    final result = ExpenseTerms(
      await _request(
        '$root/approval-policies/evaluate',
        bearer: s.accessToken,
        key: '$key-evaluate',
        body: payload,
      ),
      m,
    );
    if (preview == null) return result;
    if (!result.matches(preview)) throw Problem.conflict;
    final receipt = ExpenseTerms(
      await _request(
        '$root/approvals',
        bearer: s.accessToken,
        key: key,
        body: payload,
      ),
      m,
      receipt: true,
    );
    if (!receipt.matches(preview)) throw Problem.conflict;
    return receipt;
  }
}
