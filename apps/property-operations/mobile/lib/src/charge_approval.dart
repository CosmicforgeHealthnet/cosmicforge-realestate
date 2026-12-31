part of 'gateway.dart';

enum CompanyChargeAction { read, request, approve, reject }

class ChargeApproval {
  ChargeApproval(
    Map<String, dynamic> data,
    this.charge,
    this.company, {
    bool detail = false,
  }) : version = _revision(data, 'version'),
       snapshot = _object(data['approval']) {
    id = _id(snapshot, 'id');
    requester = _id(snapshot, 'requester_id');
    state = _text(snapshot, 'state');
    level = _integer(snapshot, 'level');
    final scope = _object(snapshot['scope']),
        policy = _object(snapshot['policy']);
    levels = _leaseList(policy['levels']);
    deadline = DateTime.parse(_text(snapshot, 'deadline'));
    if (scope['id'] != company ||
        scope['kind'] != 'COMPANY' ||
        policy['action'] != 'COMMERCIAL_EXPENSE_APPROVAL' ||
        level < 0 ||
        level > levels.length) {
      throw Problem.contract;
    }
    if (detail) {
      final context = _object(data['context']);
      check(context, charge);
      reason = _text(context, 'reason');
    }
  }
  static Map<String, dynamic> check(
    Map<String, dynamic> record,
    InvoiceCharge c,
  ) {
    final op = _object(record['operation']);
    if (op['professional_charge_id'] != c.id ||
        op['digest'] != c.digest ||
        op['decision'] != 'APPROVE_PROFESSIONAL_CHARGE' ||
        op.length != 3 ||
        record['amount_minor'] != c.amount ||
        record['currency'] != c.raw['currency']) {
      throw Problem.conflict;
    }
    return op;
  }

  final InvoiceCharge charge;
  final String company;
  final Map<String, dynamic> snapshot;
  final int version;
  late final String id, requester, state;
  late final int level;
  late final List<Map<String, dynamic>> levels;
  late final DateTime deadline;
  String? reason;
}

extension ChargeApprovals on Gateway {
  Future<ChargeApproval> companyReview(
    Session s,
    Workspace ws,
    InvoiceCharge c,
    CompanyChargeAction action, {
    String? reference,
    int? version,
    String? intent,
    String reason = '',
  }) async {
    if (ws.kind != WorkspaceKind.business || !c.allows(BillingChoice.approve)) {
      throw Problem.denied;
    }
    final root = _professionalPath(s, ws);
    final path = '${Gateway._po}/business/approvals';
    final preview = await _request(
      '$root/charges/${c.id}/company-approval',
      method: 'GET',
      bearer: s.accessToken,
    );
    final company = _id(preview, 'scope_id');
    final operation = ChargeApproval.check(preview, c);
    if (preview['approval_action'] != 'COMMERCIAL_EXPENSE_APPROVAL' ||
        preview['scope_kind'] != 'COMPANY' ||
        preview['state'] != 'PROPOSED') {
      throw Problem.conflict;
    }
    if (action != CompanyChargeAction.read &&
        (intent == null || reason.trim().length < 3 || reason.length > 2000)) {
      throw Problem.invalid;
    }
    if (action == CompanyChargeAction.request) {
      return ChargeApproval(
        await _request(
          path,
          key: intent!,
          bearer: s.accessToken,
          body: {
            'action': preview['approval_action'],
            'scope_kind': 'COMPANY',
            'scope_id': company,
            'operation': operation,
            'reason': reason.trim(),
            'amount_minor': c.amount,
            'currency': c.raw['currency'],
          },
        ),
        c,
        company,
      );
    }
    if (reference == null || !uuidV7.hasMatch(reference)) {
      throw Problem.invalid;
    }
    final item = ChargeApproval(
      await _request('$path/$reference', method: 'GET', bearer: s.accessToken),
      c,
      company,
      detail: true,
    );
    if (item.id != reference) {
      throw Problem.contract;
    }
    if (action == CompanyChargeAction.read) {
      return item;
    }
    if (item.version != version ||
        item.state != 'PENDING' ||
        !item.deadline.isAfter(DateTime.now())) {
      throw Problem.conflict;
    }
    final result = ChargeApproval(
      await _request(
        '$path/$reference/decision',
        key: intent!,
        bearer: s.accessToken,
        body: {
          'version': item.version,
          'level': item.level,
          'reason': reason.trim(),
          'outcome': action == CompanyChargeAction.approve
              ? 'APPROVED'
              : 'REJECTED',
        },
      ),
      c,
      company,
    );
    if (result.id != item.id || result.version <= item.version) {
      throw Problem.contract;
    }
    return result;
  }
}
