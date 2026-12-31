part of 'gateway.dart';

int _positiveMoney(Map<String, dynamic> raw, String name) {
  final n = _integer(raw, name);
  if (n < 0 || n > 9007199254740991) {
    throw Problem.contract;
  }
  return n;
}

String _digest(Map<String, dynamic> raw, String key) {
  final v = _text(raw, key);
  if (!RegExp(r'^[a-fA-F0-9]{64}$').hasMatch(v)) {
    throw Problem.contract;
  }
  return v;
}

class IssuedInvoice {
  IssuedInvoice(this.raw, String mandate, {bool detail = false})
    : id = _id(raw, 'id'),
      number = _text(raw, 'number'),
      state = _text(raw, 'state'),
      currency = _currency(raw),
      total = _positiveMoney(raw, 'total_minor'),
      lines = _leaseList(raw['lines']),
      schedule = _leaseList(raw['instalments']),
      credits = _leaseList(raw['credit_notes'] ?? []),
      refunds = _leaseList(raw['refunds'] ?? []),
      external = _leaseList(raw['external_payments'] ?? []) {
    _revision(raw, 'version');
    _digest(raw, 'digest');
    ClientMandate.date(_text(raw, 'issued_at'));
    _positiveMoney(raw, 'tax_minor');
    _positiveMoney(raw, 'credited_minor');
    if (_id(raw, 'mandate_id') != mandate ||
        _positiveMoney(raw, 'fee_minor') +
                _positiveMoney(raw, 'expense_minor') !=
            total) {
      throw Problem.contract;
    }
    for (final line in lines) {
      _text(line, 'description');
      _text(line, 'component');
      _positiveMoney(line, 'amount_minor');
      _positiveMoney(line, 'tax_minor');
      _optional(line, 'tax_code');
    }
    var sum = 0;
    for (final entry in schedule) {
      _day(entry, 'due_on');
      _text(entry, 'label');
      sum += _positiveMoney(entry, 'amount_minor');
    }
    if (sum != total ||
        detail &&
            [
              'credit_notes',
              'charges',
              'external_payments',
              'refunds',
            ].any((k) => !raw.containsKey(k))) {
      throw Problem.contract;
    }
    charges = _leaseList(
      raw['charges'] ?? [],
    ).map((v) => InvoiceCharge(v, this)).toList();
    if (detail && charges.isEmpty) {
      throw Problem.contract;
    }
    for (final e in [...credits, ...refunds, ...external]) {
      _id(e, 'id');
      _text(e, 'state');
      _positiveMoney(e, 'amount_minor');
      if (_currency(e) != currency ||
          !charges.any((c) => c.id == e['charge_id'])) {
        throw Problem.contract;
      }
    }
    for (final e in credits) {
      if (e['invoice_id'] != id ||
          e['state'] != 'ISSUED' ||
          e['refund_needed'] is! bool) {
        throw Problem.contract;
      }
      _text(e, 'number');
    }
    for (final e in refunds) {
      ClientMandate.date(_text(e, 'checked_at'));
    }
    for (final e in external) {
      _revision(e, 'version');
      _text(e, 'reference');
      _text(e, 'method');
      _digest(e, 'sha256');
      _id(e, 'media_id');
      ClientMandate.date(_text(e, 'paid_on'));
    }
  }
  final Map<String, dynamic> raw;
  final String id, number, state, currency;
  final int total;
  final List<Map<String, dynamic>> lines, schedule, credits, refunds, external;
  late final List<InvoiceCharge> charges;
}

class InvoiceCharge {
  InvoiceCharge(this.raw, IssuedInvoice i)
    : id = _id(raw, 'id'),
      version = _revision(raw, 'version'),
      digest = _digest(raw, 'digest'),
      state = _text(raw, 'state'),
      amount = _positiveMoney(raw, 'amount_minor') {
    if (_id(raw, 'invoice_id') != i.id ||
        _id(raw, 'mandate_id') != i.raw['mandate_id'] ||
        _currency(raw) != i.currency) {
      throw Problem.contract;
    }
    _revision(raw, 'sequence');
    _text(raw, 'label');
    _text(raw, 'component');
    ClientMandate.date(_text(raw, 'due_on'));
    for (final name in [
      'net_minor',
      'released_minor',
      'reserved_minor',
      'paid_out_minor',
      'refunded_minor',
    ]) {
      _positiveMoney(raw, name);
    }
    for (final name in ['approved_at', 'disputed_at', 'checked_at']) {
      if (raw[name] != null) {
        ClientMandate.date(_text(raw, name));
      }
    }
    if (raw['intent_id'] != null) {
      _id(raw, 'intent_id');
    }
  }
  final Map<String, dynamic> raw;
  final String id, digest, state;
  final int amount, version;
  bool get disputed => raw['disputed_at'] != null;
  bool get uncertain => state == 'UNKNOWN' || state == 'COLLECTING';
  bool same(InvoiceCharge other) =>
      other.id == id &&
      other.digest == digest &&
      other.amount == amount &&
      other.raw['currency'] == raw['currency'];
  bool allows(BillingChoice c) => switch (c) {
    BillingChoice.approve => state == 'PROPOSED' && !disputed,
    BillingChoice.decline => state == 'PROPOSED',
    BillingChoice.dispute =>
      !['FAILED', 'CANCELLED'].contains(state) && !disputed,
    BillingChoice.withdraw =>
      !['FAILED', 'CANCELLED'].contains(state) && disputed,
    BillingChoice.confirm =>
      ['APPROVED', 'PROPOSED'].contains(state) && !disputed,
    BillingChoice.reject => true,
    BillingChoice.sync => uncertain,
  };
}

enum BillingChoice {
  approve('Approve charge', 'Charge approval'),
  decline('Decline charge', 'Charge rejection'),
  dispute('Dispute charge', 'Charge dispute'),
  withdraw('Withdraw dispute', 'Dispute withdrawal'),
  confirm('Confirm prior payment', 'External payment'),
  reject('Reject record', 'Record rejection'),
  sync('Check collection', 'Payment status check');

  const BillingChoice(this.label, this.title);
  final String label, title;
  bool get external => this == confirm || this == reject;
  bool get contest => this == dispute || this == withdraw;
  int get min => contest
      ? 5
      : this == decline || this == reject
      ? 1
      : 0;
  int get max => contest
      ? 2000
      : external
      ? 500
      : 1000;
}

extension ProfessionalBilling on Gateway {
  Future<OwnerPage<IssuedInvoice>> invoices(
    Session s,
    Workspace ws,
    ClientMandate m,
    String? cursor,
  ) async {
    final raw = await _request(
      '${_professionalPath(s, ws)}/mandates/${m.id}/invoices',
      method: 'GET',
      bearer: s.accessToken,
      filters: {'limit': 20, 'cursor': ?cursor},
    );
    final rows = _leaseList(
      raw['items'],
    ).map((v) => IssuedInvoice(v, m.id)).toList();
    final next = raw['next_cursor'];
    if (rows.length > 20 ||
        next != null &&
            (next is! String ||
                next.isEmpty ||
                next.length > 512 ||
                next == cursor)) {
      throw Problem.contract;
    }
    return (rows: rows, next: next as String?);
  }

  Future<IssuedInvoice> invoice(
    Session s,
    Workspace ws,
    ClientMandate m,
    String id,
  ) async {
    if (!uuidV7.hasMatch(id)) {
      throw Problem.invalid;
    }
    final result = IssuedInvoice(
      await _request(
        '${_professionalPath(s, ws)}/invoices/$id',
        method: 'GET',
        bearer: s.accessToken,
      ),
      m.id,
      detail: true,
    );
    if (result.id != id) {
      throw Problem.contract;
    }
    return result;
  }

  Future<InvoiceCharge> invoiceCharge(
    Session s,
    Workspace ws,
    IssuedInvoice i,
    String id,
  ) async {
    final row = i.charges.where((x) => x.id == id).firstOrNull;
    if (row == null) {
      throw Problem.invalid;
    }
    final c = InvoiceCharge(
      await _request(
        '${_professionalPath(s, ws)}/charges/$id',
        method: 'GET',
        bearer: s.accessToken,
      ),
      i,
    );
    if (!c.same(row)) {
      throw Problem.conflict;
    }
    return c;
  }

  Future<String> updateInvoiceCharge(
    Session s,
    Workspace ws,
    ClientMandate m,
    IssuedInvoice i,
    InvoiceCharge row,
    BillingChoice choice,
    String intent,
    String reason, {
    Map<String, dynamic>? external,
    String? approvalId,
  }) async {
    if (m.id != i.raw['mandate_id'] ||
        !row.allows(choice) ||
        reason.trim().length < choice.min ||
        reason.length > choice.max ||
        choice.external != (external != null)) {
      throw Problem.invalid;
    }
    final c = await invoiceCharge(s, ws, i, row.id);
    if (!row.same(c) || c.version != row.version || !c.allows(choice)) {
      throw Problem.conflict;
    }
    final root = _professionalPath(s, ws), path = '$root/charges/${c.id}';
    if (choice == BillingChoice.sync) {
      final r = await _request(
        '$path/sync-payment',
        key: intent,
        bearer: s.accessToken,
        body: {},
      );
      if (r['charge_id'] != c.id ||
          r['amount_minor'] != c.amount ||
          r['currency'] != i.currency) {
        throw Problem.contract;
      }
      return _text(r, 'state');
    }
    if (external != null) {
      final bill = await invoice(s, ws, m, i.id);
      final e = bill.external
          .where(
            (x) =>
                x['id'] == external['id'] &&
                x['version'] == external['version'] &&
                x['charge_id'] == c.id,
          )
          .firstOrNull;
      if (e == null ||
          e['amount_minor'] != c.amount ||
          e['state'] != 'RECORDED') {
        throw Problem.conflict;
      }
      final approve = choice == BillingChoice.confirm;
      final r = await _request(
        '$root/external-payments/${e["id"]}/confirm',
        key: intent,
        bearer: s.accessToken,
        body: {'approve': approve, 'version': e['version'], 'reason': reason},
      );
      if (r['id'] != e['id'] ||
          r['charge_id'] != c.id ||
          r['state'] != (approve ? 'CONFIRMED' : 'REJECTED') ||
          r['amount_minor'] != c.amount ||
          r['currency'] != i.currency) {
        throw Problem.contract;
      }
      return _text(r, 'state');
    }
    final open = choice == BillingChoice.dispute,
        approve = choice == BillingChoice.approve;
    if (approve && ws.kind == WorkspaceKind.business) {
      final grant = await companyReview(
        s,
        ws,
        c,
        CompanyChargeAction.read,
        reference: approvalId,
      );
      if (grant.state != 'APPROVED' ||
          !grant.deadline.isAfter(DateTime.now())) {
        throw Problem.conflict;
      }
    } else if (approvalId != null) {
      throw Problem.invalid;
    }
    final result = InvoiceCharge(
      await _request(
        '$path/${choice.contest ? "dispute" : "answer"}',
        key: intent,
        bearer: s.accessToken,
        body: {
          if (choice.contest)
            'open': open
          else ...{
            'digest': c.digest,
            'company_approval_id': ?approvalId,
            'approve': approve,
          },
          'reason': reason,
        },
      ),
      i,
    );
    if (!result.same(c) ||
        (choice.contest
            ? result.disputed != open
            : result.state != (approve ? 'APPROVED' : 'DECLINED'))) {
      throw Problem.contract;
    }
    return result.state;
  }
}
