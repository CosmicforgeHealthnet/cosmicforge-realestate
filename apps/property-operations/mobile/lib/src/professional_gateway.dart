part of 'gateway.dart';

sealed class ProfessionalItem {
  ProfessionalItem(Map<String, dynamic> raw)
    : id = _id(raw, 'id'),
      service = _text(raw, 'service');
  final String id, service;
}

class Offering extends ProfessionalItem {
  Offering(Map<String, dynamic> raw)
    : people = raw['practitioners'] == null
          ? <Practitioner>[]
          : _leaseList(raw['practitioners']).map(Practitioner._).toList(),
      name = _text(raw, 'provider_name'),
      title = _text(raw, 'title'),
      description = _optional(raw, 'description'),
      notice = _optional(raw, 'notice'),
      verified = raw['verified_firm'] == true,
      accepting = raw['accepting'] == true,
      regions = _strings(raw['jurisdictions']),
      modes = _strings(raw['consultation_modes']),
      super(raw) {
    if (raw['verified_firm'] is! bool || raw['accepting'] is! bool) {
      throw Problem.contract;
    }
  }
  final List<Practitioner> people;
  final String name, title, description, notice;
  final bool verified, accepting;
  final List<String> regions, modes;
  static List<String> _strings(dynamic value) {
    if (value is! List || value.any((item) => item is! String)) {
      throw Problem.contract;
    }
    return List<String>.from(value);
  }
}

class QuoteRequest extends ProfessionalItem {
  QuoteRequest(super.raw)
    : purpose = _text(raw, 'purpose'),
      scope = _text(raw, 'scope'),
      state = _text(raw, 'state'),
      region = _text(raw, 'jurisdiction'),
      currency = _currency(raw);
  final String purpose, scope, state, region, currency;
}

extension ProfessionalGateway on Gateway {
  String newRequestReference() {
    final random = Random.secure();
    final time = DateTime.now().millisecondsSinceEpoch
        .toRadixString(16)
        .padLeft(12, '0');
    final bytes = List<int>.generate(10, (_) => random.nextInt(256));
    bytes[0] = (bytes[0] & 15) | 112;
    bytes[2] = (bytes[2] & 63) | 128;
    final suffix = bytes.map((b) => b.toRadixString(16).padLeft(2, '0')).join();
    return '${time.substring(0, 8)}-${time.substring(8)}-${suffix.substring(0, 4)}-${suffix.substring(4, 8)}-${suffix.substring(8)}';
  }

  String _professionalPath(Session session, Workspace workspace) {
    if (!workspace.active ||
        workspace.id != session.workspaceId ||
        workspace.membershipVersion != session.membershipVersion) {
      throw Problem.denied;
    }
    final area = workspace.kind == WorkspaceKind.individual
        ? 'personal'
        : 'business';
    return '${Gateway._po}/$area/professional-services';
  }

  Future<OwnerPage<ProfessionalItem>> professionalPage(
    Session session,
    Workspace workspace, {
    required bool requests,
    String? region,
    String? cursor,
  }) async {
    final path = _professionalPath(session, workspace);
    final data = await _request(
      '$path/${requests ? "requests" : "offerings"}',
      method: 'GET',
      bearer: session.accessToken,
      filters: {
        'limit': 20,
        'cursor': ?cursor,
        if (!requests && region != null) 'jurisdiction': region,
      },
    );
    final items = data['items'], next = data['next_cursor'];
    if (items is! List ||
        items.length > 20 ||
        next != null &&
            (next is! String ||
                next.isEmpty ||
                next.length > 512 ||
                next == cursor)) {
      throw Problem.contract;
    }
    return (
      rows: items
          .map<ProfessionalItem>(
            (raw) =>
                requests ? QuoteRequest(_object(raw)) : Offering(_object(raw)),
          )
          .toList(),
      next: next as String?,
    );
  }

  Future<Offering> offering(
    Session session,
    Workspace workspace,
    Offering item,
  ) async {
    final path = _professionalPath(session, workspace);
    final result = Offering(
      await _request(
        '$path/offerings/${item.id}',
        method: 'GET',
        bearer: session.accessToken,
      ),
    );
    if (item.id != result.id) {
      throw Problem.contract;
    }
    return result;
  }

  Future<OwnerPage<PropertySummary>> mappedProperties(
    Session session,
    Workspace workspace,
    String? after,
  ) async {
    _professionalPath(session, workspace);
    if (!uuidV7.hasMatch(workspace.id) ||
        after != null && !uuidV7.hasMatch(after)) {
      throw Problem.invalid;
    }
    final data = await _request(
      '${Gateway._po}/workspaces/${workspace.id}/properties',
      after: after,
      bearer: session.accessToken,
      method: 'GET',
    );
    final items = data['items'];
    if (items is! List || items.length > 50) {
      throw Problem.contract;
    }
    final next = data['next_cursor'] == null ? null : _id(data, 'next_cursor');
    final rows = items.map((raw) => _property(_object(raw))).toList();
    if (next != null &&
        (rows.isEmpty || rows.last.id != next || next == after)) {
      throw Problem.contract;
    }
    return (rows: rows, next: next);
  }

  Future<QuoteRequest> requestQuote(
    Session session,
    Workspace workspace,
    Offering item,
    PropertySummary property,
    String region,
    String name,
    String purpose,
    String scope,
    String intent,
  ) async {
    final path = _professionalPath(session, workspace);
    if (!item.accepting ||
        !item.regions.contains(region) ||
        !uuidV7.hasMatch(property.id) ||
        !uuidV7.hasMatch(intent)) {
      throw Problem.invalid;
    }
    final result = QuoteRequest(
      await _request(
        '$path/requests',
        bearer: session.accessToken,
        key: intent,
        body: {
          'origin_type': 'PROPERTY_ENQUIRY',
          'origin_id': intent,
          'party_role': 'OWNER',
          'currency': 'NGN',
          'confidential': true,
          'offering_id': item.id,
          'service': item.service,
          'property_ref': property.id,
          'jurisdiction': region,
          'requester_name': name,
          'purpose': purpose,
          'scope': scope,
        },
      ),
    );
    if (result.service != item.service ||
        result.region != region ||
        result.currency != 'NGN') {
      throw Problem.contract;
    }
    return result;
  }
}
