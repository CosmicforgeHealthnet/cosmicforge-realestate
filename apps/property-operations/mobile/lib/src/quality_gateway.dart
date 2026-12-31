part of 'gateway.dart';

enum QualityAction {
  review('Review finished work'),
  withdrawReview('Withdraw review'),
  object('Object to hidden review'),
  complain('Open complaint'),
  appeal('Appeal dismissal'),
  accept('Accept proposal'),
  withdraw('Withdraw complaint'),
  escalate('Escalate complaint');

  const QualityAction(this.label);
  final String label;
  bool get resolution => this == accept || this == withdraw || this == escalate;
  bool get objection => this == appeal || this == object;
}

class ClientComplaint {
  ClientComplaint(this.raw)
    : id = _id(raw, 'id'),
      mandate = _id(raw, 'mandate_id'),
      state = _text(raw, 'state'),
      version = _revision(raw, 'version'),
      deadline = DateTime.parse(_text(raw, 'respond_by')).toLocal() {
    for (final k in ['kind', 'statement', 'wanted']) {
      _text(raw, k);
    }
    for (final k in ['response', 'proposal', 'resolution']) {
      if (raw[k] is! String) throw Problem.contract;
    }
    if (!categories.contains(raw['kind'])) throw Problem.contract;
  }
  static const categories = [
    'SERVICE',
    'DELAY',
    'BILLING',
    'CONDUCT',
    'CONFLICT_OF_INTEREST',
    'CONFIDENTIALITY',
    'REPORT_QUALITY',
    'OTHER',
  ];
  static const grounds = [
    'FACTUALLY_WRONG',
    'CONFIDENTIAL',
    'ABUSIVE',
    'NOT_A_CLIENT',
    'WRONG_DECISION',
    'NEW_EVIDENCE',
  ];
  static const ratings = [
    'communication',
    'timeliness',
    'clarity',
    'professionalism',
    'quality',
  ];
  final String id, mandate, state;
  final int version;
  final DateTime deadline;
  final Map<String, dynamic> raw;
  List<QualityAction> get choices => [
    if (state == 'ANSWERED' && raw['proposal'].trim().isNotEmpty)
      QualityAction.accept,
    if (state == 'ANSWERED' ||
        state == 'OPEN' && !deadline.isAfter(DateTime.now()))
      QualityAction.escalate,
    if (state == 'ANSWERED' || state == 'OPEN') QualityAction.withdraw,
    if (state == 'DISMISSED') QualityAction.appeal,
  ];
}

class QualityReceipt {
  QualityReceipt(
    Map<String, dynamic> result,
    QualityAction mode,
    String mandate, {
    ClientComplaint? selected,
  }) : id = _id(result, 'id'),
       state = _text(result, 'state') {
    if (mode.objection) {
      if (state != 'OPEN' ||
          result['side'] != 'CLIENT' ||
          result['subject_type'] !=
              (mode == QualityAction.appeal ? 'COMPLAINT' : 'REVIEW') ||
          selected != null && result['subject_id'] != selected.id) {
        throw Problem.contract;
      }
      message = 'Objection · Open · $id';
      return;
    }
    if (result['mandate_id'] != mandate) throw Problem.contract;
    if (mode == QualityAction.review || mode == QualityAction.withdrawReview) {
      if (state != (mode == QualityAction.review ? 'PUBLISHED' : 'WITHDRAWN') ||
          result['show_comment'] is! bool) {
        throw Problem.contract;
      }
      message =
          'Review · $state · Revision ${_revision(result, "revision")} · Comment ${result["show_comment"] ? "visible" : "private"}';
      return;
    }
    final record = ClientComplaint(result);
    final expected = switch (mode) {
      QualityAction.accept => 'RESOLVED',
      QualityAction.escalate => 'ESCALATED',
      QualityAction.withdraw => 'WITHDRAWN',
      _ => 'OPEN',
    };
    if (state != expected ||
        selected != null &&
            (selected.id != id || record.version <= selected.version)) {
      throw Problem.contract;
    }
    message =
        'Complaint · $state · $id${state == "OPEN" ? " · Response due ${record.deadline}" : ""}';
  }
  final String id, state;
  late final String message;
}

extension QualityGateway on Gateway {
  Future<OwnerPage<ClientComplaint>> complaints(
    Session s,
    Workspace ws,
    String? cursor,
  ) async {
    final data = await _request(
      '${_professionalPath(s, ws)}/complaints',
      method: 'GET',
      bearer: s.accessToken,
      filters: {'limit': 20, 'cursor': ?cursor},
    );
    final rows = _leaseList(data['items']).map(ClientComplaint.new).toList();
    final next = data['next_cursor'];
    if (rows.length > 20 ||
        next != null &&
            (next is! String ||
                next == cursor ||
                next.isEmpty ||
                next.length > 512)) {
      throw Problem.contract;
    }
    return (rows: rows, next: next as String?);
  }

  Future<QualityReceipt> qualityDecision(
    Session s,
    Workspace ws,
    QualityAction mode,
    String intent, {
    ClientComplaint? selected,
    String? cursor,
    ClientMandate? from,
    required String text,
    required String category,
    required String wanted,
    required Map<String, int> scores,
    required bool publish,
    required List<String> files,
  }) async {
    final path = _professionalPath(s, ws);
    final payload = <String, dynamic>{};
    final mandate = from?.id ?? selected?.mandate;
    if (mandate == null) throw Problem.invalid;
    if (mode.objection) {
      if (!ClientComplaint.grounds.contains(category) ||
          text.trim().length < 20 ||
          text.length > 3000) {
        throw Problem.invalid;
      }
      payload.addAll({'reason': category, 'statement': text.trim()});
    }
    String endpoint;
    if (mode.resolution || mode == QualityAction.appeal) {
      if (selected == null) throw Problem.invalid;
      final page = await complaints(s, ws, cursor);
      final current = page.rows
          .where(
            (c) =>
                c.id == selected.id &&
                c.version == selected.version &&
                c.mandate == mandate,
          )
          .singleOrNull;
      if (current == null || !current.choices.contains(mode)) {
        throw Problem.conflict;
      }
      if (mode.resolution) {
        if (text.length > 2000) throw Problem.invalid;
        payload.addAll({
          'version': selected.version,
          'action': mode.name.toUpperCase(),
          'note': mode == QualityAction.accept ? '' : text.trim(),
        });
      }
      endpoint =
          '/complaints/${selected.id}/${mode.resolution ? "settle" : "appeal"}';
    } else {
      final m = await readMandate(s, ws, mandate);
      if (m.raw['provider_accepted_at'] == null ||
          mode != QualityAction.complain && !m.ended) {
        throw Problem.conflict;
      }
      endpoint = '/mandates/$mandate/review';
      if (mode == QualityAction.complain) {
        endpoint = '/mandates/$mandate/complaints';
        if (!ClientComplaint.categories.contains(category) ||
            text.trim().length < 20 ||
            text.length > 5000 ||
            wanted.trim().length < 5 ||
            wanted.length > 1000 ||
            files.length > 30) {
          throw Problem.invalid;
        }
        if (files.isNotEmpty) {
          final list = await sharedDocuments(s, ws, mandate);
          if (!files.every((id) => list.any((v) => v.id == id && v.canOpen))) {
            throw Problem.conflict;
          }
        }
        payload.addAll({
          'kind': category,
          'statement': text.trim(),
          'wanted': wanted.trim(),
          'evidence_ids': files,
        });
      } else if (mode == QualityAction.review) {
        if (text.length > 2000 ||
            scores.length != 5 ||
            !ClientComplaint.ratings.every(
              (v) =>
                  scores.containsKey(v) && scores[v]! >= 1 && scores[v]! <= 5,
            )) {
          throw Problem.invalid;
        }
        payload.addAll({
          ...scores,
          'comment': text.trim(),
          'show_comment': publish,
        });
      } else {
        endpoint += mode == QualityAction.object ? '/object' : '/withdraw';
      }
    }
    return QualityReceipt(
      await _request(
        '$path$endpoint',
        key: intent,
        bearer: s.accessToken,
        body: payload,
      ),
      mode,
      mandate,
      selected: selected,
    );
  }
}
