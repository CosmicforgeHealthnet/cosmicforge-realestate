part of 'gateway.dart';

class PropertyProfile {
  PropertyProfile(Map<String, dynamic> raw, String expected)
    : id = _id(raw, 'id'),
      title = _text(raw, 'title'),
      version = _revision(raw, 'version'),
      status = _text(raw, 'status'),
      type = _text(raw, 'property_type'),
      description = _optional(raw, 'description'),
      timezone = _text(raw, 'timezone') {
    if (id != expected) {
      throw Problem.contract;
    }
    final location = raw['address'];
    if (location != null) {
      final data = _object(location);
      address =
          [
                'line1',
                'line2',
                'city',
                'state_region',
                'postal_code',
                'country_code',
              ]
              .map((key) => _optional(data, key))
              .where((v) => v.isNotEmpty)
              .join(', ');
    }
    for (final key in [
      'bedrooms',
      'bathrooms',
      'floor_area_sqm',
      'year_built',
    ]) {
      if (raw[key] != null) {
        dimensions[key] = _integer(raw, key);
      }
    }
  }
  final String id, title, status, type, description, timezone;
  String address = '';
  final dimensions = <String, int>{};
  final int version;
}

const unitTypes = [
  'BUILDING',
  'BLOCK',
  'FLOOR',
  'UNIT',
  'ROOM',
  'SHOP',
  'OFFICE',
  'WAREHOUSE',
  'OTHER',
];

class OwnerUnit {
  OwnerUnit(Map<String, dynamic> raw, String expected)
    : id = _id(raw, 'id'),
      property = _id(raw, 'property_id'),
      version = _revision(raw, 'version'),
      label = _text(raw, 'label'),
      parent = raw['parent_unit_id'] == null
          ? null
          : _id(raw, 'parent_unit_id'),
      type = _text(raw, 'unit_type'),
      status = _text(raw, 'status') {
    if (property != expected || parent == id || !unitTypes.contains(type)) {
      throw Problem.contract;
    }
    for (final key in [
      'bedrooms',
      'bathrooms',
      'floor_area_sqm',
      'floor_number',
    ]) {
      if (raw[key] != null) {
        dimensions[key] = _integer(raw, key);
      }
    }
  }
  final String id, property, label, status, type;
  final String? parent;
  final int version;
  final dimensions = <String, int>{};
}

class PropertyEvent {
  PropertyEvent(Map<String, dynamic> raw)
    : id = _id(raw, 'id'),
      event = _text(raw, 'event_type'),
      summary = _optional(raw, 'summary'),
      at = _text(raw, 'occurred_at');
  final String id, event, summary, at;
}

extension PropertyRegister on Gateway {
  String _register(String id) {
    if (!uuidV7.hasMatch(id)) {
      throw Problem.invalid;
    }
    return '/api/v1/owner/properties/$id';
  }

  Future<PropertyProfile> propertyDetails(Session account, String id) async =>
      PropertyProfile(
        await _request(
          _register(id),
          method: 'GET',
          bearer: await _ownerBearer(account),
        ),
        id,
      );
  Future<PropertyProfile> updateProfile(
    Session account,
    PropertyProfile profile,
    Map<String, dynamic> draft,
  ) async {
    final result = PropertyProfile(
      await _request(
        _register(profile.id),
        method: 'PATCH',
        bearer: await _ownerBearer(account),
        version: profile.version,
        body: draft,
      ),
      profile.id,
    );
    if (result.version <= profile.version) {
      throw Problem.contract;
    }
    return result;
  }

  Future<PropertyProfile> archiveProperty(
    Session account,
    String id,
    String reason,
    String intent,
  ) async {
    final profile = PropertyProfile(
      await _request(
        '${_register(id)}/archive',
        body: {'reason': reason},
        key: intent,
        bearer: await _ownerBearer(account),
      ),
      id,
    );
    if (profile.status != 'ARCHIVED') {
      throw Problem.contract;
    }
    return profile;
  }

  Future<OwnerPage<PropertyEvent>> propertyHistory(
    Session account,
    String id,
    String? cursor,
  ) {
    if (!uuidV7.hasMatch(id)) {
      throw Problem.invalid;
    }
    return _records(
      account,
      'properties/$id/history',
      PropertyEvent.new,
      cursor,
    );
  }

  Future<List<OwnerUnit>> units(
    Session account,
    String id,
    bool archived,
  ) async {
    final data = await _request(
      '${_register(id)}/units',
      method: 'GET',
      bearer: await _ownerBearer(account),
      filters: {'include_archived': archived},
      paginated: true,
    );
    final items = data['data'];
    if (items is! List || _object(data['page'])['has_more'] != false) {
      throw Problem.contract;
    }
    return items.map((item) => OwnerUnit(_object(item), id)).toList();
  }

  Future<OwnerUnit> saveUnit(
    Session account,
    String property,
    Map<String, dynamic> draft, {
    OwnerUnit? unit,
    String? intent,
  }) async {
    if (unit != null && unit.property != property ||
        unit == null && intent == null) {
      throw Problem.invalid;
    }
    final path = '${_register(property)}/units';
    final raw = await _request(
      unit == null ? path : '$path/${unit.id}',
      method: unit == null ? 'POST' : 'PATCH',
      bearer: await _ownerBearer(account),
      body: draft,
      key: intent,
      version: unit?.version,
    );
    final result = OwnerUnit(raw, property);
    if (unit != null &&
            (result.id != unit.id || result.version <= unit.version) ||
        unit == null && result.parent != draft['parent_unit_id']) {
      throw Problem.contract;
    }
    return result;
  }
}
