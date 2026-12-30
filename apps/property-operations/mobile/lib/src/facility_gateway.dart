part of 'gateway.dart';

enum FacilityArea {
  equipment('Asset register', 'assets'),
  schedules('Preventive schedules', 'preventive-schedules'),
  reports('Inspection reports', 'observations');

  const FacilityArea(this.label, this.path);
  final String label, path;
}

class FacilityRecord {
  FacilityRecord(this.area, this.raw, String property)
    : id = _id(raw, 'id'),
      propertyId = _id(raw, 'property_id'),
      version = _revision(raw, 'version'),
      status = _text(raw, 'status'),
      label = _text(raw, switch (area) {
        FacilityArea.equipment => 'name',
        FacilityArea.schedules => 'title',
        FacilityArea.reports => 'summary',
      }),
      category = _text(
        raw,
        area == FacilityArea.equipment ? 'asset_type' : 'category',
      ) {
    if (propertyId != property) throw Problem.contract;
    for (final field in ['unit_id', 'asset_id']) {
      if (raw[field] != null) _id(raw, field);
    }
    for (final field in [
      'installed_on',
      'warranty_until',
      'next_service_due',
      'last_serviced_on',
      'last_generated_on',
    ]) {
      if (raw[field] != null) _day(raw, field);
    }
    if (area == FacilityArea.equipment) {
      if (!['ACTIVE', 'RETIRED'].contains(status)) throw Problem.contract;
      if (raw['service_interval_days'] != null) {
        _integer(raw, 'service_interval_days');
      }
    } else if (area == FacilityArea.schedules) {
      _day(raw, 'next_due_on');
      _integer(raw, 'lead_days');
      _integer(raw, 'interval_days');
      if (!['ACTIVE', 'PAUSED', 'RETIRED'].contains(status) ||
          !['LOW', 'NORMAL', 'HIGH'].contains(_text(raw, 'priority'))) {
        throw Problem.contract;
      }
    } else {
      _text(raw, 'kind');
      _text(raw, 'reported_via');
      _text(raw, 'created_at');
    }
  }
  final FacilityArea area;
  final Map<String, dynamic> raw;
  final String id, propertyId, status, label, category;
  final int version;
  bool get canChange => switch (area) {
    FacilityArea.equipment => true,
    FacilityArea.schedules => status != 'RETIRED',
    FacilityArea.reports => !['APPROVED', 'CLOSED'].contains(status),
  };
}

extension FacilityGateway on Gateway {
  String _facilityPath(String property, FacilityArea area) {
    if (!uuidV7.hasMatch(property)) throw Problem.invalid;
    return '/api/v1/owner/properties/$property/${area.path}';
  }

  Future<List<FacilityRecord>> facilities(
    Session s,
    String property,
    FacilityArea area,
  ) async {
    final raw = await _request(
      _facilityPath(property, area),
      method: 'GET',
      bearer: await _ownerBearer(s),
      paginated: true,
      filters: {if (area == FacilityArea.equipment) 'include_retired': 'true'},
    );
    if (_object(raw['page'])['has_more'] != false) throw Problem.contract;
    final list = _leaseList(
      raw['data'],
    ).map((v) => FacilityRecord(area, v, property)).toList();
    if (list.map((v) => v.id).toSet().length != list.length) {
      throw Problem.contract;
    }
    return list;
  }

  Future<FacilityRecord> saveFacility(
    Session s,
    String property,
    FacilityArea area,
    Map<String, dynamic> draft, {
    String? intent,
    FacilityRecord? before,
  }) async {
    var path = _facilityPath(property, area), method = 'POST';
    if (before == null) {
      if (intent == null || area == FacilityArea.reports) throw Problem.invalid;
    } else {
      if (before.propertyId != property ||
          !before.canChange ||
          before.area != area) {
        throw Problem.invalid;
      }
      switch (area) {
        case FacilityArea.equipment:
          path += '/${before.id}';
          method = 'PUT';
        case FacilityArea.schedules:
          path = '/api/v1/owner/preventive-schedules/${before.id}';
          method = 'PATCH';
        case FacilityArea.reports:
          path += '/${before.id}/status';
      }
    }
    final row = FacilityRecord(
      area,
      await _request(
        path,
        method: method,
        body: draft,
        bearer: await _ownerBearer(s),
        version: before?.version,
        key: before == null ? intent : null,
      ),
      property,
    );
    if (before != null && row.id != before.id ||
        draft['status'] != null && row.status != draft['status']) {
      throw Problem.contract;
    }
    return row;
  }
}
