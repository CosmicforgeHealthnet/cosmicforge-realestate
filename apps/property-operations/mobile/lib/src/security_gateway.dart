part of 'gateway.dart';

enum SecuritySection {
  sessions('Active sessions', 'sessions'),
  devices('Sign-in devices', 'devices'),
  events('Security activity', 'security-events'),
  methods('Sign-in methods', 'mfa');

  const SecuritySection(this.label, this.path);
  final String label, path;
}

enum SecurityDecision {
  end(
    'End session',
    'The selected session will lose access. Your current session stays open.',
    'Session ended.',
  ),
  remove(
    'Remove device',
    'All sessions on this device will be signed out.',
    'Device access revoked.',
  ),
  trust(
    'Trust device',
    'Only trust a device you control. Verification still applies.',
    'Device marked trusted.',
  );

  const SecurityDecision(this.label, this.effect, this.message);
  final String label, effect, message;
}

String _securityDate(_Json row, String field) {
  final value = _text(row, field);
  if (DateTime.tryParse(value)?.isUtc != true) {
    throw Problem.contract;
  }
  return value;
}

bool _securityFlag(_Json row, String field) {
  final value = row[field];
  if (value is! bool) {
    throw Problem.contract;
  }
  return value;
}

class SecurityItem {
  const SecurityItem._(
    this.id,
    this.title,
    this.fields,
    this.dates, {
    this.current = false,
    this.trusted = false,
    this.device,
    this.last,
  });
  final String id, title;
  final List<String> fields;
  final Map<String, String> dates;
  final bool current, trusted;
  final String? device, last;
  String get label => '$title · ${id.substring(id.length - 6)}';

  factory SecurityItem._session(_Json data) {
    final updated = _securityDate(data, 'last_refreshed_at');
    return SecurityItem._(
      _id(data, 'session_id'),
      data['device_name'] as String? ??
          data['device_platform'] as String? ??
          'Session',
      [
        _text(data, 'auth_method'),
        if (data['mfa_method'] != null) _text(data, 'mfa_method'),
      ],
      {'Last refreshed': updated, 'Expires': _securityDate(data, 'expires_at')},
      current: _securityFlag(data, 'current'),
      device: data['device_id'] == null ? null : _id(data, 'device_id'),
      last: updated,
    );
  }
  factory SecurityItem._device(_Json data, String? current) {
    final id = _id(data, 'device_id');
    final updated = _securityDate(data, 'last_seen_at');
    return SecurityItem._(
      id,
      data['name'] as String? ?? _text(data, 'platform'),
      [],
      {
        'First seen': _securityDate(data, 'first_seen_at'),
        'Last seen': updated,
      },
      current: current == id,
      trusted: _securityFlag(data, 'trusted'),
      last: updated,
    );
  }
  factory SecurityItem._event(_Json data) => SecurityItem._(
    _id(data, 'event_id'),
    _text(data, 'event_type'),
    [],
    {'Recorded': _securityDate(data, 'occurred_at')},
  );
}

class SecurityPage {
  const SecurityPage(
    this.rows, {
    this.cursor,
    this.enabled,
    this.codes,
    this.options = const [],
  });
  final List<SecurityItem> rows;
  final String? cursor;
  final bool? enabled;
  final int? codes;
  final List<String> options;
}

extension AccountSecurityGateway on Gateway {
  static const _me = '/api/v1/owner/me/';
  Future<SecurityPage> securityPage(
    Session account,
    SecuritySection section, {
    String? cursor,
  }) async {
    if (cursor != null &&
        (cursor.isEmpty ||
            cursor.length > 512 ||
            section != SecuritySection.events)) {
      throw Problem.invalid;
    }
    final bearer = await _ownerBearer(account);
    Future<_Json> get(SecuritySection type) => _request(
      '$_me${type.path}',
      method: 'GET',
      bearer: bearer,
      filters: type == SecuritySection.events
          ? {'limit': 20, 'cursor': ?cursor}
          : null,
      paginated: true,
    );
    List<_Json> rows(_Json envelope, int max) {
      final list = envelope['data'];
      if (list is! List || list.length > max) {
        throw Problem.contract;
      }
      return list.map((v) => _object(v)).toList();
    }

    final response = await get(section);
    switch (section) {
      case SecuritySection.sessions:
        return SecurityPage(
          rows(response, 100).map(SecurityItem._session).toList(),
        );
      case SecuritySection.devices:
        final active = rows(
          await get(SecuritySection.sessions),
          100,
        ).map(SecurityItem._session);
        final current = active.where((v) => v.current).firstOrNull?.device;
        return SecurityPage(
          rows(
            response,
            100,
          ).map((v) => SecurityItem._device(v, current)).toList(),
        );
      case SecuritySection.events:
        final page = _object(response['page']);
        final next = _securityFlag(page, 'has_more')
            ? _text(page, 'next_cursor')
            : null;
        if (next != null &&
            (next.isEmpty || next.length > 512 || next == cursor)) {
          throw Problem.contract;
        }
        return SecurityPage(
          rows(response, 20).map(SecurityItem._event).toList(),
          cursor: next,
        );
      case SecuritySection.methods:
        final data = _object(response['data']);
        final codes = data['recovery_codes_remaining'],
            options = data['fallback_methods'];
        if (codes is! int ||
            codes < 0 ||
            options is! List ||
            options.any((v) => v is! String || v.isEmpty)) {
          throw Problem.contract;
        }
        return SecurityPage(
          [],
          enabled: _securityFlag(data, 'totp_enabled'),
          codes: codes,
          options: options.cast<String>(),
        );
    }
  }

  Future<bool> securityDecision(
    Session account,
    SecurityItem reviewed,
    SecurityDecision action,
  ) async {
    final end = action == SecurityDecision.end;
    final trust = action == SecurityDecision.trust;
    final section = end ? SecuritySection.sessions : SecuritySection.devices;
    final page = await securityPage(account, section);
    final target = page.rows.where((row) => row.id == reviewed.id).firstOrNull;
    if (target == null ||
        target.last != reviewed.last ||
        target.trusted != reviewed.trusted ||
        (trust ? target.trusted : target.current)) {
      throw Problem.conflict;
    }
    final result = await _request(
      '$_me${section.path}/${target.id}${trust ? "/trust" : ""}',
      method: trust ? 'POST' : 'DELETE',
      bearer: await _ownerBearer(account),
      requiredStatus: trust ? 200 : 204,
    );
    if (trust &&
        (_id(result, 'device_id') != target.id ||
            !_securityFlag(result, 'trusted'))) {
      throw Problem.contract;
    }
    return true;
  }
}
