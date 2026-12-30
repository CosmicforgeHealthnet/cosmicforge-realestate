part of 'gateway.dart';

const accessibilityChoices = [
  'SCREEN_READER',
  'LARGE_TEXT',
  'HIGH_CONTRAST',
  'CAPTIONS',
  'ASSISTED_USE',
  'SIMPLE_LANGUAGE',
];
const preferredChannels = {
  'EMAIL': 'Email',
  'SMS': 'Text message',
  'PUSH': 'Push notification',
  'IN_APP': 'In the app',
};
const contactTypes = {
  'EMAIL': 'Additional email',
  'PHONE': 'Additional phone',
  'EMERGENCY': 'Emergency contact',
  'TRUSTED': 'Trusted contact',
};

class PersonalProfile {
  PersonalProfile(this.raw)
    : owner = _id(raw, 'account_id'),
      version = _integer(raw, 'version') {
    if (version < 0 ||
        raw['display_name'] is! String ||
        raw['public_profile'] is! bool ||
        raw['marketing_opt_in'] is! bool ||
        !preferredChannels.containsKey(raw['preferred_channel']) ||
        raw['languages'] is! List ||
        raw['accessibility_needs'] is! List) {
      throw Problem.contract;
    }
    _text(raw, 'timezone');
    DateTime.parse(_text(raw, 'updated_at'));
    if (raw['avatar_media_id'] != null) _id(raw, 'avatar_media_id');
    for (final v in raw['accessibility_needs']) {
      if (!accessibilityChoices.contains(v)) throw Problem.contract;
    }
  }
  final InboxRow raw;
  final String owner;
  final int version;
}

class PrivateContact {
  PrivateContact(this.raw) : id = _id(raw, 'id') {
    if (!contactTypes.containsKey(raw['contact_type']) ||
        raw['verified'] is! bool ||
        raw['email'] == null && raw['phone'] == null) {
      throw Problem.contract;
    }
    DateTime.parse(_text(raw, 'created_at'));
  }
  final InboxRow raw;
  final String id;
  String get title =>
      raw['name'] ?? raw['label'] ?? raw['email'] ?? raw['phone'];
}

class OwnerEligibility {
  OwnerEligibility(this.raw) : gates = _leaseList(raw['gates']) {
    _id(raw, 'account_id');
    for (final key in [
      'status',
      'identity_verification_status',
      'activation_rule',
      'policy_version',
    ]) {
      _text(raw, key);
    }
    for (final date in [
      'identity_verification_expires_at',
      'closure_effective_at',
    ]) {
      if (raw[date] != null) {
        DateTime.parse(_text(raw, date));
      }
    }
    final seen = <String>{};
    if (gates.isEmpty) {
      throw Problem.contract;
    }
    for (final gate in gates) {
      final missing = gate['missing'];
      if (!seen.add(_text(gate, 'action')) ||
          missing is! List ||
          missing.any((v) => v is! String || v.isEmpty) ||
          gate['allowed'] != missing.isEmpty) {
        throw Problem.contract;
      }
    }
  }
  final InboxRow raw;
  final List<InboxRow> gates;
}

extension OwnerInformation on Gateway {
  Future<OwnerEligibility> ownerEligibility(Session s) async =>
      OwnerEligibility(
        await _request(
          '/api/v1/owner/account/status',
          method: 'GET',
          bearer: await _ownerBearer(s),
        ),
      );
  static const _path = '/api/v1/owner/profile';
  Future<PersonalProfile> personalProfile(
    Session s, {
    PersonalProfile? before,
    InboxRow? input,
    String? key,
  }) async {
    final bearer = await _ownerBearer(s);
    final current = PersonalProfile(
      await _request(_path, method: 'GET', bearer: bearer),
    );
    if (input == null) return current;
    if (before == null ||
        before.owner != current.owner ||
        before.version != current.version ||
        key == null) {
      throw Problem.conflict;
    }
    final saved = PersonalProfile(
      await _request(
        _path,
        method: 'PATCH',
        bearer: bearer,
        version: current.version,
        key: key,
        body: input,
      ),
    );
    if (saved.version != current.version + 1 || saved.owner != current.owner) {
      throw Problem.contract;
    }
    return saved;
  }

  Future<List<PrivateContact>> privateContacts(Session s) async {
    final rows = await _request(
      '$_path/contacts',
      method: 'GET',
      bearer: await _ownerBearer(s),
      paginated: true,
    );
    return _leaseList(rows['data']).map(PrivateContact.new).toList();
  }

  Future<PrivateContact> addPrivateContact(
    Session s,
    InboxRow input,
    String key,
  ) async {
    final email = input['email'] as String?,
        phone = input['phone'] as String?,
        type = input['contact_type'];
    if (!contactTypes.containsKey(type) ||
        email == null && phone == null ||
        type == 'EMAIL' && email == null ||
        type == 'PHONE' && phone == null ||
        phone != null && !RegExp(r'^\+[1-9][0-9]{6,14}$').hasMatch(phone) ||
        email != null &&
            !RegExp(r'^[^\s@]+@[^\s@]+\.[^\s@]+$').hasMatch(email)) {
      throw Problem.invalid;
    }
    final saved = PrivateContact(
      await _request(
        '$_path/contacts',
        bearer: await _ownerBearer(s),
        body: input,
        key: key,
      ),
    );
    if (saved.raw['contact_type'] != type ||
        saved.raw['email'] != email?.toLowerCase() ||
        saved.raw['phone'] != phone) {
      throw Problem.contract;
    }
    return saved;
  }

  Future<bool> removePrivateContact(
    Session s,
    PrivateContact contact,
    String key,
  ) async {
    final data = await _request(
      '$_path/contacts/${contact.id}',
      method: 'DELETE',
      body: {},
      bearer: await _ownerBearer(s),
      key: key,
    );
    if (data['id'] != contact.id || data['removed'] != true) {
      throw Problem.contract;
    }
    return true;
  }
}
