part of 'gateway.dart';

enum ProposalAction {
  clarify('Send clarification'),
  withdraw('Withdraw request'),
  waive('Consent to disclosure'),
  accept('Accept quote'),
  decline('Decline quote');

  const ProposalAction(this.label);
  final String label;
}

class IssuedProposal {
  IssuedProposal(this.raw, String request)
    : id = _id(raw, 'id'),
      state = _text(raw, 'state'),
      digest = _text(raw, 'digest'),
      currency = _currency(raw),
      amount = _integer(raw, 'amount_minor'),
      lines = _leaseList(raw['lines']),
      deliverables = Offering._strings(raw['deliverables']) {
    if (state == 'DRAFT' ||
        _id(raw, 'request_id') != request ||
        digest.length != 64 ||
        amount < 0 ||
        lines.isEmpty) {
      throw Problem.contract;
    }
    _revision(raw, 'revision');
    for (final key in ['expense_cap_minor', 'no_show_fee_minor']) {
      if (_integer(raw, key) < 0) throw Problem.contract;
    }
    for (final key in [
      'basis',
      'assumptions',
      'reliance',
      'exclusions',
      'expense_policy',
      'cancellation_terms',
    ]) {
      if (raw[key] is! String) throw Problem.contract;
    }
    for (final key in [
      'valid_until',
      'ends_on',
      if (raw['starts_on'] != null) 'starts_on',
    ]) {
      if (DateTime.tryParse(_text(raw, key)) == null) throw Problem.contract;
    }
    for (final line in lines) {
      for (final name in ['description', 'code', 'component']) {
        _text(line, name);
      }
      if (_integer(line, 'amount_minor') < 0 ||
          _integer(line, 'rate_minor') < 0) {
        throw Problem.contract;
      }
    }
  }
  final String state, id, digest, currency;
  final int amount;
  final Map<String, dynamic> raw;
  final List<Map<String, dynamic>> lines;
  final List<String> deliverables;
}

class ProposalReview {
  ProposalReview(this.raw, String expected)
    : request = QuoteRequest(raw),
      quotes = _leaseList(
        raw['quotes'] ?? [],
      ).map((q) => IssuedProposal(q, expected)).toList(),
      messages = _leaseList(raw['messages'] ?? []) {
    if (request.id != expected) throw Problem.contract;
    for (final m in messages) {
      if (_id(m, 'request_id') != expected ||
          DateTime.tryParse(_text(m, 'created_at')) == null) {
        throw Problem.contract;
      }
      _text(m, 'side');
      _text(m, 'body');
    }
    for (final key in ['mandate_id', 'property_ref']) {
      if (raw[key] != null) _id(raw, key);
    }
  }
  final QuoteRequest request;
  final Map<String, dynamic> raw;
  final List<IssuedProposal> quotes;
  final List<Map<String, dynamic>> messages;
  bool get open => const ['OPEN', 'QUOTED'].contains(request.state);
}

class ConflictNotice {
  ConflictNotice(this.raw, this.request)
    : id = _id(raw, 'id'),
      outcome = _text(raw, 'outcome'),
      digest = _text(raw, 'digest'),
      statement = _text(raw, 'statement'),
      parties = _leaseList(raw['parties'] ?? []),
      interests = _leaseList(raw['interests'] ?? []),
      findings = _leaseList(raw['findings'] ?? []) {
    if (_id(raw, 'request_id') != request || digest.length != 64) {
      throw Problem.contract;
    }
    for (final x in parties) {
      _text(x, 'name');
      _text(x, 'relationship');
    }
    for (final x in [...interests, ...findings]) {
      _text(x, 'code');
      _text(x, 'detail');
    }
    if (findings.any((f) => f['waivable'] is! bool)) throw Problem.contract;
  }
  final Map<String, dynamic> raw;
  final String id, request, outcome, digest, statement;
  final List<Map<String, dynamic>> parties, interests, findings;
  bool get waivable =>
      outcome == 'WAIVER_REQUIRED' &&
      findings.every((f) => f['waivable'] == true);
}

extension ProposalGateway on Gateway {
  Future<ProposalReview> reviewRequest(
    Session session,
    Workspace workspace,
    String id,
  ) async {
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final root = _professionalPath(session, workspace);
    return ProposalReview(
      await _request(
        '$root/requests/$id',
        method: 'GET',
        bearer: session.accessToken,
      ),
      id,
    );
  }

  Future<ConflictNotice> readDisclosure(
    Session session,
    Workspace workspace,
    String id,
  ) async {
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final root = _professionalPath(session, workspace);
    return ConflictNotice(
      await _request(
        '$root/requests/$id/conflict',
        method: 'GET',
        bearer: session.accessToken,
      ),
      id,
    );
  }

  Future<String> replyToRequest(
    Session s,
    Workspace workspace,
    ProposalReview item,
    ProposalAction action,
    Map<String, dynamic> input,
    String intent, {
    IssuedProposal? quote,
    ConflictNotice? notice,
  }) async {
    final root = _professionalPath(s, workspace);
    final id = item.request.id;
    if (!item.open || !uuidV7.hasMatch(intent)) throw Problem.invalid;
    final form = Map<String, dynamic>.of(input);
    String path = '$root/requests/$id';
    switch (action) {
      case ProposalAction.clarify:
        path += '/messages';
      case ProposalAction.withdraw:
        path += '/withdraw';
      case ProposalAction.waive:
        if (notice == null || notice.request != id || !notice.waivable) {
          throw Problem.invalid;
        }
        final current = await readDisclosure(s, workspace, id);
        if (!current.waivable ||
            current.id != notice.id ||
            current.digest != notice.digest) {
          throw Problem.conflict;
        }
        form['digest'] = notice.digest;
        path += '/conflict/waive';
      case ProposalAction.accept:
      case ProposalAction.decline:
        if (quote == null ||
            !item.quotes.contains(quote) ||
            quote.state != 'ISSUED') {
          throw Problem.invalid;
        }
        final latest = await reviewRequest(s, workspace, id);
        if (latest.request.state != 'QUOTED' ||
            !latest.quotes.any(
              (q) =>
                  q.id == quote.id &&
                  q.digest == quote.digest &&
                  q.state == 'ISSUED',
            )) {
          throw Problem.conflict;
        }
        if (action == ProposalAction.accept) {
          if (!const ['CLEAR', 'WAIVED'].contains(latest.raw['conflict']) ||
              latest.raw['conflict'] != item.raw['conflict']) {
            throw Problem.conflict;
          }
          form['digest'] = quote.digest;
        }
        path = '$root/quotes/${quote.id}/${action.name}';
    }
    final row = await _request(
      path,
      key: intent,
      body: form,
      bearer: s.accessToken,
    );
    final receipt = _id(row, 'id');
    switch (action) {
      case ProposalAction.accept:
        if (row['request_id'] != id ||
            row['quote_id'] != quote!.id ||
            row['state'] != 'PENDING' ||
            row['currency'] != quote.currency ||
            row['fee_minor'] != quote.amount ||
            row['terms_digest'] != quote.digest) {
          throw Problem.contract;
        }
      case ProposalAction.decline:
      case ProposalAction.withdraw:
        if (receipt != id ||
            row['state'] !=
                (action == ProposalAction.withdraw
                    ? 'WITHDRAWN'
                    : 'DECLINED')) {
          throw Problem.contract;
        }
      case ProposalAction.clarify:
        if (row['request_id'] != id || row['side'] != 'CLIENT') {
          throw Problem.contract;
        }
      case ProposalAction.waive:
        final accepted = ConflictNotice(row, id);
        if (accepted.id != notice!.id ||
            accepted.outcome != 'WAIVED' ||
            accepted.digest != notice.digest) {
          throw Problem.contract;
        }
    }
    return receipt;
  }
}
