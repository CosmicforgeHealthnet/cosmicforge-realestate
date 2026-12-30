part of 'gateway.dart';

enum ProjectAction {
  read('Open project', ''),
  propose('Propose project', ''),
  approve('Approve ceiling', '/approve'),
  revoke('Revoke authority', '/revoke'),
  schedule('Review bill of quantities', '/schedule'),
  accept('Approve schedule', '/schedule');

  const ProjectAction(this.title, this.path);
  final String title, path;
  bool get write => this != read && this != schedule;
}

class ProjectSite {
  ProjectSite(this.access, this.place);
  final InboxAccess access;
  final InboxProperty place;
  static bool finance(InboxAccess a, String right) {
    final m = a.member;
    if (m == null) return true;
    final entries = m.grants.where(
      (g) =>
          g['scope_kind'] == 'COMPANY' &&
          g['scope_id'] == m.org &&
          g['capability'] == 'finance:$right',
    );
    return !entries.any((g) => g['deny'] == true) &&
        entries.any((g) => g['amount_limit_minor'] == null);
  }

  bool get read =>
      finance(access, 'read') && access.permits('projects:read', place.source);
  bool can(ProjectAction action) =>
      read &&
      (!action.write ||
          access.permits('projects:write', place.source) &&
              finance(
                access,
                action == ProjectAction.propose ? 'write' : 'approve',
              ));
  String root(Session s, ProjectAction action) {
    access.base(s);
    if (!can(action) ||
        !uuidV7.hasMatch(place.canonical ?? '') ||
        !uuidV7.hasMatch(place.source)) {
      throw Problem.denied;
    }
    return '${Gateway._po}/${access.member == null ? "personal" : "business"}/project-authorizations';
  }

  void grant(InboxRow g) {
    for (final name in [
      'id',
      'project_id',
      'contract_id',
      'contractor_account_id',
      'inspector_account_id',
    ]) {
      _id(g, name);
    }
    final count = g['budget_minor'];
    _revision(g, 'version');
    _text(g, 'scope');
    if (g['property_id'] != place.source ||
        g['source_domain'] !=
            (access.member == null
                ? 'individual-owner'
                : 'business-operations') ||
        g['currency'] != 'NGN' ||
        count is! int ||
        count < 1 ||
        count > 9000000000000000 ||
        g['contractor_account_id'] == g['inspector_account_id'] ||
        !['PENDING', 'APPROVED', 'REVOKED'].contains(g['state']) ||
        DateTime.tryParse(_text(g, 'expires_at')) == null ||
        !RegExp(r'^[a-f0-9]{64}$').hasMatch(_text(g, 'digest')) ||
        g['design_appointment_id'] == null && g['design_digest'] != null) {
      throw Problem.contract;
    }
    if (g['contractor_company_id'] != null) _id(g, 'contractor_company_id');
    if (g['design_appointment_id'] != null) {
      _id(g, 'design_appointment_id');
      _text(g, 'design_digest');
    }
    if (g['approval_id'] != '00000000-0000-0000-0000-000000000000' ||
        g['state'] == 'APPROVED') {
      _id(g, 'approval_id');
    }
  }

  void schedule(InboxRow s, InboxRow g) {
    final current = _object(s['grant']);
    grant(current);
    if (current['digest'] != g['digest'] ||
        current['id'] != g['id'] ||
        current['state'] != 'APPROVED') {
      throw Problem.conflict;
    }
    _revision(s, 'boq_version');
    if (!RegExp(r'^[a-f0-9]{64}$').hasMatch(_text(s, 'digest'))) {
      throw Problem.contract;
    }
    final lines = _leaseList(s['lines']);
    if (lines.isEmpty || lines.length > 100) throw Problem.contract;
    var remaining = current['budget_minor'] as int;
    final ids = <String>{};
    for (final l in lines) {
      if (!ids.add(_id(l, 'id'))) throw Problem.contract;
      for (final field in [
        'kind',
        'type_id',
        'quantity',
        'unit',
        'specification',
      ]) {
        _text(l, field);
      }
      _revision(l, 'ceiling_minor');
      remaining -= l['ceiling_minor'] as int;
      if (remaining < 0) throw Problem.contract;
      if (l['equipment'] != null) {
        final e = _object(l['equipment']);
        _id(e, 'equipment_id');
        _revision(e, 'listing_version');
        for (final k in ['starts_at', 'deadline']) {
          if (DateTime.tryParse(_text(e, k)) == null) throw Problem.contract;
        }
        for (final k in ['rental_deposit_minor', 'rental_tax_minor']) {
          if (e[k] is! int || e[k] < 0) throw Problem.contract;
        }
      }
    }
    if (s['variation'] != null) {
      final v = _object(s['variation']);
      _text(v, 'previous_digest');
      _text(v, 'reason');
    }
  }
}

extension ProjectGateway on Gateway {
  Future<InboxPage> projectSites(
    Session s,
    InboxAccess access, {
    String? after,
  }) async {
    if (!ProjectSite.finance(access, 'read') ||
        !access.permits('projects:read')) {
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
    page.items.removeWhere((p) => !ProjectSite(access, p).read);
    return page;
  }

  Future<InboxRow> project(
    Session s,
    ProjectSite site,
    ProjectAction action, {
    String? reference,
    InboxRow? grant,
    InboxRow? schedule,
    InboxRow? proposal,
    String? approval,
    String? reason,
    String? intent,
  }) async {
    final root = site.root(s, action);
    final company = site.access.member != null;
    final newProject = action == ProjectAction.propose;
    final bill = action == ProjectAction.accept;
    if (action.write && (intent == null || intent.isEmpty)) {
      throw Problem.invalid;
    }
    if (!newProject && !uuidV7.hasMatch(reference ?? '')) throw Problem.invalid;
    InboxRow? body;
    if (newProject) {
      if (proposal == null) throw Problem.invalid;
      final p = proposal;
      final scope = p['scope'],
          amount = p['budget_minor'],
          expiry = DateTime.tryParse('${p['expires_at']}');
      const keys = {
        'contractor_account_id',
        'inspector_account_id',
        'contractor_company_id',
        'design_appointment_id',
        'design_report_id',
        'budget_id',
        'budget_line_no',
        'scope',
        'currency',
        'budget_minor',
        'expires_at',
      };
      if (!p.keys.every(keys.contains) ||
          p['currency'] != 'NGN' ||
          scope is! String ||
          scope.trim().length < 3 ||
          utf8.encode(scope).length > 1500 ||
          amount is! int ||
          amount <= 0 ||
          amount > 9000000000000000 ||
          expiry == null ||
          !expiry.isAfter(DateTime.now()) ||
          {
                p['contractor_account_id'],
                p['inspector_account_id'],
                p['contractor_company_id'],
              }.length !=
              3 ||
          p.containsKey('design_appointment_id') !=
              p.containsKey('design_report_id') ||
          company != p.containsKey('budget_id') ||
          company != p.containsKey('budget_line_no') ||
          company &&
              (p['budget_line_no'] is! int || p['budget_line_no'] <= 0)) {
        throw Problem.invalid;
      }
      for (final field in {
        'contractor_account_id',
        'inspector_account_id',
        ...p.keys.where((k) => k.endsWith('_id')),
      }) {
        if (!uuidV7.hasMatch('${p[field]}')) throw Problem.invalid;
      }
      body = {...p, 'property_id': site.place.canonical};
    } else if (action != ProjectAction.read) {
      if (grant == null || grant['id'] != reference) throw Problem.conflict;
      site.grant(grant);
      if (action == ProjectAction.approve && grant['state'] != 'PENDING' ||
          grant['state'] == 'REVOKED' ||
          (bill || action == ProjectAction.schedule) &&
              grant['state'] != 'APPROVED') {
        throw Problem.conflict;
      }
      if (action.write) {
        if (reason == null ||
            reason.trim().length < 3 ||
            utf8.encode(reason).length > 1000 ||
            (approval != null) != (company && action != ProjectAction.revoke) ||
            approval != null && !uuidV7.hasMatch(approval)) {
          throw Problem.invalid;
        }
        if (bill) {
          if (schedule == null) throw Problem.invalid;
          site.schedule(schedule, grant);
        }
        body = {
          'reason': reason,
          'version': bill ? schedule!['boq_version'] : grant['version'],
          'digest': bill ? schedule!['digest'] : grant['digest'],
          'approval_id': ?approval,
        };
      }
    }
    final row = await _request(
      newProject ? root : '$root/$reference${action.path}',
      method: action.write ? 'POST' : 'GET',
      body: body,
      key: action.write ? intent : null,
      bearer: s.accessToken,
      canonicalProperty: site.place.canonical,
      requireCanonicalHeader: true,
    );
    if (bill || action == ProjectAction.schedule) {
      site.schedule(row, grant!);
      if (bill &&
          (row['digest'] != schedule!['digest'] ||
              row['boq_version'] != schedule['boq_version'])) {
        throw Problem.conflict;
      }
    } else {
      site.grant(row);
      if (newProject) {
        if (row['state'] != 'PENDING' ||
            row['version'] != 1 ||
            [
              'contractor_account_id',
              'inspector_account_id',
              'contractor_company_id',
              'scope',
              'design_appointment_id',
              'budget_minor',
            ].any((k) => row[k] != proposal![k]) ||
            !DateTime.parse(
              row['expires_at'],
            ).isAtSameMomentAs(DateTime.parse(proposal!['expires_at']))) {
          throw Problem.contract;
        }
      } else if (row['id'] != reference ||
          action.write &&
              (row['version'] != grant!['version'] + 1 ||
                  row['state'] !=
                      (action == ProjectAction.revoke
                          ? 'REVOKED'
                          : 'APPROVED') ||
                  approval != null && row['approval_id'] != approval)) {
        throw Problem.conflict;
      }
    }
    return row;
  }
}
