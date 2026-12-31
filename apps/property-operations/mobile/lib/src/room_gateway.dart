part of 'gateway.dart';

class RoomDocument {
  RoomDocument(this.raw, this.mandate)
    : id = _id(raw, 'id'),
      label = _text(raw, 'label'),
      version = _revision(raw, 'version'),
      revision = _integer(raw, 'revision'),
      state = _text(raw, 'state') {
    if (_id(raw, 'mandate_id') != mandate ||
        raw['client_visible'] != true ||
        raw['confidentiality'] != 'STANDARD' ||
        revision < 0 ||
        raw['required'] is! bool) {
      throw Problem.contract;
    }
    _text(raw, 'category');
    if (raw['media_id'] != null) {
      _id(raw, 'media_id');
      if (_text(raw, 'sha256').length != 64 ||
          _integer(raw, 'size_bytes') < 1) {
        throw Problem.contract;
      }
    }
  }
  final Map<String, dynamic> raw;
  final String id, mandate, label, state;
  final int version, revision;
  bool get canOpen => raw['media_id'] != null && state != 'QUARANTINED';
  bool canProvide(ClientMandate record) =>
      record.id == mandate &&
      raw['requested_from'] == 'CLIENT' &&
      {'ACTIVE', 'PAUSED'}.contains(record.state);
}

class RoomParts {
  RoomParts(Map<String, dynamic> raw, int length)
    : count = _revision(raw, 'part_count'),
      size = _revision(raw, 'part_size_bytes'),
      remaining = _leaseList(raw['next']) {
    final seen = <int>{};
    if ((length + size - 1) ~/ size != count ||
        !DateTime.parse(_text(raw, 'expires_at')).isAfter(DateTime.now())) {
      throw Problem.conflict;
    }
    for (final n in raw['received'] ?? []) {
      if (n is! int || n < 1 || n > count || !seen.add(n)) {
        throw Problem.contract;
      }
    }
    for (final part in remaining) {
      final n = _revision(part, 'number');
      if (n > count ||
          !seen.add(n) ||
          _revision(part, 'size_bytes') != min(size, length - (n - 1) * size) ||
          !DateTime.parse(_text(part, 'expires_at')).isAfter(DateTime.now())) {
        throw Problem.contract;
      }
    }
    if (seen.length != count) throw Problem.contract;
  }
  final int count, size;
  final List<Map<String, dynamic>> remaining;
}

extension RoomGateway on Gateway {
  Future<List<RoomDocument>> sharedDocuments(
    Session s,
    Workspace ws,
    String mandate,
  ) async {
    if (!uuidV7.hasMatch(mandate)) throw Problem.invalid;
    final data = await _request(
      '${_professionalPath(s, ws)}/mandates/$mandate/evidence',
      bearer: s.accessToken,
      method: 'GET',
    );
    final rows = _leaseList(
      data['items'] ?? [],
    ).map((v) => RoomDocument(v, mandate)).toList();
    if (rows.length > 500) throw Problem.contract;
    return rows;
  }

  Future<void> _roomTarget(
    Session s,
    Workspace ws,
    RoomDocument doc, {
    bool write = false,
  }) async {
    final rows = await sharedDocuments(s, ws, doc.mandate);
    final current = rows
        .where((v) => v.id == doc.id && v.version == doc.version)
        .singleOrNull;
    if (current == null || current.raw['media_id'] != doc.raw['media_id']) {
      throw Problem.conflict;
    }
    if (write && !current.canProvide(await readMandate(s, ws, doc.mandate))) {
      throw Problem.conflict;
    }
  }

  Future<String> reserveDocument(
    Session s,
    Workspace ws,
    RoomDocument doc,
    ProofFile file,
    String intent,
  ) async {
    if (file.name.length > 200) throw Problem.invalid;
    await _roomTarget(s, ws, doc, write: true);
    final upload = await _request(
      '${_professionalPath(s, ws)}/files',
      bearer: s.accessToken,
      key: intent,
      body: {
        'filename': file.name,
        'size_bytes': file.bytes.length,
        'mime_type': file.mime,
        'checksum_sha256': file.digest,
        'resumable': true,
      },
    );
    _object(upload['parts']);
    return _id(upload, 'media_id');
  }

  Future<String> sendDocument(
    Session s,
    Workspace ws,
    String media,
    ProofFile file,
    String intent,
    CancelToken token,
    void Function(double) progress,
  ) async {
    if (!uuidV7.hasMatch(media)) throw Problem.invalid;
    final path = '${_professionalPath(s, ws)}/files/$media';
    final data = await _request(
      '$path/parts',
      method: 'GET',
      bearer: s.accessToken,
    );
    final chunks = RoomParts(data, file.bytes.length);
    var done = chunks.count - chunks.remaining.length;
    progress(done / chunks.count);
    for (final part in chunks.remaining) {
      final start = (_revision(part, 'number') - 1) * chunks.size;
      await _putBytes(
        part,
        Uint8List.sublistView(
          file.bytes,
          start,
          start + _revision(part, 'size_bytes'),
        ),
        token,
        (sent, total) => progress(
          (done + sent / _revision(part, 'size_bytes')) / chunks.count,
        ),
      );
      done++;
    }
    if (token.isCancelled) throw Problem.network;
    final out = await _request(
      '$path/complete',
      key: intent,
      bearer: s.accessToken,
      body: {},
    );
    if (_id(out, 'media_id') != media) throw Problem.contract;
    return _text(out, 'status');
  }

  Future<String> documentScan(Session s, Workspace ws, String media) async {
    if (!uuidV7.hasMatch(media)) throw Problem.invalid;
    final data = await _request(
      '${_professionalPath(s, ws)}/files/$media',
      bearer: s.accessToken,
      method: 'GET',
    );
    if (_id(data, 'media_id') != media) throw Problem.contract;
    return _text(data, 'status');
  }

  Future<RoomDocument> attachRoomFile(
    Session s,
    Workspace ws,
    RoomDocument doc,
    String media,
    String source,
    String intent,
  ) async {
    if (source.trim().length < 3 || source.length > 500) throw Problem.invalid;
    await _roomTarget(s, ws, doc, write: true);
    if (await documentScan(s, ws, media) != 'READY') throw Problem.conflict;
    final raw = await _request(
      '${_professionalPath(s, ws)}/evidence/${doc.id}/file',
      key: intent,
      bearer: s.accessToken,
      body: {'media_id': media, 'provenance': source.trim()},
    );
    final result = RoomDocument(raw, doc.mandate);
    if (result.id != doc.id ||
        result.revision <= doc.revision ||
        result.state != 'PROVIDED' ||
        raw['media_id'] != media) {
      throw Problem.contract;
    }
    return result;
  }

  Future<Uint8List> openRoomFile(
    Session s,
    Workspace ws,
    RoomDocument doc,
    String purpose,
    String intent,
    CancelToken token,
  ) async {
    if (!doc.canOpen || purpose.trim().length < 3 || purpose.length > 100) {
      throw Problem.invalid;
    }
    await _roomTarget(s, ws, doc);
    final size = _revision(doc.raw, 'size_bytes');
    if (size > 32 * 1024 * 1024) throw Problem.invalid;
    final grant = await _request(
      '${_professionalPath(s, ws)}/evidence/${doc.id}/download',
      key: intent,
      bearer: s.accessToken,
      body: {'purpose': purpose.trim()},
    );
    if (grant['method'] != 'GET' ||
        grant['sha256'] != doc.raw['sha256'] ||
        !DateTime.parse(_text(grant, 'expires_at')).isAfter(DateTime.now())) {
      throw Problem.conflict;
    }
    final bytes = await _privateDownload(_text(grant, 'url'), token, size);
    if (bytes.length != size ||
        sha256.convert(bytes).toString() != grant['sha256']) {
      throw Problem.conflict;
    }
    return bytes;
  }
}
