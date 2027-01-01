part of 'gateway.dart';

enum PassportTab {
  records('Records', ''),
  offers('Report offers', '/offers'),
  grants('Shared access', '/grants'),
  reviews('Legal reviews', '/legal-reviews'),
  cases('Risk cases', '/cases');

  const PassportTab(this.title, this.path);
  final String title, path;
  String get permission =>
      this == reviews || this == cases ? 'content' : 'property';
}

class PassportScope {
  PassportScope(this.access, this.place);
  final InboxAccess access;
  final InboxProperty place;
  String get source =>
      access.member == null ? 'individual-owner' : 'business-operations';
  bool can(PassportTab tab, {bool write = false}) => access.permits(
    '${tab.permission}:${write ? "write" : "read"}',
    place.source,
  );
  String base(Session s, PassportTab tab, {bool write = false}) {
    access.base(s);
    if (!can(tab) ||
        write && !can(tab, write: true) ||
        !uuidV7.hasMatch(place.source) ||
        !uuidV7.hasMatch(place.canonical ?? '')) {
      throw Problem.denied;
    }
    return '${Gateway._po}/${access.member == null ? "personal" : "business"}/properties/${place.canonical}/passport';
  }

  void bound(
    InboxRow row, {
    String domain = 'source',
    String property = 'property_id',
  }) {
    if (row[domain] != source || row[property] != place.source) {
      throw Problem.contract;
    }
  }

  void validate(PassportTab tab, InboxRow row) {
    _id(row, 'id');
    _text(row, 'state');
    if (tab == PassportTab.records || tab == PassportTab.offers) {
      bound(row, property: 'property_ref');
      _revision(row, 'version');
      _id(row, 'report_id');
      _text(row, 'manifest_digest');
      if (!['OWNER', 'BUYER', 'PUBLIC'].contains(row['visibility']) ||
          tab == PassportTab.offers && row['state'] != 'PROPOSED') {
        throw Problem.contract;
      }
    } else if (tab == PassportTab.reviews) {
      bound(row, domain: 'source_domain');
      if (row['evidence'] is! List) throw Problem.contract;
    } else if (tab == PassportTab.cases) {
      _revision(row, 'version');
      _text(row, 'notice');
      if (row['can_appeal'] is! bool || row['can_answer'] is! bool) {
        throw Problem.contract;
      }
    }
  }

  void grant(InboxRow row) {
    bound(row);
    _id(row, 'id');
    _id(row, 'grantee_id');
    _text(row, 'purpose');
    if (DateTime.tryParse(_text(row, 'expires_at')) == null) {
      throw Problem.contract;
    }
  }
}

extension PassportGateway on Gateway {
  Future<InboxPage> passportPlaces(
    Session s,
    InboxAccess access, {
    String? after,
  }) async {
    if (!access.permits('property:read') && !access.permits('content:read')) {
      throw Problem.denied;
    }
    final page = InboxPage(
      await _request(
        '${access.base(s)}/properties/origins',
        method: 'GET',
        bearer: s.accessToken,
        after: after,
      ),
      access.workspace,
    );
    if (after != null && page.next == after) throw Problem.contract;
    return page;
  }

  Future<InboxRow> passportRead(
    Session s,
    PassportScope p,
    PassportTab tab,
  ) async {
    final r = await _request(
      p.base(s, tab) + tab.path,
      method: 'GET',
      bearer: s.accessToken,
      canonicalProperty: p.place.canonical,
      requireCanonicalHeader: true,
    );
    if (tab == PassportTab.records) {
      p.bound(r);
      final details = _object(r['sections']);
      if (r['audience'] != 'OWNER' ||
          details['known'] != true ||
          details['ownership_verified'] is! bool ||
          details['completed_maintenance'] is! int) {
        throw Problem.contract;
      }
      for (final entry in _leaseList(r['components'])) {
        p.validate(tab, entry);
      }
    } else {
      if (tab == PassportTab.offers && r['items'] == null) {
        r['items'] = <InboxRow>[];
      }
      final items = _leaseList(r['items']);
      if (items.length > (tab.permission == 'content' ? 50 : 200)) {
        throw Problem.contract;
      }
      for (final row in items) {
        if (tab == PassportTab.grants) {
          p.grant(row);
        } else {
          p.validate(tab, row);
        }
      }
    }
    return r;
  }

  Future<Uint8List> passportPaper(
    Session s,
    PassportScope p,
    String project,
    String file,
    CancelToken token,
  ) async {
    if (!p.access.permits('pms:read', p.place.source) ||
        !uuidV7.hasMatch(project) ||
        !uuidV7.hasMatch(file)) {
      throw Problem.denied;
    }
    final r = await passportRead(s, p, PassportTab.records);
    final projects = _leaseList(_object(r['sections'])['construction'] ?? []);
    if (!projects.any(
      (v) =>
          v['id'] == project &&
          _leaseList(v['papers'] ?? []).any((f) => f['id'] == file),
    )) {
      throw Problem.denied;
    }
    if (token.isCancelled) throw Problem.network;
    final link = await _request(
      '${p.access.base(s)}/construction-files/$file',
      method: 'GET',
      bearer: s.accessToken,
    );
    if (link['method'] != 'GET' ||
        !DateTime.parse(_text(link, 'expires_at')).isAfter(DateTime.now())) {
      throw Problem.unavailable;
    }
    return _privateDownload(_text(link, 'url'), token, 15 * 1024 * 1024);
  }

  Future<DeliveredReport> passportReport(
    Session s,
    PassportScope p,
    InboxRow entry,
  ) async {
    p.validate(PassportTab.records, entry);
    if (entry['state'] != 'ACCEPTED') throw Problem.denied;
    final raw = await _request(
      '${p.base(s, PassportTab.records)}/components/${entry["id"]}/report',
      method: 'GET',
      bearer: s.accessToken,
      canonicalProperty: p.place.canonical,
      requireCanonicalHeader: true,
    );
    final result = DeliveredReport(raw, DeliveredRow(raw));
    if (result.id != entry['report_id'] ||
        result.digest != entry['manifest_digest'] ||
        _object(result.content['mandate'])['property_ref'] != p.place.source) {
      throw Problem.contract;
    }
    return result;
  }

  Future<InboxRow> passportCommand(
    Session s,
    PassportScope p,
    PassportTab tab,
    String action,
    InboxRow? row,
    InboxRow values,
    String key,
  ) async {
    final root = p.base(s, tab, write: true);
    Future<InboxRow> send(String path, InboxRow body) => _request(
      root + path,
      body: body,
      key: key,
      bearer: s.accessToken,
      canonicalProperty: p.place.canonical,
      requireCanonicalHeader: true,
    );
    String checkedText(String name, int min, int max) {
      final v = _optional(values, name).trim();
      if (v.length < min || utf8.encode(v).length > max) throw Problem.invalid;
      return v;
    }

    if (tab == PassportTab.grants && action == 'share') {
      final expires = DateTime.tryParse(_text(values, 'expires_at'));
      final now = DateTime.now();
      if (expires == null ||
          !expires.isAfter(now) ||
          expires.isAfter(now.add(const Duration(days: 90))) ||
          ![
            'marketplace',
            'professional-services',
            'property-manager',
          ].contains(values['grantee_domain'])) {
        throw Problem.invalid;
      }
      final body = {
        'grantee_domain': values['grantee_domain'],
        'grantee_id': _id(values, 'grantee_id'),
        'purpose': checkedText('purpose', 5, 300),
        'expires_at': expires.toUtc().toIso8601String(),
      };
      final grant = await send('/grants', body);
      p.grant(grant);
      if (grant['grantee_id'] != body['grantee_id'] ||
          grant['grantee_domain'] != body['grantee_domain'] ||
          grant['purpose'] != body['purpose'] ||
          grant['ended_at'] != null ||
          !DateTime.parse(grant['expires_at']).isAtSameMomentAs(expires)) {
        throw Problem.contract;
      }
      return grant;
    }
    if (tab == PassportTab.grants && action == 'end' && row != null) {
      p.grant(row);
      if (row['ended_at'] != null) throw Problem.conflict;
      final ended = await send('/grants/${row["id"]}/revoke', {});
      p.grant(ended);
      if (ended['id'] != row['id'] || ended['ended_at'] == null) {
        throw Problem.contract;
      }
      return ended;
    }
    if (tab == PassportTab.offers || tab == PassportTab.records) {
      if (row == null) throw Problem.invalid;
      p.validate(tab, row);
      final accept = action == 'ACCEPT';
      final next = const {
        'ACCEPT': 'ACCEPTED',
        'REJECT': 'REJECTED',
        'REVOKE': 'REVOKED',
      }[action];
      const options = ['OWNER', 'BUYER', 'PUBLIC'];
      if (next == null ||
          row['state'] != (action == 'REVOKE' ? 'ACCEPTED' : 'PROPOSED') ||
          accept &&
              (!options.contains(values['visibility']) ||
                  options.indexOf(values['visibility']) >
                      options.indexOf(row['visibility']) ||
                  ![
                    'CURRENT',
                    'BLOCKING',
                    'INCONCLUSIVE',
                  ].contains(row['standing']))) {
        throw Problem.invalid;
      }
      final result = await send('/components/${row["id"]}/decide', {
        'version': row['version'],
        'action': action,
        'reason': checkedText('reason', 5, 1000),
        if (accept) 'visibility': values['visibility'],
      });
      p.bound(result, property: 'property_ref');
      if (result['id'] != row['id'] ||
          result['state'] != next ||
          _revision(result, 'version') <= _revision(row, 'version')) {
        throw Problem.contract;
      }
      return result;
    }
    final files = values['evidence'];
    if (files is! List<String> ||
        files.length > 20 ||
        files.toSet().length != files.length ||
        files.any((v) => !uuidV7.hasMatch(v))) {
      throw Problem.invalid;
    }
    if (tab == PassportTab.reviews && action == 'review') {
      final use = values['intended_use'];
      if (files.isEmpty ||
          !['RENT', 'SALE', 'SHORT_LET', 'LEASE', 'OFF_PLAN'].contains(use)) {
        throw Problem.invalid;
      }
      final review = await send(tab.path, {
        'intended_use': use,
        'evidence': files,
        'note': checkedText('note', 0, 2000),
      });
      p.validate(tab, review);
      if (review['intended_use'] != use) throw Problem.contract;
      return review;
    }
    if (tab == PassportTab.cases && action == 'answer' && row != null) {
      p.validate(tab, row);
      if (row['can_answer'] != true && row['can_appeal'] != true) {
        throw Problem.denied;
      }
      final answer = await send('/cases/${row["id"]}/answer', {
        'version': row['version'],
        'answer': checkedText('answer', 10, 2000),
        'evidence': files,
      });
      p.validate(tab, answer);
      if (answer['id'] != row['id'] ||
          answer['version'] != row['version'] + 1) {
        throw Problem.contract;
      }
      return answer;
    }
    throw Problem.denied;
  }
}

class ConsentPage {
  ConsentPage(this.items, this.cursor, this.write);
  final List<InboxRow> items;
  final String? cursor;
  final bool write;
}

extension CommissionedReports on Gateway {
  bool _permitted(InboxAccess a, String permission) {
    final member = a.member;
    if (member == null) return true;
    final grants = member.grants.where(
      (g) =>
          g['scope_kind'] == 'COMPANY' &&
          g['scope_id'] == member.org &&
          g['capability'] == permission,
    );
    return grants.any(
          (g) => g['deny'] == false && g['amount_limit_minor'] == null,
        ) &&
        !grants.any((g) => g['deny'] == true);
  }

  String _consentPath(Session s, InboxAccess a) {
    a.base(s);
    if (!_permitted(a, 'professional:read')) throw Problem.denied;
    return '${_professionalPath(s, a.workspace)}/passport-consents';
  }

  void _proposal(InboxRow r) {
    for (final name in ['id', 'property_ref', 'report_id', 'mandate_id']) {
      _id(r, name);
    }
    for (final name in ['state', 'kind', 'title', 'standing']) {
      _text(r, name);
    }
    _revision(r, 'version');
    if (!['individual-owner', 'business-operations'].contains(r['source']) ||
        !['OWNER', 'BUYER', 'PUBLIC'].contains(r['visibility']) ||
        !RegExp(r'^[0-9a-f]{64}$').hasMatch(_text(r, 'manifest_digest'))) {
      throw Problem.contract;
    }
  }

  Future<ConsentPage> reportConsents(
    Session s,
    InboxAccess a,
    String? cursor,
  ) async {
    final raw = await _request(
      _consentPath(s, a),
      method: 'GET',
      bearer: s.accessToken,
      filters: {'limit': 20, 'cursor': ?cursor},
    );
    final list = _leaseList(raw['items']);
    final next = raw['next_cursor'] == null ? null : _text(raw, 'next_cursor');
    if (list.length > 20 ||
        next != null && (next == cursor || next.length > 512)) {
      throw Problem.contract;
    }
    for (final row in list) {
      _proposal(row);
    }
    return ConsentPage(list, next, _permitted(a, 'professional:write'));
  }

  Future<InboxRow> decideConsent(
    Session s,
    InboxAccess a,
    InboxRow item,
    bool allow,
    String intent,
  ) async {
    final path = _consentPath(s, a);
    if (!_permitted(a, 'professional:write')) throw Problem.denied;
    _proposal(item);
    if (allow
        ? (item['state'] != 'PROPOSED' || item['consented_at'] != null)
        : !['PROPOSED', 'ACCEPTED'].contains(item['state'])) {
      throw Problem.conflict;
    }
    final expected = allow
        ? 'PROPOSED'
        : item['state'] == 'ACCEPTED'
        ? 'WITHDRAWN'
        : 'REJECTED';
    final result = await _request(
      '$path/${item["id"]}',
      body: {'allow': allow, 'version': item['version']},
      key: intent,
      bearer: s.accessToken,
    );
    _proposal(result);
    if ([
          'source',
          'id',
          'property_ref',
          'manifest_digest',
          'mandate_id',
          'report_id',
        ].any((k) => result[k] != item[k]) ||
        result['version'] != item['version'] + 1 ||
        result['state'] != expected ||
        allow && result['consented_at'] == null) {
      throw Problem.contract;
    }
    return result;
  }
}
