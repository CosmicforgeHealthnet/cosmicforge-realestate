part of 'gateway.dart';

enum PaymentStep {
  payables('View approved payables', '/payables'),
  preview('Preview charge', '/preview'),
  authorize('Authorise charge', '/authorize'),
  status('Refresh charge', ''),
  checkout('Start or resume checkout', '/checkout'),
  external('Record external payment', '/external'),
  allocate('Allocate verified funds', '/allocate'),
  release('Release earnings', '/release'),
  refund('Check refund', '/refunds');

  const PaymentStep(this.title, this.path);
  final String title, path;
  bool get write => this != status && this != refund && this != payables;
}

class ProjectBilling {
  ProjectBilling(this.site, this.grant) {
    site.grant(grant);
    if (grant['state'] != 'APPROVED') {
      throw Problem.conflict;
    }
  }
  final ProjectSite site;
  final InboxRow grant;
  bool get company => site.access.member != null;
  bool canPay(InboxRow? charge) =>
      site.can(ProjectAction.propose) &&
      (!company ||
          charge == null ||
          charge['approved_payer_account_id'] == site.access.member!.actor);
  static bool digest(Object? v) => RegExp(r'^[a-f0-9]{64}$').hasMatch('$v');
  static int amount(InboxRow row, String field, {bool positive = false}) {
    final n = row[field];
    if (n is! int || n < (positive ? 1 : 0) || n > 9000000000000000) {
      throw Problem.contract;
    }
    return n;
  }

  static void payable(InboxRow row) {
    for (final field in [
      'reference_id',
      'request_id',
      'line_id',
      'payee_account_id',
      'payee_workspace_id',
    ]) {
      _id(row, field);
    }
    _text(row, 'category_key');
    amount(row, 'amount_minor', positive: true);
    if (!['MATERIAL', 'TRADE'].contains(row['kind']) ||
        row['currency'] != 'NGN' ||
        !digest(row['evidence_digest']) ||
        row['receipt_digest'] != null && !digest(row['receipt_digest']) ||
        (row['kind'] == 'MATERIAL') != (row['invoice_id'] != null)) {
      throw Problem.contract;
    }
    if (row['invoice_id'] != null) {
      _id(row, 'invoice_id');
    }
  }

  static void terms(InboxRow row) {
    for (final field in ['charge_id', 'policy_id', 'payer_wallet_id']) {
      _id(row, field);
    }
    final total = amount(row, 'amount_minor', positive: true),
        tax = amount(row, 'tax_minor'),
        fee = amount(row, 'fee_minor');
    if (!['IN_APP', 'EXTERNAL'].contains(row['mode']) ||
        ![
          'DEPOSIT',
          'INSTALLMENT',
          'MILESTONE',
          'FINAL',
        ].contains(row['phase']) ||
        row['requires_custody'] is! bool ||
        total <= fee + tax ||
        row['phase'] == 'DEPOSIT' &&
            (fee + tax != 0 || row['mode'] == 'EXTERNAL') ||
        row['mode'] == 'EXTERNAL' && fee != 0 ||
        utf8.encode(_text(row, 'policy_version')).length > 100 ||
        DateTime.tryParse(_text(row, 'expires_at')) == null) {
      throw Problem.contract;
    }
  }

  void charge(InboxRow c, {bool preview = false}) {
    terms(c);
    final p = _object(c['payable']);
    payable(p);
    _id(c, 'approved_payer_account_id');
    _id(c, 'sponsor_id');
    if (c['source_domain'] != grant['source_domain'] ||
        c['project_id'] != grant['project_id'] ||
        c['contract_id'] != grant['contract_id'] ||
        c['property_id'] != site.place.source ||
        c['grant_id'] != grant['id'] ||
        !digest(c['schedule_digest']) ||
        c['sponsor_id'] !=
            (site.access.member?.org ?? c['approved_payer_account_id']) ||
        c['amount_minor'] > p['amount_minor'] ||
        c['phase'] == 'FINAL' && !digest(c['handover_digest']) ||
        ['FINAL', 'MILESTONE'].contains(c['phase']) &&
            !digest(p['receipt_digest'])) {
      throw Problem.contract;
    }
    if (preview) {
      if (c['approval_id'] != '00000000-0000-0000-0000-000000000000' ||
          c['digest'] != '') {
        throw Problem.contract;
      }
    } else {
      _id(c, 'approval_id');
      if (!digest(c['digest'])) {
        throw Problem.contract;
      }
    }
  }

  void receipt(InboxRow r, InboxRow c) {
    if (r['intent_id'] != '00000000-0000-0000-0000-000000000000') {
      _id(r, 'intent_id');
    }
    if (r['collection_state'] is! String ||
        r['settlement_state'] is! String ||
        r['funding_confirmed'] is! bool ||
        r['remedy_review_required'] is! bool) {
      throw Problem.contract;
    }
    for (final name in [
      'refunded_minor',
      'reversed_minor',
      'refund_pending_minor',
    ]) {
      if (amount(r, name) > c['amount_minor']) {
        throw Problem.contract;
      }
    }
    if (r['allocation'] != null) {
      final a = _object(r['allocation']);
      _id(a, 'allocation_id');
      _revision(a, 'version');
      if (a['quote_id'] != c['charge_id'] ||
          a['policy_id'] != c['policy_id'] ||
          a['intent_id'] != r['intent_id']) {
        throw Problem.contract;
      }
      for (final l in _leaseList(a['lines'])) {
        _id(l, 'line_id');
        _text(l, 'kind');
        if (amount(l, 'released_minor') > amount(l, 'amount_minor')) {
          throw Problem.contract;
        }
      }
    }
  }

  Set<PaymentStep> choices(InboxRow s) {
    final c = _object(s['charge']), r = s['payment'];
    if (!canPay(c)) {
      return {};
    }
    final current = DateTime.parse(c['expires_at']).isAfter(DateTime.now());
    final clean =
        r != null &&
        r['remedy_review_required'] == false &&
        r['refunded_minor'] == 0 &&
        r['reversed_minor'] == 0 &&
        r['refund_pending_minor'] == 0;
    final verified =
        clean &&
        r['collection_state'] == 'VERIFIED_SUCCESS' &&
        r['funding_confirmed'] == true;
    if (c['mode'] == 'EXTERNAL') {
      return {if (current && r == null) PaymentStep.external};
    }
    return {
      if (current &&
          (r == null ||
              clean &&
                  r['funding_confirmed'] == false &&
                  r['collection_state'] != 'VERIFIED_SUCCESS'))
        PaymentStep.checkout,
      if (verified && r['allocation'] == null) PaymentStep.allocate,
      if (verified &&
          r['settlement_state'] == 'SETTLED' &&
          c['phase'] != 'DEPOSIT' &&
          r['allocation'] != null &&
          _leaseList(r['allocation']['lines']).any(
            (l) =>
                l['kind'] == 'BENEFICIARY' &&
                l['component_ref'] == 'payee' &&
                l['released_minor'] == 0,
          ))
        PaymentStep.release,
    };
  }
}

extension ProjectPaymentGateway on Gateway {
  Future<InboxRow> projectBilling(
    Session s,
    ProjectBilling b,
    PaymentStep step, {
    String? intent,
    InboxRow? proposal,
    InboxRow? prior,
    String? chargeId,
    String? approval,
    String? refund,
    String? provider,
    String? external,
  }) async {
    final site = b.site;
    final root =
        '${site.root(s, step.write ? ProjectAction.propose : ProjectAction.read)}/${b.grant["id"]}/payments';
    if (step.write && !uuidV7.hasMatch(intent ?? '')) {
      throw Problem.invalid;
    }
    Future<InboxRow> send(String path, [InboxRow? body]) => _request(
      root + path,
      bearer: s.accessToken,
      method: body == null ? 'GET' : 'POST',
      body: body,
      key: body == null ? null : intent,
      canonicalProperty: site.place.canonical,
      requireCanonicalHeader: true,
    );
    if (step == PaymentStep.payables) {
      final row = await send('/payables');
      final items = row['items'] == null
          ? <InboxRow>[]
          : _leaseList(row['items']);
      final ids = <String>{};
      for (final item in items) {
        ProjectBilling.payable(item);
        if (!ids.add(item['reference_id'])) {
          throw Problem.contract;
        }
      }
      return {'items': items};
    }
    if (step == PaymentStep.preview || step == PaymentStep.authorize) {
      if (proposal == null) {
        throw Problem.invalid;
      }
      ProjectBilling.terms(proposal);
      final expiry = DateTime.parse(proposal['expires_at']);
      final now = DateTime.now();
      if (!expiry.isAfter(now) ||
          expiry.isAfter(now.add(const Duration(hours: 24))) ||
          expiry.isAfter(DateTime.parse(b.grant['expires_at']))) {
        throw Problem.invalid;
      }
      final auth = step == PaymentStep.authorize;
      final body = <String, dynamic>{
        for (final k in [
          'charge_id',
          'payer_wallet_id',
          'reference_id',
          'policy_id',
          'policy_version',
          'phase',
          'mode',
          'amount_minor',
          'tax_minor',
          'fee_minor',
          'requires_custody',
          'expires_at',
        ])
          k: proposal[k],
      };
      _id(body, 'reference_id');
      bool matches(InboxRow c) => body.entries.every(
        (e) => e.key == 'reference_id'
            ? e.value == c['payable']['reference_id']
            : e.key == 'expires_at'
            ? DateTime.parse(c['expires_at']).isAtSameMomentAs(expiry)
            : c[e.key] == e.value,
      );
      if (auth) {
        if (prior == null ||
            !ProjectBilling.digest(prior['approval_digest']) ||
            b.company != (approval != null) ||
            approval != null && !uuidV7.hasMatch(approval)) {
          throw Problem.invalid;
        }
        final c = _object(prior['charge']);
        b.charge(c, preview: true);
        if (!matches(c) || !b.canPay(c)) {
          throw Problem.conflict;
        }
      }
      final row = await send(step.path, {
        ...body,
        if (auth) 'approval_digest': prior!['approval_digest'],
        if (auth && b.company) 'approval_id': approval,
      });
      final c = auth ? row : _object(row['charge']);
      b.charge(c, preview: !auth);
      if (!matches(c) || !b.canPay(c)) {
        throw Problem.conflict;
      }
      if (auth) {
        if (c['approval_id'] != (approval ?? c['charge_id'])) {
          throw Problem.contract;
        }
        return {'charge': c, 'state': 'AUTHORIZED'};
      }
      if (!ProjectBilling.digest(row['approval_digest'])) {
        throw Problem.contract;
      }
      if (b.company) {
        final op = _object(row['operation']);
        _text(row, 'approval_action');
        _id(op, 'budget_id');
        _revision(op, 'budget_line_no');
        if (op['charge_id'] != c['charge_id'] ||
            op['digest'] != row['approval_digest'] ||
            op['decision'] != 'PAY_PROJECT_CHARGE' ||
            op['project_authorization_id'] != c['grant_id']) {
          throw Problem.contract;
        }
      }
      return row;
    }
    if (!uuidV7.hasMatch(chargeId ?? '')) {
      throw Problem.invalid;
    }
    final path = '/$chargeId';
    Future<InboxRow> read() async {
      final row = await send(path), c = _object(row['charge']);
      b.charge(c);
      if (c['charge_id'] != chargeId ||
          (row['payment'] == null) != (row['state'] == 'AUTHORIZED')) {
        throw Problem.contract;
      }
      if (row['payment'] != null) {
        b.receipt(_object(row['payment']), c);
      }
      return row;
    }

    final status = await read();
    if (step == PaymentStep.status) {
      return status;
    }
    final c = _object(status['charge']), r = status['payment'];
    if (step == PaymentStep.refund) {
      if (!uuidV7.hasMatch(refund ?? '') || r == null) {
        throw Problem.invalid;
      }
      final out = await send('$path/refunds/$refund');
      _id(out, 'case_id');
      _text(out, 'state');
      ProjectBilling.amount(out, 'amount_minor', positive: true);
      b.receipt(_object(out['receipt']), c);
      if (out['refund_id'] != refund ||
          out['currency'] != 'NGN' ||
          out['receipt']['intent_id'] != r['intent_id']) {
        throw Problem.contract;
      }
      return out;
    }
    if (!b.choices(status).contains(step) ||
        prior?['charge']?['digest'] != c['digest']) {
      throw Problem.conflict;
    }
    if (step == PaymentStep.external) {
      if (!uuidV7.hasMatch(provider ?? '') ||
          external == null ||
          external.trim().length < 3 ||
          utf8.encode(external).length > 160) {
        throw Problem.invalid;
      }
      await send(path + step.path, {
        'provider_account_id': provider,
        'reference': external,
      });
      return read();
    }
    final out = await send(path + step.path, {});
    if (step == PaymentStep.checkout) {
      _id(out, 'intent_id');
      _text(out, 'state');
      if (out['wallet_id'] != c['payer_wallet_id'] ||
          out['currency'] != 'NGN' ||
          out['amount_minor'] != c['amount_minor'] ||
          r != null &&
              r['intent_id'] != '00000000-0000-0000-0000-000000000000' &&
              out['intent_id'] != r['intent_id']) {
        throw Problem.contract;
      }
      if (out['checkout_url'] != null) {
        final u = Uri.tryParse(_text(out, 'checkout_url'));
        if (u == null ||
            u.scheme != 'https' ||
            u.host.isEmpty ||
            u.userInfo.isNotEmpty ||
            u.hasFragment) {
          throw Problem.contract;
        }
      }
      return out;
    }
    b.receipt(out, c);
    if (out['intent_id'] != r['intent_id']) {
      throw Problem.contract;
    }
    return {'charge': c, 'payment': out};
  }
}
