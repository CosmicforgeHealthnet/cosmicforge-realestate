part of 'gateway.dart';

class PushDevice {
  PushDevice(Map<String, dynamic> data)
    : id = _id(data, 'endpoint_id'),
      platform = _text(data, 'platform'),
      lastSeen = _text(data, 'last_seen_at'),
      created = _text(data, 'created_at'),
      version = data['app_version'] == null
          ? null
          : _text(data, 'app_version') {
    if (data['provider'] != 'FCM' ||
        data['status'] != 'ACTIVE' ||
        !platforms.containsKey(platform) ||
        DateTime.tryParse(lastSeen)?.isUtc != true ||
        DateTime.tryParse(created)?.isUtc != true ||
        (version?.length ?? 0) > 128) {
      throw Problem.contract;
    }
  }
  static const platforms = {
    'ANDROID': 'Android',
    'IOS': 'iPhone or iPad',
    'WEB': 'Web browser',
  };
  final String id, platform, lastSeen, created;
  final String? version;
  String get label => '${platforms[platform]} · ${id.substring(id.length - 6)}';
}

extension PushDevices on Gateway {
  static const path = '/api/v1/notifications/push-endpoints';
  Future<List<PushDevice>> pushDevices(Session session) async {
    final result = await _request(
      path,
      method: 'GET',
      bearer: await _ownerBearer(session),
      paginated: true,
    );
    final items = result['data'];
    if (items is! List) throw Problem.contract;
    return items.map((data) => PushDevice(_object(data))).toList();
  }

  Future<bool> revokeDevice(Session session, PushDevice reviewed) async {
    final visible = await pushDevices(session);
    if (!visible.any(
      (d) => d.id == reviewed.id && d.lastSeen == reviewed.lastSeen,
    )) {
      throw Problem.conflict;
    }
    await _request(
      '$path/${reviewed.id}',
      method: 'DELETE',
      requiredStatus: 204,
      bearer: await _ownerBearer(session),
    );
    return true;
  }
}
