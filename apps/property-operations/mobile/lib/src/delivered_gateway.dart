part of 'gateway.dart';

class DeliveredRow {
  DeliveredRow(Map<String, dynamic> o)
    : id = _id(o, 'id'),
      mandate = _id(o, 'mandate_id'),
      revision = _revision(o, 'revision'),
      title = _text(o, 'title'),
      kind = _text(o, 'kind'),
      state = _text(o, 'state'),
      digest = _text(o, 'manifest_digest'),
      delivered = DateTime.parse(_text(o, 'delivered_at')) {
    if (!RegExp(r'^[a-f0-9]{64}$').hasMatch(digest)) throw Problem.contract;
  }
  final String id, mandate, title, kind, state, digest;
  final DateTime delivered;
  final int revision;
}

class DeliveredReport extends DeliveredRow {
  DeliveredReport(Map<String, dynamic> raw, DeliveredRow previous)
    : super(raw) {
    if (id != previous.id ||
        mandate != previous.mandate ||
        revision != previous.revision ||
        digest != previous.digest) {
      throw Problem.conflict;
    }
    final text = _text(raw, 'content'), manifest = _text(raw, 'manifest');
    final m = _object(jsonDecode(manifest));
    content = _object(jsonDecode(text));
    final property = _object(content['mandate']);
    if (_id(m, 'report_id') != id ||
        _id(m, 'mandate_id') != mandate ||
        _revision(m, 'revision') != revision ||
        _id(property, 'id') != mandate) {
      throw Problem.contract;
    }
    _text(content, 'title');
    body = _object(content['body']);
    for (final name in [
      'methodology',
      'summary',
      'conclusion',
      'limitations',
      'reliance',
    ]) {
      _text(body, name);
    }
    findings = _leaseList(body['findings'] ?? []);
    files = _leaseList(m['attachments'] ?? []);
    for (final f in files) {
      _id(f, 'evidence_id');
      _text(f, 'label');
      _text(f, 'mime_type');
      if (_integer(f, 'size_bytes') < 0 || _text(f, 'sha256').length != 64) {
        throw Problem.contract;
      }
    }
    signatures = _leaseList(raw['signatures'] ?? []);
    reviews = _leaseList(raw['reviews'] ?? []);
    if ([...reviews, ...signatures].any((s) => _id(s, 'report_id') != id) ||
        reviews.any((v) => v['side'] != 'CLIENT')) {
      throw Problem.contract;
    }
    final proof = _object(raw['integrity'] ?? <String, dynamic>{});
    current =
        state == 'SIGNED' &&
        proof['current'] == true &&
        proof['content_intact'] == true &&
        proof['signatures_valid'] == true &&
        proof['manifest_intact'] == true &&
        sha256.convert(utf8.encode(manifest)).toString() == digest &&
        sha256.convert(utf8.encode(text)).toString() == m['content_sha256'] &&
        signatures.isNotEmpty &&
        signatures.every((s) => s['manifest_digest'] == digest);
    acknowledged = raw['acknowledged_at'] == null
        ? null
        : DateTime.parse(_text(raw, 'acknowledged_at'));
  }
  late final Map<String, dynamic> content, body;
  late final List<Map<String, dynamic>> findings, files, reviews, signatures;
  late final bool current;
  late final DateTime? acknowledged;
}

extension DeliveredApi on Gateway {
  Future<OwnerPage<DeliveredRow>> deliveredReports(
    Session s,
    Workspace ws,
    String? cursor,
  ) async {
    final data = await _request(
      '${_professionalPath(s, ws)}/reports',
      method: 'GET',
      bearer: s.accessToken,
      filters: {'limit': 20, 'cursor': ?cursor},
    );
    final rows = _leaseList(data['items']).map(DeliveredRow.new).toList();
    final next = data['next_cursor'];
    if (rows.length > 20 ||
        next != null &&
            (next is! String ||
                next == cursor ||
                next.isEmpty ||
                next.length > 512)) {
      throw Problem.contract;
    }
    return (rows: rows, next: next as String?);
  }

  Future<DeliveredReport> readDelivered(
    Session s,
    Workspace ws,
    DeliveredRow row,
  ) async {
    final root = _professionalPath(s, ws);
    return DeliveredReport(
      await _request(
        '$root/reports/${row.id}',
        method: 'GET',
        bearer: s.accessToken,
      ),
      row,
    );
  }

  Future<String> respondDelivered(
    Session s,
    Workspace ws,
    DeliveredReport row,
    String intent, {
    String? notes,
  }) async {
    if (notes != null && (notes.trim().length < 5 || notes.length > 3000)) {
      throw Problem.invalid;
    }
    final report = await readDelivered(s, ws, row);
    if (notes == null && (!report.current || report.acknowledged != null)) {
      throw Problem.conflict;
    }
    final reply = await _request(
      '${_professionalPath(s, ws)}/reports/${row.id}/${notes == null ? 'acknowledge' : 'query'}',
      bearer: s.accessToken,
      key: intent,
      body: notes == null
          ? {'manifest_digest': row.digest}
          : {'notes': notes.trim()},
    );
    if (_id(reply, 'id') != row.id) throw Problem.contract;
    return _text(reply, 'state');
  }

  Future<Uint8List> reportAttachment(
    Session s,
    Workspace ws,
    DeliveredReport report,
    String evidence,
    String purpose,
    String intent,
    CancelToken token,
  ) async {
    if (purpose.trim().length < 3 ||
        purpose.length > 100 ||
        !uuidV7.hasMatch(evidence)) {
      throw Problem.invalid;
    }
    final current = await readDelivered(s, ws, report);
    final file = current.files
        .where((v) => v['evidence_id'] == evidence)
        .singleOrNull;
    if (!current.current || file == null) throw Problem.conflict;
    final size = _integer(file, 'size_bytes');
    if (size > 32 * 1024 * 1024) throw Problem.invalid;
    final link = await _request(
      '${_professionalPath(s, ws)}/reports/${report.id}/files/$evidence/download',
      key: intent,
      bearer: s.accessToken,
      body: {'purpose': purpose.trim()},
    );
    if (link['method'] != 'GET' ||
        link['sha256'] != file['sha256'] ||
        !DateTime.parse(_text(link, 'expires_at')).isAfter(DateTime.now())) {
      throw Problem.conflict;
    }
    final bytes = await _privateDownload(_text(link, 'url'), token, size);
    if (bytes.length != size ||
        sha256.convert(bytes).toString() != file['sha256']) {
      throw Problem.conflict;
    }
    return bytes;
  }
}
