part of 'gateway.dart';

const titleKinds = ['TRANSFER', 'SUCCESSION', 'INCAPACITY'];
const titleFiles = [
  'CERTIFICATE_OF_OCCUPANCY',
  'DEED_OF_ASSIGNMENT',
  'SURVEY_PLAN',
  'POWER_OF_ATTORNEY',
];
const _titleBase = '/api/v1/owner/ownership-transfers';

enum TitleAction { open, accept, submit, cancel }

class TitleCase {
  TitleCase(this.raw)
    : id = _id(raw, 'id'),
      property = _id(raw, 'property_id'),
      status = _text(raw, 'status'),
      kind = _text(raw, 'case_type'),
      version = _revision(raw, 'version') {
    if (![...titleKinds, 'SALE'].contains(kind) ||
        ![
          'OPEN',
          'EVIDENCE_PENDING',
          'UNDER_REVIEW',
          'APPROVED',
          'COMPLETED',
          'CANCELLED',
          'REJECTED',
        ].contains(status) ||
        raw['recipient_accepted'] is! bool ||
        (kind == 'SALE') != (raw['sale_id'] != null)) {
      throw Problem.contract;
    }
    if (kind == 'SALE') _id(raw, 'sale_id');
    for (final name in ['to_email', 'reason', 'decision_note']) {
      if (raw[name] != null && raw[name] is! String) {
        throw Problem.contract;
      }
    }
    for (final name in ['created_at', 'updated_at']) {
      DateTime.parse(_text(raw, name));
    }
  }
  final InboxRow raw;
  final String id, property, status, kind;
  final int version;
  bool get canAccept => status == 'OPEN' && raw['recipient_accepted'] == false;
  bool get canSubmit =>
      status == 'EVIDENCE_PENDING' && raw['recipient_accepted'] == true;
  bool get canCancel => status == 'OPEN' || status == 'EVIDENCE_PENDING';
}

extension TitleTransfers on Gateway {
  Future<String> _titleToken(Session s, Workspace w) async {
    await _saleScope(s, w);
    return _ownerBearer(s);
  }

  Future<List<TitleCase>> _incomingTitles(String token) async {
    final raw = await _request(
      '$_titleBase/incoming',
      method: 'GET',
      bearer: token,
      paginated: true,
    );
    if (_object(raw['page'])['has_more'] != false) {
      throw Problem.contract;
    }
    return _leaseList(raw['data']).map(TitleCase.new).toList();
  }

  Future<List<TitleCase>> incomingTitles(Session s, Workspace w) async =>
      _incomingTitles(await _titleToken(s, w));
  Future<({TitleCase? item})> _currentTitle(
    String token,
    String property,
  ) async {
    if (!uuidV7.hasMatch(property)) throw Problem.invalid;
    final raw = await _request(
      '/api/v1/owner/properties/$property/ownership-transfer',
      method: 'GET',
      bearer: token,
      missingTitleFor: property,
    );
    if (raw['_absent'] == true) return (item: null);
    final current = TitleCase(raw);
    if (current.property != property) throw Problem.contract;
    return (item: current);
  }

  Future<({TitleCase? item})> currentTitle(
    Session s,
    Workspace w,
    String property,
  ) async => _currentTitle(await _titleToken(s, w), property);
  Future<TitleCase> changeTitle(
    Session s,
    Workspace w,
    TitleAction action,
    InboxRow data,
    String key, {
    OwnerRecord? site,
    TitleCase? before,
  }) async {
    final id = site?.id ?? before?.property;
    if (id == null ||
        !uuidV7.hasMatch(id) ||
        before != null && before.property != id) {
      throw Problem.invalid;
    }
    final token = await _titleToken(s, w);
    final path = '/api/v1/owner/properties/$id';
    var url = '$path/ownership-transfer';
    final String status;
    switch (action) {
      case TitleAction.open:
        if (site == null ||
            site.version == null ||
            site.status != 'ACTIVE' ||
            !titleKinds.contains(data['case_type']) ||
            !RegExp(
              r'^[^\s@]+@[^\s@]+\.[^\s@]+$',
            ).hasMatch(_text(data, 'to_email'))) {
          throw Problem.invalid;
        }
        final current = _ownerRecord(
          await _request(path, method: 'GET', bearer: token),
        );
        if (current.id != id ||
            current.version != site.version ||
            current.status != 'ACTIVE') {
          throw Problem.conflict;
        }
        status = 'OPEN';
      case TitleAction.accept:
        if (before == null || !before.canAccept || data.isNotEmpty) {
          throw Problem.invalid;
        }
        if (!(await _incomingTitles(token)).any(
          (r) =>
              r.id == before.id &&
              r.version == before.version &&
              r.property == id &&
              r.canAccept,
        )) {
          throw Problem.conflict;
        }
        url = '$_titleBase/${before.id}/accept';
        status = 'EVIDENCE_PENDING';
      case TitleAction.submit:
      case TitleAction.cancel:
        if (before == null) {
          throw Problem.invalid;
        }
        final current = (await _currentTitle(token, id)).item;
        if (current == null ||
            current.id != before.id ||
            current.version != before.version ||
            current.status != before.status) {
          throw Problem.conflict;
        }
        if (action == TitleAction.cancel) {
          if (!current.canCancel || data.isNotEmpty) {
            throw Problem.denied;
          }
          url += '/cancel';
          status = 'CANCELLED';
        } else {
          if (!current.canSubmit) {
            throw Problem.conflict;
          }
          final files = _leaseList(data['documents']);
          if (files.isEmpty ||
              files.length > 20 ||
              files.map((f) => _id(f, 'media_id')).toSet().length !=
                  files.length ||
              files.any((f) => !titleFiles.contains(f['document_type']))) {
            throw Problem.invalid;
          }
          url += '/submit';
          status = 'UNDER_REVIEW';
        }
    }
    final result = TitleCase(
      await _request(url, bearer: token, key: key, body: data),
    );
    if (result.property != id ||
        result.status != status ||
        action != TitleAction.open && before?.id != result.id ||
        action == TitleAction.open &&
            (result.kind != data['case_type'] ||
                result.raw['to_email']?.toLowerCase() !=
                    data['to_email'].toLowerCase() ||
                !result.canAccept) ||
        action == TitleAction.accept && !result.canSubmit) {
      throw Problem.contract;
    }
    return result;
  }
}
