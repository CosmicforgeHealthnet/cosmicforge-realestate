part of 'gateway.dart';

enum CompanyLevel {
  regions('Region'),
  branches('Branch'),
  departments('Department'),
  teams('Team');

  const CompanyLevel(this.label);
  final String label;
  CompanyLevel? get child => index == 3 ? null : values[index + 1];
  CompanyLevel? get parent => index == 0 ? null : values[index - 1];
  String? get parentKey =>
      parent == null ? null : '${parent!.label.toLowerCase()}_id';
  List<String> get statuses => [
    'ACTIVE',
    if (this == branches) 'SUSPENDED',
    'ARCHIVED',
  ];
}

extension HierarchyGrants on MemberAuthority {
  bool get structureRead =>
      grants.any((g) => g['capability'] == 'hierarchy:read' && !g['deny']);
  bool structureWrite([CompanyLevel? type, String? target]) {
    final matches = grants.where(
      (g) =>
          g['capability'] == 'hierarchy:write' &&
          (g['scope_kind'] == 'COMPANY' &&
                  g['scope_id'] == org &&
                  (type == null || g['inherit'] == true) ||
              type != null &&
                  g['scope_kind'] == type.label.toUpperCase() &&
                  g['scope_id'] == target),
    );
    return matches.any((g) => g['deny'] == false) &&
        !matches.any((g) => g['deny'] == true);
  }
}

class CompanyUnit {
  CompanyUnit(this.level, this.member, Map<String, dynamic> row)
    : id = _id(row, 'id'),
      name = _text(row, 'name'),
      version = _revision(row, 'version'),
      status = _text(row, 'status') {
    if (_id(row, 'organisation_id') != member.org ||
        !level.statuses.contains(status)) {
      throw Problem.contract;
    }
    if (level == CompanyLevel.branches) {
      zone = _text(row, 'timezone');
      currency = _currency(row);
    }
    final k = level.parentKey;
    if (k != null && (row[k] != null || level != CompanyLevel.branches)) {
      parent = _id(row, k);
    }
  }
  final CompanyLevel level;
  final MemberAuthority member;
  final String id, name, status;
  final int version;
  String? zone, currency, parent;
  bool get editable => member.structureWrite(level, id);
}

class CompanyUnits {
  CompanyUnits(
    this.level,
    this.member,
    Map<String, dynamic> data,
    this.offset,
    String? status,
  ) {
    rows = _leaseList(
      data['items'],
    ).map((v) => CompanyUnit(level, member, v)).toList();
    final n = _integer(data, 'next_offset');
    if (!member.structureRead ||
        offset < 0 ||
        offset > 100000 ||
        data['offset'] != offset ||
        data['limit'] != 20 ||
        n < offset + rows.length ||
        n > offset + 20 ||
        rows.any((v) => status != null && v.status != status)) {
      throw Problem.contract;
    }
    next = n == offset + 20 && offset < 100000 ? n : null;
  }
  final int offset;
  final CompanyLevel level;
  final MemberAuthority member;
  late final List<CompanyUnit> rows;
  late final int? next;
}

extension HierarchyGateway on Gateway {
  Future<({String bearer, MemberAuthority me})> _structureAccess(
    Session account,
    Workspace ws,
  ) async {
    final grant = await _authorityAccess(account, ws);
    if (!grant.me.structureRead) throw Problem.denied;
    return grant;
  }

  Future<CompanyUnits> companyUnits(
    Session account,
    Workspace ws,
    CompanyLevel level,
    int offset,
    String? status,
  ) async {
    if (offset < 0 ||
        offset > 100000 ||
        status != null && !level.statuses.contains(status)) {
      throw Problem.invalid;
    }
    final grant = await _structureAccess(account, ws);
    final data = await _request(
      '/api/v1/business/${level.name}',
      bearer: grant.bearer,
      method: 'GET',
      filters: {'limit': 20, 'offset': offset, 'status': ?status},
    );
    return CompanyUnits(level, grant.me, data, offset, status);
  }

  Future<CompanyUnit> _readUnit(
    ({String bearer, MemberAuthority me}) grant,
    CompanyLevel level,
    String id,
  ) async {
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final data = await _request(
      '/api/v1/business/${level.name}/$id',
      bearer: grant.bearer,
      method: 'GET',
    );
    final row = CompanyUnit(level, grant.me, data);
    if (row.id != id) throw Problem.contract;
    return row;
  }

  Future<CompanyUnit> companyUnit(
    Session account,
    Workspace ws,
    CompanyLevel level,
    String id,
  ) async => _readUnit(await _structureAccess(account, ws), level, id);
  Future<CompanyUnit> saveCompanyUnit(
    Session account,
    Workspace ws,
    CompanyLevel level,
    String name,
    String intent, {
    CompanyUnit? existing,
    CompanyUnit? under,
    String? status,
    String? currency,
    String? zone,
  }) async {
    if (name.trim().isEmpty ||
        utf8.encode(name.trim()).length > 200 ||
        name.contains('\u0000') ||
        status != null &&
            (!level.statuses.contains(status) || existing == null) ||
        level != CompanyLevel.branches && (currency != null || zone != null) ||
        currency != null && !RegExp(r'^[A-Z]{3}$').hasMatch(currency) ||
        zone != null && (zone.isEmpty || zone.length > 100) ||
        existing != null && (under != null || existing.level != level) ||
        under != null && under.level != level.parent) {
      throw Problem.invalid;
    }
    final grant = await _structureAccess(account, ws);
    final me = grant.me;
    final body = <String, dynamic>{
      'name': name.trim(),
      'timezone': ?zone,
      'currency': ?currency,
    };
    String path = '/api/v1/business/${level.name}';
    if (existing != null) {
      if (existing.member.org != me.org ||
          !me.structureWrite(level, existing.id)) {
        throw Problem.denied;
      }
      final current = await _readUnit(grant, level, existing.id);
      if (current.version != existing.version) throw Problem.conflict;
      path += '/${existing.id}';
      body['version'] = existing.version;
      if (status != null && status != current.status) {
        if (!me.structureWrite()) throw Problem.denied;
        body['status'] = status;
      }
    } else if (under != null) {
      if (under.member.org != me.org ||
          !me.structureWrite(under.level, under.id)) {
        throw Problem.denied;
      }
      final current = await _readUnit(grant, under.level, under.id);
      if (current.status != 'ACTIVE' || current.version != under.version) {
        throw Problem.conflict;
      }
      body[level.parentKey!] = under.id;
    } else if (!me.structureWrite() || level.index > 1) {
      throw Problem.denied;
    }
    final value = CompanyUnit(
      level,
      me,
      await _request(
        path,
        bearer: grant.bearer,
        method: existing == null ? 'POST' : 'PATCH',
        body: body,
        key: intent,
      ),
    );
    if (value.name != name.trim() ||
        existing != null &&
            (value.id != existing.id || value.version <= existing.version) ||
        existing == null && value.version != 1 ||
        under != null && value.parent != under.id ||
        status != null && value.status != status) {
      throw Problem.contract;
    }
    return value;
  }
}
