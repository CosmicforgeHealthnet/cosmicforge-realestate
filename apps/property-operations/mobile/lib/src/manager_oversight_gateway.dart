part of 'gateway.dart';

const _managerBase = '/api/v1/owner';
const managerIssues = [
  'SERVICE_QUALITY',
  'CONDUCT',
  'FINANCIAL',
  'SAFETY',
  'DATA_PRIVACY',
  'OTHER',
];
const reportResponses = ['COMMENT', 'ACKNOWLEDGEMENT', 'ESCALATION'];
bool canDisputeManagerFee(String state) => ![
  'SETTLED',
  'FAILED',
  'REVERSED',
  'REFUNDED',
  'CANCELLED',
  'DISPUTED',
].contains(state);
bool canPayManagerFee(InboxRow invoice) {
  final fee = _object(invoice['obligation']);
  return invoice['beneficiary'] != null &&
      invoice['payable'] == true &&
      fee['amount_minor'] > 0 &&
      ['DUE', 'FAILED', 'OVERDUE'].contains(fee['state']) &&
      !_leaseList(invoice['payments'] ?? []).any(
        (p) =>
            ['CHECKOUT_PENDING', 'COLLECTED', 'ALLOCATED'].contains(p['state']),
      );
}

Uri managerURL(String value) {
  final u = Uri.tryParse(value);
  if (u == null ||
      u.host.isEmpty ||
      u.scheme != 'https' ||
      u.userInfo.isNotEmpty ||
      u.hasFragment) {
    throw Problem.contract;
  }
  return u;
}

InboxRow _managerReport(InboxRow r, String property, {String? id}) {
  if (_id(r, 'property_id') != property ||
      id != null && _id(r, 'id') != id ||
      !['SUBMITTED', 'ACKNOWLEDGED', 'ESCALATED'].contains(r['state'])) {
    throw Problem.contract;
  }
  _id(r, 'id');
  _revision(r, 'version');
  for (final k in ['kind', 'freshness', 'content_digest']) {
    _text(r, k);
  }
  for (final k in ['window_start', 'window_end', 'submitted_at']) {
    DateTime.parse(_text(r, k));
  }
  if (r['summary'] is! String ||
      r['evidence_media'] != null && r['evidence_media'] is! List) {
    throw Problem.contract;
  }
  for (final c in _leaseList(r['comments'] ?? [])) {
    _text(c, 'body');
    _text(c, 'author_party');
    _text(c, 'kind');
    DateTime.parse(_text(c, 'created_at'));
  }
  return r;
}

InboxRow _managerFee(InboxRow f, String agreement, {String? id}) {
  if (_id(f, 'agreement_id') != agreement ||
      id != null && _id(f, 'id') != id ||
      !_validLimit(f['amount_minor'])) {
    throw Problem.contract;
  }
  _id(f, 'id');
  _id(f, 'agreement_version_id');
  _revision(f, 'version');
  _text(f, 'state');
  _text(f, 'charge_type');
  _currency(f);
  for (final k in ['period_start', 'period_end', 'due_on']) {
    DateTime.parse(_text(f, k));
  }
  return f;
}

InboxRow _feeCollection(InboxRow p, InboxRow f) {
  if (_id(p, 'agreement_id') != f['agreement_id'] ||
      _id(p, 'obligation_id') != f['id'] ||
      p['amount_minor'] != f['amount_minor'] ||
      _currency(p) != f['currency']) {
    throw Problem.contract;
  }
  _id(p, 'id');
  _id(p, 'intent_id');
  _text(p, 'state');
  DateTime.parse(_text(p, 'created_at'));
  if (p['checkout_url'] != null) {
    managerURL(_text(p, 'checkout_url'));
  }
  return p;
}

enum ManagerFeeChoice { approve, reject, dispute, checkout }

extension ManagerReviewApi on Gateway {
  Future<InboxRow> managerFeedback(
    Session s,
    Workspace w,
    String assignment,
    String key, {
    int? score,
    String? category,
    required String body,
  }) async {
    final rating = score != null;
    if (!uuidV7.hasMatch(assignment) ||
        (rating
            ? (score < 1 || score > 5 || body.length > 2000)
            : (!managerIssues.contains(category) ||
                  body.trim().length < 10 ||
                  body.length > 4000))) {
      throw Problem.invalid;
    }
    final result = await _request(
      '$_managerBase/manager-assignments/$assignment/${rating ? "rating" : "complaints"}',
      key: key,
      bearer: await _titleToken(s, w),
      body: rating
          ? {'score': score, 'comment': body.trim()}
          : {'category': category, 'description': body.trim()},
    );
    _id(result, 'id');
    if (rating
        ? (result['score'] != score || result['state'] != 'PUBLISHED')
        : (result['category'] != category || result['state'] != 'OPEN')) {
      throw Problem.contract;
    }
    return result;
  }

  Future<List<InboxRow>> managerReports(
    Session s,
    Workspace w,
    String property,
  ) async {
    if (!uuidV7.hasMatch(property)) {
      throw Problem.invalid;
    }
    final r = await _request(
      '$_managerBase/properties/$property/manager-reports',
      method: 'GET',
      bearer: await _titleToken(s, w),
    );
    return _leaseList(
      r['items'],
    ).map((v) => _managerReport(v, property)).toList();
  }

  Future<InboxRow> reportForOwner(
    Session s,
    Workspace w,
    String property,
    String id,
  ) async {
    if (!uuidV7.hasMatch(property) || !uuidV7.hasMatch(id)) {
      throw Problem.invalid;
    }
    final r = await _request(
      '$_managerBase/properties/$property/manager-reports/$id',
      method: 'GET',
      bearer: await _titleToken(s, w),
    );
    return _managerReport(r, property, id: id);
  }

  Future<InboxRow> managerReportAction(
    Session s,
    Workspace w,
    InboxRow r, {
    String? key,
    String? kind,
    String body = '',
  }) async {
    final property = _id(r, 'property_id'), id = _id(r, 'id');
    final current = await reportForOwner(s, w, property, id);
    if (current['version'] != r['version'] ||
        current['content_digest'] != r['content_digest']) {
      throw Problem.conflict;
    }
    final path = '$_managerBase/properties/$property/manager-reports/$id';
    if (kind == null) {
      final result = await _request(
        '$path/document',
        method: 'GET',
        bearer: await _titleToken(s, w),
      );
      final download = _object(result['download']);
      if (_id(result, 'report_id') != id ||
          result['state'] != 'READY' ||
          _id(download, 'media_id') != result['media_id'] ||
          download['method'] != 'GET' ||
          !DateTime.parse(
            _text(download, 'expires_at'),
          ).isAfter(DateTime.now())) {
        throw Problem.contract;
      }
      managerURL(_text(download, 'url'));
      return download;
    }
    if (key == null ||
        body.trim().isEmpty ||
        body.length > 4000 ||
        !reportResponses.contains(kind)) {
      throw Problem.invalid;
    }
    final result = _managerReport(
      await _request(
        '$path/comments',
        bearer: await _titleToken(s, w),
        key: key,
        body: {'body': body.trim(), 'kind': kind},
      ),
      property,
      id: id,
    );
    if (result['content_digest'] != r['content_digest'] ||
        !_leaseList(result['comments'] ?? []).any(
          (c) =>
              c['kind'] == kind &&
              c['author_party'] == 'OWNER' &&
              c['body'] == body.trim(),
        )) {
      throw Problem.contract;
    }
    return result;
  }

  Future<List<InboxRow>> managerFees(
    Session s,
    Workspace w,
    String agreement,
  ) async {
    if (!uuidV7.hasMatch(agreement)) {
      throw Problem.invalid;
    }
    final r = await _request(
      '$_managerBase/manager-agreements/$agreement/fees',
      method: 'GET',
      bearer: await _titleToken(s, w),
    );
    return _leaseList(
      r['items'],
    ).map((v) => _managerFee(v, agreement)).toList();
  }

  Future<InboxRow> managerInvoice(
    Session s,
    Workspace w,
    String agreement,
    String id,
  ) async {
    if (!uuidV7.hasMatch(agreement) || !uuidV7.hasMatch(id)) {
      throw Problem.invalid;
    }
    final r = await _request(
      '$_managerBase/manager-fees/$id',
      method: 'GET',
      bearer: await _titleToken(s, w),
    );
    final f = _managerFee(_object(r['obligation']), agreement, id: id);
    _text(r, 'component_ref');
    if (r['payable'] is! bool) {
      throw Problem.contract;
    }
    if (r['beneficiary'] != null) {
      final b = _object(r['beneficiary']);
      _id(b, 'account_id');
      _id(b, 'wallet_id');
      _text(b, 'role');
    }
    for (final p in _leaseList(r['payments'] ?? [])) {
      _feeCollection(p, f);
    }
    return r;
  }

  Future<InboxRow> managerFeeDecision(
    Session s,
    Workspace w,
    InboxRow before,
    ManagerFeeChoice op,
    String key,
    String input,
  ) async {
    final prior = _object(before['obligation']),
        agreement = _id(prior, 'agreement_id'),
        id = _id(prior, 'id');
    final invoice = await managerInvoice(s, w, agreement, id);
    final f = _object(invoice['obligation']);
    if ([
      'version',
      'amount_minor',
      'agreement_version_id',
      'currency',
      'state',
    ].any((k) => prior[k] != f[k])) {
      throw Problem.conflict;
    }
    final path = '$_managerBase/manager-fees/$id';
    Future<InboxRow> send(String action, InboxRow body) async => _request(
      '$path/$action',
      key: key,
      bearer: await _titleToken(s, w),
      body: body,
    );
    final v = input.trim();
    if (op == ManagerFeeChoice.checkout) {
      if (!canPayManagerFee(invoice) ||
          invoice['beneficiary']['account_id'] !=
              before['beneficiary']?['account_id'] ||
          invoice['beneficiary']['wallet_id'] !=
              before['beneficiary']?['wallet_id']) {
        throw Problem.conflict;
      }
      if (v.length > 254 ||
          !RegExp(r'^[^\s@]+@[^\s@]+\.[^\s@]+$').hasMatch(v)) {
        throw Problem.invalid;
      }
      return _feeCollection(await send('checkout', {'payer_email': v}), f);
    }
    final dispute = op == ManagerFeeChoice.dispute,
        approve = op == ManagerFeeChoice.approve;
    if (dispute
        ? !canDisputeManagerFee(f['state'])
        : f['state'] != 'AWAITING_APPROVAL') {
      throw Problem.conflict;
    }
    if (dispute
        ? (v.length < 3 || v.length > 500)
        : v.isNotEmpty && !RegExp(r'^[A-Z][A-Z0-9_]{1,63}$').hasMatch(v)) {
      throw Problem.invalid;
    }
    final r = _managerFee(
      dispute
          ? await send('dispute', {'reason': v})
          : await send('service-decision', {
              'decision': approve ? 'APPROVE' : 'REJECT',
              if (v.isNotEmpty) 'reason_code': v,
            }),
      agreement,
      id: id,
    );
    if (r['state'] !=
            (dispute
                ? 'DISPUTED'
                : approve
                ? 'DUE'
                : 'CANCELLED') ||
        r['amount_minor'] != f['amount_minor'] ||
        r['currency'] != f['currency']) {
      throw Problem.contract;
    }
    return r;
  }
}
