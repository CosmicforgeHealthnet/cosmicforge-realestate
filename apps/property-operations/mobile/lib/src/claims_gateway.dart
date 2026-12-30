part of 'gateway.dart';

enum ClaimView { mine, shared, sales }

enum ClaimAction {
  start('Start claim'),
  confirm('Confirm for review'),
  correct('Correct claim'),
  withdraw('Withdraw claim'),
  contest('Contest decision'),
  object('Contest buyer claim');

  const ClaimAction(this.title);
  final String title;
  bool get explain => [correct, contest, object].contains(this);
}

String _registration(String s) =>
    s.replaceAll(RegExp('[^a-zA-Z0-9]'), '').toUpperCase();

class ClaimRow {
  ClaimRow(Map<String, dynamic> o, this.view)
    : id = _id(o, view == ClaimView.shared ? 'candidate_ref' : 'id'),
      version = _revision(
        o,
        view == ClaimView.shared ? 'expected_version' : 'version',
      ),
      title = _text(o, 'title'),
      place = _optional(o, 'place'),
      buyer = _optional(o, 'buyer_name'),
      kind = _optional(o, 'buyer_kind'),
      state = _optional(o, 'state'),
      registration = _optional(o, 'registration_number'),
      notice = _optional(o, 'notice'),
      statement = _optional(o, 'statement'),
      reason = _optional(o, 'decision_reason'),
      when = _text(o, view == ClaimView.shared ? 'closed_at' : 'updated_at'),
      expires = _optional(o, 'expires_at'),
      property = _optional(o, 'source_property_id'),
      unit = _optional(o, 'source_unit_id'),
      contested = o['contested'] == true,
      facts = view == ClaimView.sales
          ? {}
          : {
              for (final k in ['payment', 'possession', 'registration'])
                k: _optional(_object(o['facts']), k),
              'title': _optional(o, 'title_state'),
            },
      share = view == ClaimView.sales ? null : _revision(o, 'share_bps'),
      consent = view == ClaimView.shared ? _id(o, 'consent_ref') : null,
      workspace = view == ClaimView.mine ? _id(o, 'workspace_id') : null,
      origin = _optional(o, 'origin'),
      sale = view == ClaimView.sales ? _id(o, 'sale_id') : null,
      missing = _strings(o['missing']),
      evidence = _strings(o['evidence']),
      history = _leaseList(o['history'] ?? [])
          .map(
            (v) => (
              action: _text(v, 'action'),
              to: _text(v, 'to_state'),
              summary: _optional(v, 'summary'),
              at: _text(v, 'created_at'),
            ),
          )
          .toList(),
      actions = switch (view) {
        ClaimView.mine =>
          ClaimAction.values
              .where(
                (v) =>
                    v != ClaimAction.start &&
                    v != ClaimAction.object &&
                    _strings(o['next_actions']).contains(v.name),
              )
              .toList(),
        ClaimView.shared => [ClaimAction.start],
        ClaimView.sales => [if (o['can_contest'] == true) ClaimAction.object],
      } {
    if (view != ClaimView.sales &&
            (!['PERSON', 'COMPANY'].contains(kind) || share! > 10000) ||
        view == ClaimView.sales && !uuidV7.hasMatch(property) ||
        evidence.any((e) => !uuidV7.hasMatch(e))) {
      throw Problem.contract;
    }
  }
  final ClaimView view;
  final String id,
      title,
      place,
      buyer,
      kind,
      registration,
      notice,
      statement,
      reason,
      when,
      expires,
      property,
      unit,
      origin,
      state;
  final String? consent, workspace, sale;
  final int version;
  final int? share;
  final bool contested;
  final List<String> missing, evidence;
  final List<ClaimAction> actions;
  final Map<String, String> facts;
  final List<({String action, String to, String summary, String at})> history;
  static List<String> _strings(dynamic value) {
    if (value == null) return [];
    if (value is! List || value.any((v) => v is! String)) {
      throw Problem.contract;
    }
    return value.cast<String>();
  }

  bool visible(Workspace w, {String number = ''}) =>
      w.active &&
      switch (w.kind) {
        WorkspaceKind.individual =>
          w.role == 'OWNER' &&
              switch (view) {
                ClaimView.mine => workspace == w.id && origin == 'OWNER',
                ClaimView.shared => kind == 'PERSON',
                _ => true,
              },
        WorkspaceKind.business =>
          w.role == 'REPRESENTATIVE' &&
              switch (view) {
                ClaimView.mine => workspace == w.id && origin == 'BUSINESS',
                ClaimView.shared =>
                  kind == 'COMPANY' &&
                      _registration(number).isNotEmpty &&
                      _registration(registration) == _registration(number),
                _ => true,
              },
      };
}

typedef ClaimResults = ({List<ClaimRow> rows, int? waiting});

extension ClaimsApi on Gateway {
  static const _base = '/api/v1/property-operations/property-claims';
  String _sold(Workspace w) =>
      '/api/v1/property-operations/workspaces/${w.id}/sold-claims';
  Future<void> verifyClaimWorkspace(Session s, Workspace w) async {
    if (!w.active ||
        s.workspaceId != null ||
        w.role !=
            (w.kind == WorkspaceKind.individual ? 'OWNER' : 'REPRESENTATIVE')) {
      throw Problem.denied;
    }
    final check = (await switchTo(s, w.id)).workspace;
    if (!check.active ||
        check.kind != w.kind ||
        check.role != w.role ||
        check.membershipVersion != w.membershipVersion) {
      throw Problem.denied;
    }
  }

  Future<ClaimResults> claimRows(Session s, Workspace w, ClaimView view) async {
    await verifyClaimWorkspace(s, w);
    var number = '';
    if (view == ClaimView.shared && w.kind == WorkspaceKind.business) {
      final source = (await workspaceSources(s))
          .where(
            (v) =>
                v.workspaceId == w.id &&
                v.origin == Origin.business &&
                v.verified &&
                v.role == w.role,
          )
          .singleOrNull;
      final org = source?.organisationId;
      if (org == null) throw Problem.denied;
      final profile = await _request(
        '/api/v1/business/organisation',
        bearer: await _companyAccess(s, org),
        method: 'GET',
      );
      if (profile['organisation_id'] != org || profile['state'] != 'ACTIVE') {
        throw Problem.denied;
      }
      number = _text(profile, 'registration_number');
    }
    final path = switch (view) {
      ClaimView.mine => _base,
      ClaimView.shared => '$_base/candidates',
      ClaimView.sales => _sold(w),
    };
    final raw = await _request(path, bearer: s.accessToken, method: 'GET');
    return (
      rows: _leaseList(raw['items'])
          .map((v) => ClaimRow(v, view))
          .where((r) => r.visible(w, number: number))
          .toList(),
      waiting: view == ClaimView.shared && w.kind == WorkspaceKind.individual
          ? _integer(raw, 'waiting_at_marketplace')
          : null,
    );
  }

  Future<ClaimRow> claimDetail(Session s, Workspace w, String id) async {
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    await verifyClaimWorkspace(s, w);
    final row = ClaimRow(
      await _request('$_base/$id', method: 'GET', bearer: s.accessToken),
      ClaimView.mine,
    );
    if (row.id != id || !row.visible(w)) throw Problem.contract;
    return row;
  }

  Future<Object> claimStep(
    Session s,
    Workspace w,
    ClaimRow row,
    ClaimAction action,
    String statement,
    List<String> evidence,
    String intent,
  ) async {
    if (!row.actions.contains(action) ||
        action.explain && statement.trim().length < 10 ||
        utf8.encode(statement).length > 2000 ||
        evidence.length > 20 ||
        evidence.toSet().length != evidence.length ||
        evidence.any((v) => !uuidV7.hasMatch(v))) {
      throw Problem.invalid;
    }
    if (row.view == ClaimView.mine) {
      final current = await claimDetail(s, w, row.id);
      if (current.version != row.version || !current.actions.contains(action)) {
        throw Problem.conflict;
      }
    } else {
      final rows = await claimRows(s, w, row.view);
      if (!rows.rows.any(
        (v) =>
            v.id == row.id &&
            v.consent == row.consent &&
            v.version == row.version &&
            v.actions.contains(action),
      )) {
        throw Problem.conflict;
      }
    }
    final sale = action == ClaimAction.object;
    final path = sale
        ? '${_sold(w)}/${row.id}/contest'
        : action == ClaimAction.start
        ? _base
        : '$_base/${row.id}/${action.name}';
    final raw = await _request(
      path,
      bearer: s.accessToken,
      key: intent,
      body: action == ClaimAction.start
          ? {
              'candidate_ref': row.id,
              'workspace_id': w.id,
              'consent_ref': row.consent,
              'expected_version': row.version,
            }
          : {
              'version': row.version,
              'statement': statement,
              'evidence': evidence,
            },
    );
    if (sale) {
      return _leaseList(
        raw['items'],
      ).map((v) => ClaimRow(v, ClaimView.sales)).toList();
    }
    final updated = ClaimRow(raw, ClaimView.mine);
    if (!updated.visible(w) ||
        action != ClaimAction.start && updated.id != row.id) {
      throw Problem.contract;
    }
    return updated;
  }
}
