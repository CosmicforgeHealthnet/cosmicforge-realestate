part of 'gateway.dart';

class ClientMandate {
  ClientMandate(this.raw, {bool detail = false})
    : id = _id(raw, 'id'),
      state = _text(raw, 'state'),
      title = _text(raw, 'title'),
      version = _revision(raw, 'version'),
      currency = _currency(raw),
      fee = _integer(raw, 'fee_minor'),
      cap = _integer(raw, 'expense_cap_minor'),
      team = _leaseList(raw['members'] ?? []),
      changes = _leaseList(raw['changes'] ?? []) {
    _text(raw, 'service');
    _text(raw, 'jurisdiction');
    if (fee < 0 ||
        cap < 0 ||
        raw['source_fee'] is! bool ||
        team.length > 100 ||
        changes.length > 100 ||
        detail &&
            (!raw.containsKey('members') || !raw.containsKey('changes'))) {
      throw Problem.contract;
    }
    if (raw['property_ref'] != null) _id(raw, 'property_ref');
    for (final name in [
      'starts_on',
      'ends_on',
      'client_accepted_at',
      'provider_accepted_at',
    ]) {
      if (raw[name] != null) date(raw[name]);
    }
    for (final p in team) {
      if (_id(p, 'mandate_id') != id || p['active'] is! bool) {
        throw Problem.contract;
      }
      _id(p, 'account_id');
      _text(p, 'role');
      _text(p, 'discipline');
    }
    for (final c in changes) {
      if (_id(c, 'mandate_id') != id ||
          _text(c, 'digest').length != 64 ||
          _integer(c, 'amount_minor') < 0) {
        throw Problem.contract;
      }
      _id(c, 'id');
      _text(c, 'description');
      _text(c, 'state');
      _text(c, 'kind');
      if (c['ends_on'] != null) date(c['ends_on']);
    }
  }
  static String date(String raw) {
    if (raw.length < 10 || DateTime.tryParse(raw) == null) {
      throw Problem.contract;
    }
    return raw.substring(0, 10);
  }

  final Map<String, dynamic> raw;
  final String id, state, title, currency;
  final int version, fee, cap;
  final List<Map<String, dynamic>> team, changes;
  bool get canEnd => const ['PENDING', 'ACTIVE', 'PAUSED'].contains(state);
  bool canAnswer(Map<String, dynamic> c) =>
      changes.contains(c) &&
      c['state'] == 'PROPOSED' &&
      (const ['ACTIVE', 'PAUSED'].contains(state) ||
          state == 'EXPIRED' && c['kind'] == 'EXTENSION');
}

extension MandatesGateway on Gateway {
  Future<OwnerPage<ClientMandate>> mandates(
    Session s,
    Workspace workspace,
    String? cursor,
  ) async {
    final root = _professionalPath(s, workspace);
    final data = await _request(
      '$root/mandates',
      method: 'GET',
      bearer: s.accessToken,
      filters: {'limit': 20, 'cursor': ?cursor},
    );
    final rows = _leaseList(
      data['items'],
    ).map((v) => ClientMandate(v)).toList();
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

  Future<ClientMandate> readMandate(
    Session s,
    Workspace workspace,
    String id,
  ) async {
    final root = _professionalPath(s, workspace);
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final v = ClientMandate(
      await _request(
        '$root/mandates/$id',
        method: 'GET',
        bearer: s.accessToken,
      ),
      detail: true,
    );
    if (v.id != id) throw Problem.contract;
    return v;
  }

  Future<bool> decideMandate(
    Session s,
    Workspace workspace,
    ClientMandate m,
    String intent, {
    String? reason,
    Map<String, dynamic>? change,
    bool? accept,
  }) async {
    final current = await readMandate(s, workspace, m.id);
    if (current.version != m.version ||
        current.state != m.state ||
        current.currency != m.currency ||
        current.fee != m.fee ||
        current.cap != m.cap) {
      throw Problem.conflict;
    }
    final path = '${_professionalPath(s, workspace)}/mandates/${m.id}';
    if (change == null) {
      if (!current.canEnd ||
          reason == null ||
          reason.trim().length < 5 ||
          reason.length > 500 ||
          accept != null) {
        throw Problem.invalid;
      }
      final row = ClientMandate(
        await _request(
          '$path/terminate',
          bearer: s.accessToken,
          key: intent,
          body: {'reason': reason.trim()},
        ),
      );
      if (row.id != m.id || row.state != 'TERMINATED') throw Problem.contract;
    } else {
      if (!m.canAnswer(change) ||
          accept == null ||
          !current.changes.any(
            (x) =>
                x['id'] == change['id'] &&
                x['digest'] == change['digest'] &&
                current.canAnswer(x),
          )) {
        throw Problem.conflict;
      }
      final row = await _request(
        '$path/changes/${change["id"]}/answer',
        key: intent,
        bearer: s.accessToken,
        body: {'digest': change['digest'], 'accept': accept},
      );
      if (row['mandate_id'] != m.id ||
          row['id'] != change['id'] ||
          row['digest'] != change['digest'] ||
          row['state'] != (accept ? 'ACCEPTED' : 'DECLINED')) {
        throw Problem.contract;
      }
    }
    return true;
  }
}
