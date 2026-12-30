part of 'gateway.dart';

enum MandateSection {
  escalations('Safety warnings'),
  approvals('Work approvals'),
  questions('Questions');

  const MandateSection(this.title);
  final String title;
}

enum MandateAction {
  ask('Ask a question', 'Send question'),
  reply('Answer question', 'Send answer'),
  read('Mark as read', 'Confirm read'),
  approve('Approve work', 'Confirm work approval'),
  decline('Decline work', 'Confirm decline');

  const MandateAction(this.label, this.confirm);
  final String label, confirm;
  bool get decision => this == approve || this == decline;
}

class MandateItem {
  MandateItem(this.section, this.raw, String mandate)
    : id = _id(raw, 'id'),
      state = _text(raw, 'state'),
      version = _revision(raw, 'version') {
    if (_id(raw, 'mandate_id') != mandate) {
      throw Problem.contract;
    }
    switch (section) {
      case MandateSection.questions:
        if (!['CLIENT', 'PROVIDER'].contains(raw['side'])) {
          throw Problem.contract;
        }
        if (raw['item_id'] != null) {
          _id(raw, 'item_id');
        }
        _text(raw, 'question');
        _optional(raw, 'answer');
      case MandateSection.approvals:
        _text(raw, 'title');
        _text(raw, 'subject_type');
        _id(raw, 'subject_id');
        _object(raw['detail']);
        if (!RegExp(r'^[0-9a-fA-F]{64}$').hasMatch(_text(raw, 'digest'))) {
          throw Problem.contract;
        }
        final n = _integer(raw, 'amount_minor');
        if (raw['currency'] != '' || n != 0) {
          _currency(raw);
        }
        _optional(raw, 'reason');
      case MandateSection.escalations:
        _text(raw, 'title');
        _text(raw, 'advice');
        _id(raw, 'case_id');
        _optional(raw, 'resolution');
    }
    for (final field in [
      'answered_at',
      'decided_at',
      'acknowledged_at',
      'resolved_at',
    ]) {
      if (raw[field] != null) {
        ClientMandate.date(_text(raw, field));
      }
    }
  }
  final MandateSection section;
  final Map<String, dynamic> raw;
  final String id, state;
  final int version;

  List<MandateAction> available(ClientMandate m) {
    if (m.id != raw['mandate_id']) {
      return [];
    }
    return switch (section) {
      MandateSection.questions =>
        state == 'OPEN' && raw['side'] == 'PROVIDER'
            ? [MandateAction.reply]
            : [],
      MandateSection.escalations => state == 'OPEN' ? [MandateAction.read] : [],
      MandateSection.approvals =>
        state == 'PENDING' && ['ACTIVE', 'PAUSED'].contains(m.state)
            ? [MandateAction.approve, MandateAction.decline]
            : [],
    };
  }
}

extension MandateRegisterGateway on Gateway {
  Future<OwnerPage<MandateItem>> mandateRegister(
    Session s,
    Workspace ws,
    ClientMandate m,
    MandateSection section,
    String? cursor,
  ) async {
    final path = '${_professionalPath(s, ws)}/mandates/${m.id}/${section.name}';
    final data = await _request(
      path,
      method: 'GET',
      bearer: s.accessToken,
      filters: {'limit': 20, 'cursor': ?cursor},
    );
    final rows = _leaseList(
      data['items'],
    ).map((v) => MandateItem(section, v, m.id)).toList();
    final next = data['next_cursor'];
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

  Future<MandateItem> respondOnMandate(
    Session s,
    Workspace ws,
    ClientMandate m,
    MandateSection section,
    MandateAction action,
    String intent,
    String text, {
    MandateItem? row,
    String? cursor,
  }) async {
    final root = _professionalPath(s, ws);
    final questions = '$root/mandates/${m.id}/questions';
    final message = text.trim();
    String route, to;
    Map<String, dynamic> body;
    if (action == MandateAction.ask) {
      if (row != null ||
          section != MandateSection.questions ||
          message.length < 5 ||
          message.length > 3000) {
        throw Problem.invalid;
      }
      route = questions;
      body = {'question': message};
      to = 'OPEN';
    } else {
      if (row == null ||
          row.section != section ||
          !row.available(m).contains(action)) {
        throw Problem.invalid;
      }
      final page = await mandateRegister(s, ws, m, section, cursor);
      if (!page.rows.any(
        (x) =>
            x.id == row.id &&
            x.version == row.version &&
            x.raw['digest'] == row.raw['digest'] &&
            x.available(m).contains(action),
      )) {
        throw Problem.conflict;
      }
      if (action == MandateAction.reply) {
        if (message.isEmpty || message.length > 5000) {
          throw Problem.invalid;
        }
        route = '$questions/${row.id}/answer';
        body = {'answer': message};
        to = 'ANSWERED';
      } else if (action == MandateAction.read) {
        route = '$root/escalations/${row.id}/acknowledge';
        body = {};
        to = 'ACKNOWLEDGED';
      } else {
        if (message.length > 1000) {
          throw Problem.invalid;
        }
        final approve = action == MandateAction.approve;
        route = '$root/approvals/${row.id}/decide';
        body = {
          'reason': message,
          'digest': row.raw['digest'],
          'approve': approve,
        };
        to = approve ? 'APPROVED' : 'DECLINED';
      }
    }
    final result = MandateItem(
      section,
      await _request(route, bearer: s.accessToken, key: intent, body: body),
      m.id,
    );
    if (result.state != to ||
        row != null && result.id != row.id ||
        action.decision && result.raw['digest'] != row!.raw['digest'] ||
        action == MandateAction.read && result.raw['acknowledged_at'] == null ||
        action == MandateAction.ask &&
            (result.raw['side'] != 'CLIENT' || result.raw['item_id'] != null) ||
        action == MandateAction.reply && result.raw['side'] != 'PROVIDER') {
      throw Problem.contract;
    }
    return result;
  }
}
