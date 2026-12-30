part of 'gateway.dart';

class CompanyPerformance {
  CompanyPerformance(
    Map<String, dynamic> raw,
    PropertyDetails property,
    String from,
    String to,
  ) : title = property.title {
    if (property.kind != WorkspaceKind.business ||
        _id(raw, 'property_id') != property.sourceId ||
        _day(raw, 'date_from') != from ||
        _day(raw, 'date_to') != to) {
      throw Problem.contract;
    }
    for (final name in [
      'available_room_nights',
      'sold_room_nights',
      'occupancy_bps',
      'cancellation_rate_bps',
      'no_show_rate_bps',
    ]) {
      if (!raw.containsKey(name)) {
        throw Problem.contract;
      }
      final value = raw[name];
      if (value != null && (value is! int || value < 0)) {
        throw Problem.contract;
      }
      values[name] = value as int?;
    }
  }
  final String title;
  final values = <String, int?>{};
}

extension BusinessAnalytics on Gateway {
  Future<CompanyPerformance> performance(
    Session account,
    Workspace workspace,
    PropertyDetails property,
    String from,
    String to,
  ) async {
    if (!workspace.active ||
        workspace.kind != WorkspaceKind.business ||
        property.kind != workspace.kind ||
        property.sourceId == null ||
        from.compareTo(to) > 0) {
      throw Problem.denied;
    }
    final sources = await workspaceSources(account);
    final company = sources
        .where(
          (item) =>
              item.verified &&
              item.workspaceId == workspace.id &&
              item.origin == Origin.business &&
              item.role == workspace.role,
        )
        .singleOrNull;
    final org = company?.organisationId;
    if (org == null) {
      throw Problem.denied;
    }
    final data = await _request(
      '/api/v1/business/dashboards',
      method: 'GET',
      bearer: await _companyAccess(account, org),
      filters: {
        'property_id': property.sourceId,
        'date_from': from,
        'date_to': to,
      },
    );
    return CompanyPerformance(data, property, from, to);
  }
}
