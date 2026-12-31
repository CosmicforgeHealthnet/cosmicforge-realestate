part of 'gateway.dart';

const saleStages = [
  'INQUIRY',
  'OFFERING',
  'OFFER_ACCEPTED',
  'DUE_DILIGENCE',
  'CONTRACTING',
  'CONDITIONS_PENDING',
  'CLOSING',
  'COMPLETED',
  'CANCELLED',
  'FAILED',
  'DISPUTED',
];
const saleCheckCategories = [
  'LEGAL',
  'SURVEY',
  'VALUATION',
  'INSPECTION',
  'TITLE_SEARCH',
  'CHARTING',
  'ENCUMBRANCE',
  'PLANNING',
  'OTHER',
];
const saleOutcomes = [
  'OPEN',
  'IN_PROGRESS',
  'ISSUE_FOUND',
  'RESOLVED',
  'WAIVED',
];
const _saleRoot = '/api/v1/property-operations/personal/transactions/sales';
const _saleOrigin = '/api/v1/owner/transactions/sales';

class SaleCheck {
  SaleCheck(this.raw)
    : id = _id(raw, 'id'),
      title = _text(raw, 'title'),
      version = _revision(raw, 'version'),
      status = _text(raw, 'status') {
    if (!saleOutcomes.contains(status) ||
        !saleCheckCategories.contains(raw['category']) ||
        raw['blocking'] is! bool ||
        raw['evidence_media_ids'] is! List) {
      throw Problem.contract;
    }
    for (final file in raw['evidence_media_ids']) {
      if (file is! String || !uuidV7.hasMatch(file)) {
        throw Problem.contract;
      }
    }
  }
  final InboxRow raw;
  final String id, title, status;
  final int version;
  bool get blocks =>
      raw['blocking'] && !{'WAIVED', 'RESOLVED'}.contains(status);
}

class PersonalSale {
  PersonalSale(this.raw)
    : id = _id(raw, 'id'),
      property = _id(raw, 'property_id'),
      status = _text(raw, 'status'),
      currency = _text(raw, 'currency'),
      version = _revision(raw, 'version'),
      checks = _leaseList(
        raw['due_diligence'] ?? [],
      ).map(SaleCheck.new).toList(),
      offers = _leaseList(raw['offers'] ?? []),
      milestones = _leaseList(raw['milestones'] ?? []) {
    DateTime.parse(_text(raw, 'created_at'));
    if (!saleStages.contains(status) ||
        !{'PROPERTY', 'LAND', 'COMMERCIAL'}.contains(raw['sale_kind']) ||
        !RegExp(r'^[A-Z]{3}$').hasMatch(currency)) {
      throw Problem.contract;
    }
    for (final name in ['listing_id', 'unit_id', 'accepted_offer_id']) {
      if (raw[name] != null) {
        _id(raw, name);
      }
    }
    for (final name in ['asking_price_minor', 'agreed_price_minor']) {
      if (raw[name] != null) {
        _revision(raw, name);
      }
    }
    for (final o in offers) {
      _id(o, 'id');
      _revision(o, 'amount_minor');
      _id(o, 'buyer_ref_id');
      _text(o, 'made_by');
      _text(o, 'buyer_display_name');
      _text(o, 'financing');
      _text(o, 'status');
      if (o['currency'] != currency || o['conditions'] is! List) {
        throw Problem.contract;
      }
      DateTime.parse(_text(o, 'expires_at'));
    }
    for (final m in milestones) {
      _id(m, 'id');
      _text(m, 'title');
      _text(m, 'kind');
      _text(m, 'code');
      _revision(m, 'version');
      if (m['evidence_media_ids'] is! List ||
          !(m['evidence_media_ids'] as List).every(
            (v) => v is String && uuidV7.hasMatch(v),
          )) {
        throw Problem.contract;
      }
      _text(m, 'status');
      if (m['required_for_completion'] is! bool ||
          _integer(m, 'paid_minor') < 0) {
        throw Problem.contract;
      }
      if (m['amount_minor'] != null) {
        _revision(m, 'amount_minor');
      }
    }
  }
  final String id, property, status, currency;
  final int version;
  final InboxRow raw;
  final List<SaleCheck> checks;
  final List<InboxRow> offers, milestones;
  bool get live => !{'COMPLETED', 'CANCELLED', 'FAILED'}.contains(status);
}

extension SaleRegister on Gateway {
  Future<Session> _saleScope(Session s, Workspace w) async {
    if (w.kind != WorkspaceKind.individual || w.role != 'OWNER' || !w.active) {
      throw Problem.denied;
    }
    final current = await switchTo(s, w.id);
    if (current.workspace.kind != w.kind ||
        current.workspace.role != w.role ||
        !current.workspace.active ||
        current.workspace.membershipVersion != w.membershipVersion) {
      throw Problem.denied;
    }
    return current.session;
  }

  Future<({List<PersonalSale> items, String? cursor})> salePage(
    Session s,
    Workspace w, {
    String? status,
    String? cursor,
  }) async {
    if (status != null && !saleStages.contains(status)) {
      throw Problem.invalid;
    }
    final scope = await _saleScope(s, w);
    final env = await _request(
      _saleRoot,
      method: 'GET',
      bearer: scope.accessToken,
      filters: {'limit': 20, 'status': ?status, 'cursor': ?cursor},
      paginated: true,
    );
    final items = _leaseList(env['data']).map(PersonalSale.new).toList();
    final page = _object(env['page']);
    final next = page['has_more'] == true ? _text(page, 'next_cursor') : null;
    if (items.length > 20 ||
        page['has_more'] is! bool ||
        next != null && next == cursor ||
        status != null && items.any((v) => v.status != status)) {
      throw Problem.contract;
    }
    return (items: items, cursor: next);
  }

  Future<PersonalSale> _saleRead(Session scoped, PersonalSale sale) async {
    final result = PersonalSale(
      await _request(
        '$_saleRoot/${sale.id}',
        method: 'GET',
        bearer: scoped.accessToken,
      ),
    );
    if (result.id != sale.id || result.property != sale.property) {
      throw Problem.contract;
    }
    return result;
  }

  Future<PersonalSale> readSale(
    Session s,
    Workspace w,
    PersonalSale sale,
  ) async => _saleRead(await _saleScope(s, w), sale);

  Future<PersonalSale> openSale(
    Session s,
    Workspace w,
    OwnerRecord site,
    InboxRow data,
    String key,
  ) async {
    if (site.status != 'ACTIVE' ||
        !uuidV7.hasMatch(site.id) ||
        data['property_id'] != site.id ||
        !RegExp(r'^[A-Z]{3}$').hasMatch(_text(data, 'currency'))) {
      throw Problem.invalid;
    }
    await _saleScope(s, w);
    final owner = await _ownerBearer(s);
    final property = _ownerRecord(
      await _request(
        '/api/v1/owner/properties/${site.id}',
        method: 'GET',
        bearer: owner,
      ),
    );
    if (site.version == null ||
        property.version != site.version ||
        property.id != site.id ||
        property.title != site.title ||
        property.status != site.status ||
        property.category != site.category ||
        property.type != site.type) {
      throw Problem.conflict;
    }
    final sale = PersonalSale(
      await _request(_saleOrigin, bearer: owner, body: data, key: key),
    );
    if (sale.property != site.id ||
        sale.status != 'INQUIRY' ||
        [
          'currency',
          'unit_id',
          'listing_id',
          'asking_price_minor',
        ].any((k) => data[k] != sale.raw[k])) {
      throw Problem.contract;
    }
    return sale;
  }

  Future<Session> _reviewSale(
    Session s,
    Workspace w,
    PersonalSale before,
  ) async {
    final scope = await _saleScope(s, w);
    final current = await _saleRead(scope, before);
    if (!current.live ||
        current.version != before.version ||
        current.status != before.status) {
      throw Problem.conflict;
    }
    return scope;
  }

  Future<PersonalSale> endSale(
    Session s,
    Workspace w,
    PersonalSale sale,
    String action,
    String reason,
    String key,
  ) async {
    const statuses = {
      'CANCEL': 'CANCELLED',
      'FAIL': 'FAILED',
      'DISPUTE': 'DISPUTED',
      'RESUME': null,
    };
    if (!statuses.containsKey(action) ||
        action == 'RESUME' && sale.status != 'DISPUTED' ||
        action == 'DISPUTE' && sale.status == 'DISPUTED' ||
        !RegExp(r'^[A-Z][A-Z0-9_]{1,63}$').hasMatch(reason)) {
      throw Problem.invalid;
    }
    await _reviewSale(s, w, sale);
    final result = PersonalSale(
      await _request(
        '$_saleOrigin/${sale.id}/end',
        body: {'action': action, 'reason_code': reason},
        bearer: await _ownerBearer(s),
        key: key,
      ),
    );
    if (result.id != sale.id ||
        result.property != sale.property ||
        (action == 'RESUME'
            ? result.status == 'DISPUTED'
            : result.status != statuses[action])) {
      throw Problem.contract;
    }
    return result;
  }

  Future<SaleCheck> saveSaleCheck(
    Session s,
    Workspace w,
    PersonalSale sale,
    SaleCheck? before,
    InboxRow input,
    String key,
  ) async {
    if (input['blocking'] is! bool ||
        before != null && !saleOutcomes.contains(input['status']) ||
        before == null && !saleCheckCategories.contains(input['category']) ||
        {'WAIVED', 'RESOLVED'}.contains(input['status']) &&
            (input['resolution_note'] as String? ?? '').trim().isEmpty) {
      throw Problem.invalid;
    }
    final scope = await _saleScope(s, w);
    final current = await _saleRead(scope, sale);
    if (!current.live ||
        current.version != sale.version ||
        before != null &&
            !current.checks.any(
              (v) => v.id == before.id && v.version == before.version,
            )) {
      throw Problem.conflict;
    }
    final path = '$_saleRoot/${sale.id}/due-diligence';
    final saved = SaleCheck(
      await _request(
        before == null ? path : '$path/${before.id}',
        body: input,
        method: before == null ? 'POST' : 'PATCH',
        version: before?.version,
        bearer: scope.accessToken,
        key: key,
      ),
    );
    if (saved.raw['blocking'] != input['blocking'] ||
        (before == null
            ? saved.title != input['title'] ||
                  saved.raw['category'] != input['category']
            : saved.id != before.id ||
                  saved.status != input['status'] ||
                  saved.version != before.version + 1)) {
      throw Problem.contract;
    }
    return saved;
  }
}

const saleCategories = [
  'TITLE',
  'SURVEY',
  'PLANNING',
  'VALUATION',
  'INSPECTION',
  'TAX',
  'LEGAL',
  'FINANCIAL',
  'OTHER',
];

enum RoomCommand { open, document, remove, grant, revoke }

class SaleRoom {
  SaleRoom(InboxRow r, PersonalSale sale)
    : id = _id(r, 'id'),
      status = _text(r, 'status'),
      documents = _leaseList(r['documents']),
      grants = _leaseList(r['grants'] ?? []) {
    if (_id(r, 'sale_id') != sale.id || !{'OPEN', 'CLOSED'}.contains(status)) {
      throw Problem.contract;
    }
    for (final d in documents) {
      _id(d, 'id');
      _id(d, 'media_id');
      _text(d, 'title');
      if (!saleCategories.contains(d['category'])) {
        throw Problem.contract;
      }
    }
    for (final g in grants) {
      _id(g, 'id');
      _id(g, 'grantee_ref_id');
      _text(g, 'grantee_label');
      _text(g, 'purpose');
      DateTime.parse(_text(g, 'expires_at'));
      if (g['revoked_at'] != null) {
        DateTime.parse(_text(g, 'revoked_at'));
      }
      if (!{
            'marketplace',
            'professional-services',
          }.contains(g['grantee_domain']) ||
          _integer(g, 'access_count') < 0 ||
          g['categories'] is! List ||
          !(g['categories'] as List).every(saleCategories.contains)) {
        throw Problem.contract;
      }
    }
  }
  final String id, status;
  final List<InboxRow> documents, grants;
}

extension SaleRoomAccess on Gateway {
  Future<SaleRoom?> _getRoom(Session scope, PersonalSale sale) async {
    final r = await _request(
      '$_saleRoot/${sale.id}/data-room',
      method: 'GET',
      bearer: scope.accessToken,
      missingRoomFor: sale.id,
    );
    if (r['_absent'] == true && r.length == 1) {
      return null;
    }
    return SaleRoom(r, sale);
  }

  Future<({SaleRoom? room})> readRoom(
    Session s,
    Workspace w,
    PersonalSale sale,
  ) async {
    final scope = await _saleScope(s, w);
    final current = await _saleRead(scope, sale);
    if (current.version != sale.version || current.status != sale.status) {
      throw Problem.conflict;
    }
    return (room: await _getRoom(scope, sale));
  }

  Future<SaleRoom> changeRoom(
    Session s,
    Workspace w,
    PersonalSale sale,
    SaleRoom? old,
    RoomCommand action,
    InboxRow data,
    String key, {
    String? reference,
  }) async {
    if (action == RoomCommand.grant) {
      final categories = data['categories'];
      if (categories is! List ||
          categories.isEmpty ||
          !categories.every(saleCategories.contains) ||
          categories.toSet().length != categories.length ||
          !{
            'marketplace',
            'professional-services',
          }.contains(data['grantee_domain']) ||
          !uuidV7.hasMatch(data['grantee_ref_id'] ?? '') ||
          !RegExp(
            r'^[a-z][a-z0-9_.:-]{2,99}$',
          ).hasMatch(data['purpose'] ?? '') ||
          data['expires_in_days'] is! int ||
          data['expires_in_days'] < 1 ||
          data['expires_in_days'] > 30) {
        throw Problem.invalid;
      }
    }
    final scope = await _reviewSale(s, w, sale);
    var path = '$_saleRoot/${sale.id}/data-room';
    if (action != RoomCommand.open) {
      final room = await _getRoom(scope, sale);
      if (room == null || room.status != 'OPEN' || room.id != old?.id) {
        throw Problem.conflict;
      }
      if (action == RoomCommand.remove &&
          !room.documents.any((d) => d['id'] == reference)) {
        throw Problem.conflict;
      }
      if (action == RoomCommand.revoke &&
          !room.grants.any(
            (g) => g['id'] == reference && g['revoked_at'] == null,
          )) {
        throw Problem.conflict;
      }
      path += switch (action) {
        RoomCommand.document => '/documents',
        RoomCommand.remove => '/documents/$reference',
        RoomCommand.grant => '/grants',
        RoomCommand.revoke => '/grants/$reference/revoke',
        _ => throw Problem.invalid,
      };
    }
    final saved = SaleRoom(
      await _request(
        path,
        method: action == RoomCommand.remove ? 'DELETE' : 'POST',
        key: key,
        bearer: scope.accessToken,
        body: data,
      ),
      sale,
    );
    if (saved.status != 'OPEN' || old != null && saved.id != old.id) {
      throw Problem.contract;
    }
    final success = switch (action) {
      RoomCommand.open => true,
      RoomCommand.document => saved.documents.any(
        (d) =>
            d['media_id'] == data['media_id'] &&
            d['category'] == data['category'],
      ),
      RoomCommand.remove => !saved.documents.any((d) => d['id'] == reference),
      RoomCommand.grant => saved.grants.any(
        (g) =>
            g['revoked_at'] == null &&
            g['grantee_ref_id'] == data['grantee_ref_id'] &&
            g['grantee_domain'] == data['grantee_domain'] &&
            g['purpose'] == data['purpose'] &&
            g['categories'].length == data['categories'].length &&
            (data['categories'] as List).every(
              (c) => g['categories'].contains(c),
            ),
      ),
      RoomCommand.revoke => saved.grants.any(
        (g) => g['id'] == reference && g['revoked_at'] != null,
      ),
    };
    if (!success) {
      throw Problem.contract;
    }
    return saved;
  }
}

const saleProgress = [
  'OFFER_ACCEPTED',
  'DUE_DILIGENCE',
  'CONTRACTING',
  'CONDITIONS_PENDING',
  'CLOSING',
  'COMPLETED',
];
const saleKinds = ['DOCUMENT', 'CONSENT', 'HANDOVER', 'PERFECTION', 'OTHER'];
const pendingMilestones = {'PENDING', 'AWAITING_CONFIRMATION'};

enum CloseCommand {
  accept,
  counter,
  decline,
  advance,
  add,
  waive,
  evidence,
  transfer,
}

extension ClosingChecks on PersonalSale {
  String? get nextStage {
    final i = saleProgress.indexOf(status);
    return i >= 0 && i < saleProgress.length - 1 ? saleProgress[i + 1] : null;
  }

  String? get blockedBy {
    if (nextStage == 'CONTRACTING' && checks.any((c) => c.blocks)) {
      return 'Resolve or waive outstanding blocking checks first.';
    }
    for (final m in milestones) {
      if (m['required_for_completion'] != true ||
          {'SATISFIED', 'WAIVED'}.contains(m['status'])) {
        continue;
      }
      if (nextStage == 'CLOSING' &&
          {'CONSENT', 'DOCUMENT'}.contains(m['kind'])) {
        return 'Complete the required documentary and consent milestones.';
      }
      if (nextStage == 'COMPLETED') {
        return 'Finish all required milestones before completing this sale.';
      }
    }
    return null;
  }

  bool get canChange => live && status != 'DISPUTED';
}

class SaleTransfer {
  SaleTransfer(InboxRow r, PersonalSale sale, String email)
    : id = _id(r, 'id'),
      status = _text(r, 'status') {
    if (_id(r, 'sale_id') != sale.id ||
        _id(r, 'property_id') != sale.property ||
        r['case_type'] != 'SALE' ||
        _text(r, 'to_email').toLowerCase() != email.toLowerCase() ||
        r['recipient_accepted'] is! bool) {
      throw Problem.contract;
    }
  }
  final String id, status;
}

extension ClosingActions on Gateway {
  Future<SaleTransfer> saleTransfer(
    Session s,
    Workspace w,
    PersonalSale before,
    String email,
    String reason,
    String key,
  ) async {
    if (before.status != 'COMPLETED' ||
        before.raw['unit_id'] != null ||
        !RegExp(r'^[^\s@]+@[^\s@]+\.[^\s@]+$').hasMatch(email)) {
      throw Problem.invalid;
    }
    final current = await readSale(s, w, before);
    if (current.status != 'COMPLETED' ||
        current.raw['unit_id'] != null ||
        before.version != current.version) {
      throw Problem.conflict;
    }
    final result = await _request(
      '$_saleOrigin/${before.id}/ownership-transfer',
      bearer: await _ownerBearer(s),
      key: key,
      body: {'to_email': email, if (reason.isNotEmpty) 'reason': reason},
    );
    return SaleTransfer(result, before, email);
  }

  Future<PersonalSale> changeClosing(
    Session s,
    Workspace w,
    PersonalSale before,
    CloseCommand action,
    InboxRow data,
    String key, {
    InboxRow? target,
  }) async {
    final current = await readSale(s, w, before);
    if (!current.canChange ||
        current.status != before.status ||
        current.version != before.version ||
        current.currency != before.currency) {
      throw Problem.conflict;
    }
    final path = '$_saleOrigin/${current.id}';
    final String suffix;
    final bool Function(PersonalSale) success;
    switch (action) {
      case CloseCommand.transfer:
        throw Problem.invalid;
      case CloseCommand.advance:
        if (current.nextStage == null ||
            data['to'] != current.nextStage ||
            current.blockedBy != null) {
          throw Problem.conflict;
        }
        suffix = 'advance';
        success = (row) => row.status == current.nextStage;
      case CloseCommand.accept:
      case CloseCommand.counter:
      case CloseCommand.decline:
        if (current.status != 'OFFERING' ||
            target == null ||
            action.name.toUpperCase() != data['decision']) {
          throw Problem.invalid;
        }
        final id = _id(target, 'id');
        final offer = current.offers.where((o) => o['id'] == id).firstOrNull;
        if (offer == null ||
            offer['made_by'] != 'BUYER' ||
            offer['status'] != 'SUBMITTED' ||
            offer['amount_minor'] != target['amount_minor'] ||
            offer['currency'] != target['currency'] ||
            !DateTime.parse(offer['expires_at']).isAfter(DateTime.now())) {
          throw Problem.conflict;
        }
        if (action == CloseCommand.accept &&
            (!{'OFF_PLATFORM', 'PLATFORM'}.contains(data['settlement']) ||
                data['reservation_minor'] != null &&
                    (_revision(data, 'reservation_minor') >=
                        offer['amount_minor']))) {
          throw Problem.invalid;
        }
        if (action == CloseCommand.counter) {
          _revision(data, 'counter_amount_minor');
        }
        suffix = 'offers/$id/decision';
        final state = {
          CloseCommand.accept: 'ACCEPTED',
          CloseCommand.counter: 'COUNTERED',
          CloseCommand.decline: 'DECLINED',
        }[action];
        success = (row) =>
            row.offers.any((o) => o['id'] == id && o['status'] == state) &&
            (action != CloseCommand.accept ||
                row.status == 'OFFER_ACCEPTED' &&
                    row.raw['accepted_offer_id'] == id &&
                    row.raw['agreed_price_minor'] == offer['amount_minor']) &&
            (action != CloseCommand.counter ||
                row.offers.any(
                  (o) =>
                      o['parent_offer_id'] == id &&
                      o['made_by'] == 'OWNER' &&
                      o['amount_minor'] == data['counter_amount_minor'],
                ));
      case CloseCommand.add:
      case CloseCommand.waive:
      case CloseCommand.evidence:
        if (current.raw['accepted_offer_id'] == null ||
            action.name.toUpperCase() != data['action']) {
          throw Problem.invalid;
        }
        final code = _text(data, 'code');
        final m = current.milestones
            .where((r) => r['code'] == code)
            .firstOrNull;
        if (action == CloseCommand.add) {
          if (m != null || !saleKinds.contains(data['kind'])) {
            throw Problem.invalid;
          }
        } else {
          if (m == null ||
              target == null ||
              m['id'] != target['id'] ||
              m['version'] != target['version'] ||
              !pendingMilestones.contains(m['status'])) {
            throw Problem.conflict;
          }
          if (m['kind'] == 'PAYMENT' &&
              (action == CloseCommand.waive || m['settlement'] == 'PLATFORM')) {
            throw Problem.denied;
          }
          if (action == CloseCommand.evidence) {
            final files = data['evidence_media_ids'];
            if (files is! List ||
                files.isEmpty ||
                files.length > 20 ||
                files.toSet().length != files.length ||
                !files.every((v) => v is String && uuidV7.hasMatch(v))) {
              throw Problem.invalid;
            }
          }
        }
        suffix = 'milestones';
        success = (row) => row.milestones.any(
          (r) =>
              r['code'] == code &&
              (action == CloseCommand.add
                  ? r['title'] == data['title'] && r['kind'] == data['kind']
                  : action == CloseCommand.waive
                  ? r['status'] == 'WAIVED'
                  : r['status'] ==
                            (r['kind'] == 'PAYMENT'
                                ? 'AWAITING_CONFIRMATION'
                                : 'SATISFIED') &&
                        (data['evidence_media_ids'] as List).every(
                          (v) => r['evidence_media_ids'].contains(v),
                        )),
        );
    }
    final result = PersonalSale(
      await _request(
        '$path/$suffix',
        key: key,
        bearer: await _ownerBearer(s),
        body: data,
      ),
    );
    if (result.id != before.id ||
        result.property != before.property ||
        result.currency != before.currency ||
        !success(result)) {
      throw Problem.contract;
    }
    return result;
  }
}
