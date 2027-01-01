part of 'gateway.dart';

typedef InboxRow = Map<String, dynamic>;

class InboxAccess {
  InboxAccess(this.workspace, this.member) {
    if (workspace.kind == WorkspaceKind.business &&
            member?.workspace != workspace.id ||
        workspace.kind == WorkspaceKind.individual &&
            (member != null || workspace.role != 'OWNER')) {
      throw Problem.denied;
    }
  }
  final Workspace workspace;
  final MemberAuthority? member;
  bool permits(String code, [String? property]) {
    if (member == null) return true;
    final applicable = member!.grants.where(
      (g) =>
          g['capability'] == code &&
          (property == null ||
              g['scope_kind'] == 'PROPERTY' && g['scope_id'] == property ||
              g['scope_kind'] == 'COMPANY' &&
                  g['scope_id'] == member!.org &&
                  g['inherit'] == true),
    );
    return (property == null || !applicable.any((g) => g['deny'] == true)) &&
        applicable.any(
          (g) => g['deny'] == false && g['amount_limit_minor'] == null,
        );
  }

  String base(Session s) {
    if (s.workspaceId != workspace.id || !uuidV7.hasMatch(workspace.id)) {
      throw Problem.denied;
    }
    return '${Gateway._po}/workspaces/${workspace.id}';
  }
}

class InboxProperty {
  InboxProperty(this.source, this.name, this.canonical);
  final String source, name;
  final String? canonical;
  String get label =>
      name.isEmpty ? 'Property · ${source.substring(source.length - 8)}' : name;
}

class InboxPage {
  InboxPage(InboxRow raw, Workspace w) {
    final list = _leaseList(raw['items']);
    items = list.map((r) {
      if (r['origin'] !=
          (w.kind == WorkspaceKind.individual ? 'OWNER' : 'BUSINESS')) {
        throw Problem.contract;
      }
      return InboxProperty(
        _id(r, 'source_property_id'),
        w.role == 'STAFF' ? '' : _optional(r, 'name'),
        r['property_id'] == null ? null : _id(r, 'property_id'),
      );
    }).toList();
    next = raw['next_cursor'] == null ? null : _id(raw, 'next_cursor');
    if (items.length > 50 ||
        next != null && (items.isEmpty || items.last.source != next)) {
      throw Problem.contract;
    }
  }
  late final List<InboxProperty> items;
  late final String? next;
}

InboxRow _checkCustomer(InboxRow r, String property, bool reviews) {
  _id(r, 'id');
  _id(r, 'record_id');
  _revision(r, 'version');
  _text(r, 'kind');
  if (_id(r, 'property_id') != property) throw Problem.contract;
  DateTime.parse(_text(r, 'created_at'));
  if (reviews) {
    final stars = _integer(r, 'overall');
    if (stars < 1 || stars > 5) throw Problem.contract;
    for (final key in [
      'state',
      'body',
      'response',
      'challenge',
      'challenge_note',
      'decision_reason',
      'benefit',
    ]) {
      if (r[key] is! String) throw Problem.contract;
    }
  } else {
    if (_integer(r, 'unread') < 0 ||
        r['open'] is! bool ||
        r['i_shared_contact'] is! bool ||
        r['they_shared_contact'] is! bool ||
        r['customer_name'] is! String ||
        r['title'] is! String) {
      throw Problem.contract;
    }
    if (r['i_shared_contact'] != true || r['they_shared_contact'] != true) {
      r['their_contact'] = null;
    }
  }
  return r;
}

class InboxThread {
  InboxThread(InboxRow raw, String property, String thread) {
    info = _checkCustomer(_object(raw['conversation']), property, false);
    if (info['id'] != thread) throw Problem.contract;
    next = raw['next_before'] == null ? null : _id(raw, 'next_before');
    messages = _leaseList(raw['messages']);
    calls = _leaseList(raw['calls']);
    if (calls.length > 20 ||
        messages.length > 20 ||
        next != null && (messages.isEmpty || messages.last['id'] != next)) {
      throw Problem.contract;
    }
    for (final m in messages) {
      _id(m, 'id');
      final count = _integer(m, 'files');
      DateTime.parse(_text(m, 'created_at'));
      if (count < 0 ||
          count > 5 ||
          m['body'] is! String ||
          m['warnings'] is! List ||
          !['CUSTOMER', 'HOLDER'].contains(m['side']) ||
          m['mine'] != (m['side'] == 'HOLDER')) {
        throw Problem.contract;
      }
    }
    for (final c in calls) {
      _id(c, 'id');
      _revision(c, 'version');
      DateTime.parse(_text(c, 'starts_at'));
      _text(c, 'topic');
      if (!['VOICE', 'VIDEO'].contains(c['mode']) ||
          !['HOLDER', 'CUSTOMER'].contains(c['asked_by']) ||
          !['ASKED', 'AGREED', 'DECLINED', 'CANCELLED'].contains(c['state'])) {
        throw Problem.contract;
      }
    }
  }
  late final InboxRow info;
  late final List<InboxRow> messages, calls;
  late final String? next;
}

extension CustomerApi on Gateway {
  Future<InboxPage> inboxProperties(
    Session s,
    InboxAccess access, {
    String? after,
  }) async {
    if (!access.permits('support:read') &&
        !access.permits('reviews:read') &&
        !access.permits('pms:read')) {
      throw Problem.denied;
    }
    return InboxPage(
      await _request(
        '${access.base(s)}/properties/origins',
        method: 'GET',
        bearer: s.accessToken,
        after: after,
      ),
      access.workspace,
    );
  }

  Future<List<InboxRow>> customerRecords(
    Session s,
    InboxAccess access,
    String property,
    bool reviews,
  ) async {
    if (!uuidV7.hasMatch(property) ||
        !access.permits(reviews ? 'reviews:read' : 'support:read', property)) {
      throw Problem.denied;
    }
    final data = await _request(
      '${access.base(s)}/${reviews ? 'customer-reviews' : 'conversations'}',
      method: 'GET',
      bearer: s.accessToken,
      filters: {'property_id': property},
    );
    final list = _leaseList(data['items']);
    if (list.length > 200) throw Problem.contract;
    return list.map((r) => _checkCustomer(r, property, reviews)).toList();
  }

  Future<InboxThread> conversation(
    Session s,
    InboxAccess access,
    String property,
    String thread, {
    String? before,
  }) async {
    if (!uuidV7.hasMatch(thread) || !access.permits('support:read', property)) {
      throw Problem.denied;
    }
    return InboxThread(
      await _request(
        '${access.base(s)}/conversations/$thread',
        method: 'GET',
        bearer: s.accessToken,
        filters: {'limit': 20, 'before': ?before},
      ),
      property,
      thread,
    );
  }

  Future<InboxThread> updateConversation(
    Session s,
    InboxAccess access,
    String property,
    String thread,
    String step,
    InboxRow input,
    String intent,
  ) async {
    if (!access.permits('support:write', property)) throw Problem.denied;
    final latest = await conversation(s, access, property, thread);
    var path = step;
    final body = {...input};
    if (step == 'answer') {
      final id = _id(body, 'call_id');
      body.remove('call_id');
      if (!latest.calls.any(
        (c) => c['id'] == id && c['version'] == body['version'],
      )) {
        throw Problem.invalid;
      }
      path = 'calls/$id/answer';
    } else if (!['read', 'contact', 'messages', 'calls'].contains(step)) {
      throw Problem.invalid;
    }
    if (latest.info['open'] != true &&
        step != 'read' &&
        !(step == 'contact' && body['contact'] == '')) {
      throw Problem.denied;
    }
    return InboxThread(
      await _request(
        '${access.base(s)}/conversations/$thread/$path',
        bearer: s.accessToken,
        key: intent,
        body: body,
      ),
      property,
      thread,
    );
  }

  Future<InboxRow> answerReview(
    Session s,
    InboxAccess access,
    String property,
    String id,
    InboxRow input,
    String intent,
  ) async {
    if (!uuidV7.hasMatch(id) || !access.permits('reviews:write', property)) {
      throw Problem.denied;
    }
    final rows = await customerRecords(s, access, property, true);
    if (!rows.any((r) => r['id'] == id && r['version'] == input['version'])) {
      throw Problem.invalid;
    }
    final row = _checkCustomer(
      await _request(
        '${access.base(s)}/customer-reviews/$id/answer',
        bearer: s.accessToken,
        key: intent,
        body: input,
      ),
      property,
      true,
    );
    if (row['id'] != id || row['version'] != input['version'] + 1) {
      throw Problem.contract;
    }
    return row;
  }

  Future<Uint8List> customerFile(
    Session s,
    InboxAccess access,
    String property,
    String thread,
    String message,
    int index,
    String? before,
    CancelToken token,
  ) async {
    final page = await conversation(
      s,
      access,
      property,
      thread,
      before: before,
    );
    if (index < 0 ||
        !page.messages.any((m) => m['id'] == message && m['files'] > index)) {
      throw Problem.denied;
    }
    final link = await _request(
      '${access.base(s)}/conversations/$thread/messages/$message/files/$index',
      method: 'GET',
      bearer: s.accessToken,
    );
    if (link['method'] != 'GET' ||
        !DateTime.parse(_text(link, 'expires_at')).isAfter(DateTime.now())) {
      throw Problem.unavailable;
    }
    return _privateDownload(_text(link, 'url'), token, 15 * 1024 * 1024);
  }
}

class WorksRequest {
  WorksRequest(InboxRow r, Workspace w)
    : id = _id(r, 'id'),
      property = _id(r, 'property_id'),
      tenancy = _id(r, 'tenancy_id'),
      unit = r['unit_id'] == null ? null : _id(r, 'unit_id'),
      title = _text(r, 'title'),
      description = _text(r, 'works'),
      state = _text(r, 'state'),
      conditions = _optional(r, 'conditions'),
      version = _revision(r, 'version'),
      files = _integer(r, 'files'),
      created = DateTime.parse(_text(r, 'created_at')),
      until = DateTime.tryParse(_optional(r, 'until')),
      answered = DateTime.tryParse(_optional(r, 'answered_at')) {
    if (r['source_domain'] !=
            (w.kind == WorkspaceKind.individual
                ? 'individual-owner'
                : 'business-operations') ||
        files < 0 ||
        files > 20 ||
        ![
          'GRANTED',
          'REQUESTED',
          'REFUSED',
          'WITHDRAWN',
          'REVOKED',
        ].contains(state) ||
        (state == 'GRANTED' && until == null)) {
      throw Problem.contract;
    }
  }
  final String id, property, tenancy, title, description, state, conditions;
  final String? unit;
  final int version, files;
  final DateTime created;
  final DateTime? until, answered;
  List<String> get decisions => state == 'REQUESTED'
      ? ['GRANT', 'REFUSE']
      : state == 'GRANTED'
      ? ['REVOKE']
      : [];
}

extension WorksPermissionApi on Gateway {
  String _worksRoot(Session s, Workspace w) {
    if (s.workspaceId != w.id ||
        !w.active ||
        !uuidV7.hasMatch(w.id) ||
        w.role !=
            (w.kind == WorkspaceKind.individual ? 'OWNER' : 'REPRESENTATIVE')) {
      throw Problem.denied;
    }
    return '${Gateway._po}/workspaces/${w.id}/works-permissions';
  }

  Future<List<WorksRequest>> tenantWorks(Session s, Workspace w) async {
    final data = await _request(
      _worksRoot(s, w),
      method: 'GET',
      bearer: s.accessToken,
    );
    final list = _leaseList(data['items']);
    if (list.length > 200) throw Problem.contract;
    return list.map((r) => WorksRequest(r, w)).toList();
  }

  Future<void> _sameWorks(Session s, Workspace w, WorksRequest request) async {
    final list = await tenantWorks(s, w);
    if (!list.any(
      (r) =>
          r.id == request.id &&
          r.property == request.property &&
          r.tenancy == request.tenancy &&
          r.version == request.version &&
          r.state == request.state,
    )) {
      throw Problem.invalid;
    }
  }

  Future<WorksRequest> decideWorks(
    Session s,
    Workspace w,
    WorksRequest request,
    String decision,
    String conditions,
    String until,
    String intent,
  ) async {
    if (!request.decisions.contains(decision) ||
        utf8.encode(conditions.trim()).length > 2000 ||
        (decision == 'GRANT'
            ? !(DateTime.tryParse(
                    '${until}T00:00:00Z',
                  )?.isAfter(DateTime.now()) ??
                  false)
            : conditions.trim().length < 3)) {
      throw Problem.invalid;
    }
    await _sameWorks(s, w, request);
    final data = await _request(
      '${_worksRoot(s, w)}/${request.id}/answer',
      bearer: s.accessToken,
      key: intent,
      body: {
        'decision': decision,
        'conditions': conditions.trim(),
        'until': decision == 'GRANT' ? until : '',
        'version': request.version,
      },
    );
    final result = WorksRequest(data, w);
    if (result.id != request.id ||
        result.property != request.property ||
        result.tenancy != request.tenancy ||
        result.version != request.version + 1 ||
        result.state !=
            const {
              'GRANT': 'GRANTED',
              'REFUSE': 'REFUSED',
              'REVOKE': 'REVOKED',
            }[decision]) {
      throw Problem.contract;
    }
    return result;
  }

  Future<Uint8List> worksFile(
    Session s,
    Workspace w,
    WorksRequest request,
    int index,
    CancelToken token,
  ) async {
    if (index < 0 || index >= request.files) throw Problem.invalid;
    await _sameWorks(s, w, request);
    final link = await _request(
      '${_worksRoot(s, w)}/${request.id}/files/$index',
      method: 'GET',
      bearer: s.accessToken,
    );
    if (link['method'] != 'GET' ||
        !DateTime.parse(_text(link, 'expires_at')).isAfter(DateTime.now())) {
      throw Problem.unavailable;
    }
    return _privateDownload(_text(link, 'url'), token, 15 * 1024 * 1024);
  }
}
