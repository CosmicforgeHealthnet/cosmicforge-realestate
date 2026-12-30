part of 'gateway.dart';

const linkProducts = {
  'marketplace': 'Marketplace',
  'property-manager': 'Property Manager',
  'professional-services': 'Professional Services',
  'artisan': 'Artisan',
};
const linkRights = {
  'profile.basic': 'Basic profile',
  'identity.status': 'Identity status',
  'acquisitions.read': 'Read acquisitions',
  'properties.read': 'Read properties',
  'projects.read': 'Read projects',
  'records.read': 'Read records',
  'engagements.read': 'Read engagements',
};
const linkActions = {
  'approve': 'Approve request',
  'reject': 'Decline request',
  'cancel': 'Withdraw request',
  'report': 'Report request',
  'revoke': 'End link',
  'flag': 'Report link',
  'restore': 'Restore sharing',
};
const linkReasons = ['NOT_ME', 'ACCOUNT_COMPROMISED', 'FRAUD', 'UNWANTED'];
List<String> rightsFor(String product) => linkRights.keys
    .where(
      (v) => switch (v) {
        'acquisitions.read' => product == 'marketplace',
        'engagements.read' =>
          product == 'professional-services' || product == 'artisan',
        _ => linkProducts.containsKey(product),
      },
    )
    .toList();

enum LinkPage {
  connected('Linked accounts', 'account-links'),
  requests('Requests', 'link-requests'),
  history('Consent history', 'account-links/history'),
  notices('Notices', 'account-links/notices');

  const LinkPage(this.label, this.path);
  final String label, path;
}

final _idPattern = RegExp(r'^(?=.*[2-9])(?=.*[A-Z])[A-HJ-NP-Z2-9]{10}$');

class OwnestoIdentity {
  OwnestoIdentity(Map<String, dynamic> o)
    : number = _optional(o, 'ownesto_id'),
      enabled = o['can_link'] == true {
    if (o['product'] != 'property-operations' ||
        o['can_link'] is! bool ||
        (o['status'] == 'ASSIGNED'
            ? !_idPattern.hasMatch(number)
            : o['status'] != 'PENDING' || number.isNotEmpty || enabled)) {
      throw Problem.contract;
    }
  }
  final String number;
  final bool enabled;
}

class LinkedItem {
  LinkedItem(this.page, Map<String, dynamic> o)
    : id = _id(o, 'id'),
      product = _text(o, 'product'),
      name = _optional(o, 'masked_name'),
      number = _optional(o, 'ownesto_id'),
      state = _optional(o, 'state'),
      sharing = _optional(o, 'sharing'),
      purpose = _optional(o, 'purpose'),
      direction = _optional(o, 'direction'),
      reason = _optional(o, 'reason'),
      message = _optional(o, 'message'),
      actor = _optional(o, 'by'),
      action = _optional(o, 'action'),
      expires = _localMoment(o, 'expires_at'),
      hash = _optional(o, 'consent_hash'),
      restore = o['can_restore'] == true,
      version = o['version'] == null ? 0 : _revision(o, 'version'),
      at =
          _localMoment(o, switch (page) {
            LinkPage.requests => 'created_at',
            LinkPage.connected => 'approved_at',
            _ => 'occurred_at',
          }) ??
          (throw Problem.contract) {
    final values = o['scopes'] ?? [];
    if (!linkProducts.containsKey(product) ||
        values is! List ||
        !values.every(rightsFor(product).contains)) {
      throw Problem.contract;
    }
    rights = values.cast<String>();
    if (page == LinkPage.requests &&
        (version <= 0 ||
            rights.isEmpty ||
            expires == null ||
            !['INCOMING', 'OUTGOING'].contains(direction) ||
            ![
              'PENDING',
              'APPROVED',
              'REJECTED',
              'CANCELLED',
              'EXPIRED',
              'REVIEW',
            ].contains(state) ||
            direction == 'INCOMING' &&
                (!_idPattern.hasMatch(number) ||
                    !RegExp(r'^[0-9a-fA-F]{64}$').hasMatch(hash)))) {
      throw Problem.contract;
    }
    if (page == LinkPage.connected &&
        (version <= 0 ||
            rights.isEmpty ||
            !_idPattern.hasMatch(number) ||
            !['ACTIVE', 'SUSPENDED', 'REVOKED'].contains(state) ||
            !['OPEN', 'HELD'].contains(sharing))) {
      throw Problem.contract;
    }
  }
  final LinkPage page;
  final String id,
      product,
      name,
      number,
      state,
      sharing,
      purpose,
      direction,
      reason,
      message,
      actor,
      action,
      hash;
  final int version;
  final bool restore;
  final DateTime at;
  final DateTime? expires;
  late final List<String> rights;
  List<String> get actions {
    if (page == LinkPage.requests &&
        state == 'PENDING' &&
        expires!.isAfter(DateTime.now())) {
      return direction == 'INCOMING'
          ? ['approve', 'reject', 'report']
          : ['cancel'];
    }
    if (page != LinkPage.connected || state == 'REVOKED') return [];
    return [
      'revoke',
      if (state == 'ACTIVE') 'flag',
      if (state == 'SUSPENDED' && restore) 'restore',
    ];
  }
}

extension AccountLinkGateway on Gateway {
  Future<OwnestoIdentity> ownestoID(Session s) async => OwnestoIdentity(
    await _request(
      '${Gateway._po}/me/ownesto-id',
      method: 'GET',
      bearer: s.accessToken,
    ),
  );
  Future<({List<LinkedItem> items, String? before})> links(
    Session s,
    LinkPage page, {
    String? before,
    bool ended = false,
  }) async {
    if (before != null && !uuidV7.hasMatch(before)) throw Problem.invalid;
    final result = await _request(
      '${Gateway._po}/${page.path}',
      method: 'GET',
      bearer: s.accessToken,
      paginated: true,
      filters: {
        'limit': 21,
        'before': ?before,
        if (page == LinkPage.connected && ended) 'ended': 'true',
      },
    );
    final rows = result['data'];
    if (rows is! List || rows.length > 21) throw Problem.contract;
    final items = rows
        .take(20)
        .map((v) => LinkedItem(page, _object(v)))
        .toList();
    return (items: items, before: rows.length == 21 ? items.last.id : null);
  }

  Future<String> linkCode(Session s, String via, String address) async {
    if (!['email', 'phone'].contains(via) || address.trim().isEmpty) {
      throw Problem.invalid;
    }
    final data = await _request(
      '${Gateway._po}/link-requests/contact-codes',
      bearer: s.accessToken,
      body: {via: address.trim()},
      requiredStatus: 202,
    );
    return _id(data, 'challenge_id');
  }

  Future<bool> verifyLinkCode(Session s, String challenge, String code) async {
    if (!uuidV7.hasMatch(challenge) || !RegExp(r'^[0-9]{6}$').hasMatch(code)) {
      throw Problem.invalid;
    }
    final data = await _request(
      '${Gateway._po}/link-requests/contact-codes/verify',
      bearer: s.accessToken,
      body: {'challenge_id': challenge, 'code': code},
    );
    if (_id(data, 'contact_challenge_id') != challenge) throw Problem.contract;
    return true;
  }

  Future<LinkedItem> requestLink(
    Session s,
    String product,
    String via,
    String value,
    String? proof,
    String purpose,
    List<String> rights,
    String key,
  ) async {
    final address = via == 'ownesto_id'
        ? value.trim().toUpperCase()
        : value.trim();
    if (!linkProducts.containsKey(product) ||
        rights.isEmpty ||
        !rights.every(rightsFor(product).contains) ||
        purpose.trim().length < 3 ||
        purpose.trim().length > 200 ||
        (via == 'ownesto_id'
            ? !_idPattern.hasMatch(address) || proof != null
            : !['phone', 'email'].contains(via) ||
                  proof == null ||
                  !uuidV7.hasMatch(proof))) {
      throw Problem.invalid;
    }
    final data = await _request(
      '${Gateway._po}/link-requests',
      bearer: s.accessToken,
      requiredStatus: 202,
      key: key,
      body: {
        'target_product': product,
        'scopes': rights,
        'purpose': purpose.trim(),
        via: address,
        'contact_challenge_id': ?proof,
      },
    );
    final row = LinkedItem(LinkPage.requests, data);
    if (row.direction != 'OUTGOING' || row.product != product) {
      throw Problem.contract;
    }
    return row;
  }

  Future<LinkedItem> decideLink(
    Session s,
    LinkedItem row,
    String action,
    String key, {
    String? reason,
  }) async {
    if (!row.actions.contains(action) ||
        reason != null && (action != 'flag' || !linkReasons.contains(reason))) {
      throw Problem.invalid;
    }
    final command = action == 'flag' ? 'report' : action;
    final updated = await _request(
      '${Gateway._po}/${row.page.path}/${row.id}/$command',
      bearer: s.accessToken,
      key: key,
      body: {
        'version': row.version,
        if (action == 'approve') 'consent_hash': row.hash,
        'reason': ?reason,
      },
    );
    final link = row.page == LinkPage.connected || action == 'approve';
    final result = LinkedItem(
      link ? LinkPage.connected : LinkPage.requests,
      _object(updated[link ? 'link' : 'request']),
    );
    if (result.product != row.product ||
        action != 'approve' && result.id != row.id) {
      throw Problem.contract;
    }
    return result;
  }
}
