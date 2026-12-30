part of 'gateway.dart';

enum TeamSection {
  staff('Employees', 'staff'),
  roles('Roles', 'roles'),
  invitations('Invitations', 'staff/invitations');

  const TeamSection(this.label, this.path);
  final String label, path;
}

class TeamRecord {
  TeamRecord(TeamSection section, Map<String, dynamic> raw) {
    id = _id(raw, switch (section) {
      TeamSection.staff => 'staff_id',
      TeamSection.roles => 'role_id',
      TeamSection.invitations => 'invitation_id',
    });
    title = switch (section) {
      TeamSection.roles => _text(raw, 'name'),
      TeamSection.staff => _text(raw, 'display_name'),
      TeamSection.invitations => _text(raw, 'email'),
    };
    status = section == TeamSection.roles
        ? (raw['active'] == true ? 'ACTIVE' : 'INACTIVE')
        : _text(raw, 'status');
    subtitle = switch (section) {
      TeamSection.roles => 'Version ${_revision(raw, "version")}',
      TeamSection.staff =>
        '${_text(raw, "email")} · ${_text(raw, "role_name")} · ${_text(raw, "scope_kind")}',
      TeamSection.invitations =>
        raw['expires_at'] == null
            ? ''
            : 'Expires ${_text(raw, "expires_at").split("T").first}',
    };
    permissions = switch (section) {
      TeamSection.roles => (raw['capabilities'] as List).cast<String>(),
      TeamSection.staff => (raw['grants'] as List).map((g) {
        final grant = _object(g);
        return '${grant["deny"] == true ? "Deny" : "Grant"} · ${_text(grant, "capability")} · ${_text(grant, "scope_kind")}';
      }).toList(),
      TeamSection.invitations => <String>[],
    };
  }
  late final String id, title, subtitle, status;
  late final List<String> permissions;
}

typedef TeamPage = ({List<TeamRecord> rows, int? next});

class TeamContext {
  const TeamContext.active(Workspace this.workspace) : setup = null;
  const TeamContext.onboarding(WorkspaceSource this.setup) : workspace = null;
  final Workspace? workspace;
  final WorkspaceSource? setup;
  String get title => workspace?.title ?? setup!.name;
}

extension StaffApi on Gateway {
  static const _business = '/api/v1/business';
  Future<({String org, String bearer})> _teamScope(
    Session account,
    TeamContext context,
  ) async {
    final workspace = context.workspace;
    if (workspace == null) {
      final target = context.setup!;
      final org = target.organisationId;
      if (org == null ||
          target.role != 'REPRESENTATIVE' ||
          target.origin != Origin.business ||
          target.verified) {
        throw Problem.denied;
      }
      final memberships = await workspaceSources(account);
      if (!memberships.any(
        (s) =>
            s.organisationId == org &&
            s.role == 'REPRESENTATIVE' &&
            s.origin == Origin.business &&
            !s.verified,
      )) {
        throw Problem.denied;
      }
      final bearer = await _companyAccess(account, org);
      final result = await _request(
        '$_business/organisation',
        bearer: bearer,
        method: 'GET',
      );
      if (result['organisation_id'] != org ||
          !{'DRAFT', 'KYB_PENDING'}.contains(result['state'])) {
        throw Problem.denied;
      }
      return (org: org, bearer: bearer);
    }
    if (!workspace.active ||
        workspace.kind != WorkspaceKind.business ||
        workspace.role != 'REPRESENTATIVE') {
      throw Problem.denied;
    }
    final sources = await workspaceSources(account);
    final current = sources
        .where(
          (s) =>
              s.origin == Origin.business &&
              s.workspaceId == workspace.id &&
              s.verified &&
              s.role == workspace.role,
        )
        .singleOrNull;
    final org = current?.organisationId;
    if (org == null) throw Problem.denied;
    return (org: org, bearer: await _companyAccess(account, org));
  }

  Future<TeamPage> team(
    Session account,
    TeamContext context,
    TeamSection section,
    int offset,
  ) async {
    final scope = await _teamScope(account, context);
    final result = await _request(
      '$_business/${section.path}',
      method: 'GET',
      bearer: scope.bearer,
      filters: {'limit': 20},
      offset: offset,
    );
    final items = result['items'];
    if (result['offset'] != offset ||
        result['limit'] != 20 ||
        items is! List ||
        items.length > 20) {
      throw Problem.contract;
    }
    final next = result['next_offset'] ?? offset + items.length;
    return (
      rows: items.map((v) => TeamRecord(section, _object(v))).toList(),
      next: next == offset + 20 ? offset + 20 : null,
    );
  }

  Future<String> inviteWorker(
    Session account,
    TeamContext context,
    TeamRecord role,
    List<String> grants,
    String email,
    String reason,
    bool inherit,
    String? approval,
    String key,
  ) async {
    if (grants.isEmpty ||
        grants.length > 100 ||
        grants.toSet().length != grants.length ||
        role.status != 'ACTIVE' ||
        !grants.every(role.permissions.contains)) {
      throw Problem.invalid;
    }
    final scope = await _teamScope(account, context);
    final current = TeamRecord(
      TeamSection.roles,
      await _request(
        '$_business/roles/${role.id}',
        method: 'GET',
        bearer: scope.bearer,
      ),
    );
    if (current.id != role.id ||
        current.status != 'ACTIVE' ||
        current.subtitle != role.subtitle ||
        !grants.every(current.permissions.contains)) {
      throw Problem.conflict;
    }
    final result = await _request(
      '$_business/staff',
      bearer: scope.bearer,
      key: key,
      requiredStatus: 201,
      body: {
        'role_id': role.id,
        'email': email,
        'reason': reason,
        'approval_id': ?approval,
        'grants': [
          for (final value in grants)
            {
              'capability': value,
              'scope_id': scope.org,
              'scope_kind': 'COMPANY',
              'inherit': inherit,
            },
        ],
      },
    );
    _id(result, 'invitation_id');
    if (result['status'] != 'INVITED') throw Problem.contract;
    return _text(result, 'notification_status');
  }

  Future<bool> revokeInvitation(
    Session account,
    TeamContext context,
    String id,
    String reason,
    String key,
  ) async {
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final scope = await _teamScope(account, context);
    final result = await _request(
      '$_business/staff/invitations/$id/revoke',
      bearer: scope.bearer,
      key: key,
      body: {'reason': reason},
    );
    if (result['revoked'] != true) throw Problem.contract;
    return true;
  }
}
