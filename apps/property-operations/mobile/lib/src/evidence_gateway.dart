part of 'gateway.dart';

typedef CasePage = ({List<ReviewCase> items, String? cursor});
typedef Scan = ({String id, String status, String scan});
typedef Claim = ({
  String status,
  String? reason,
  List<({String type, String status})> documents,
});

class ReviewCase {
  ReviewCase(Map<String, dynamic> row, String type)
    : id = _id(row, 'verification_id'),
      status = _text(row, 'status'),
      reason = row['reason_code'] as String?,
      expires = row['expires_at'] == null
          ? null
          : DateTime.parse(_text(row, 'expires_at')) {
    if (row['verification_type'] != type) throw Problem.contract;
  }
  final String id, status;
  final String? reason;
  final DateTime? expires;
}

typedef AccountCheckPage = ({List<AccountCheck> items, String? cursor});

class AccountCheck {
  static const types = {
    'IDENTITY',
    'BUSINESS',
    'PROPERTY_AUTHORITY',
    'PROFESSIONAL_CREDENTIAL',
    'OPERATING_CAPACITY',
    'INSURANCE_COVER',
  };
  static const sources = {
    'DOCUMENT_REVIEW': 'Documents reviewed',
    'PROVIDER_CHECK': 'Provider check',
    'AUTHORITATIVE_SOURCE': 'Authoritative source consulted',
    'TEST_ADAPTER': 'Test environment only',
  };
  static const _states = {
    'DRAFT',
    'SUBMITTED',
    'PROCESSING',
    'MANUAL_REVIEW',
    'VERIFIED',
    'REJECTED',
    'EXPIRED',
  };
  final String id, type, status;
  final String? basis;
  final Map<String, DateTime> dates;
  AccountCheck(
    Map<String, dynamic> row, {
    String? requestedId,
    String? requestedType,
  }) : id = _id(row, 'verification_id'),
       type = _text(row, 'verification_type'),
       status = _text(row, 'status'),
       basis = row['decision_basis'] == null
           ? null
           : _text(row, 'decision_basis'),
       dates = {
         for (final key in [
           'created_at',
           'submitted_at',
           'decided_at',
           'updated_at',
           'expires_at',
         ])
           if (key == 'created_at' || key == 'updated_at' || row[key] != null)
             key: _date(_text(row, key)),
       } {
    if (!types.contains(type) ||
        !_states.contains(status) ||
        basis != null && !sources.containsKey(basis) ||
        requestedId != null && requestedId != id ||
        requestedType != null && requestedType != type) {
      throw Problem.contract;
    }
  }
  static DateTime _date(String value) {
    final date = DateTime.tryParse(value);
    if (date == null || !date.isUtc) throw Problem.contract;
    return date.toLocal();
  }
}

class ProofFile {
  ProofFile(this.name, this.bytes) {
    if (name.trim().isEmpty ||
        name.length > 255 ||
        name.contains(RegExp(r'[/\\\x00-\x1f]')) ||
        bytes.isEmpty ||
        bytes.length > maxBytes) {
      throw Problem.invalid;
    }
    final ext = name.split('.').last.toLowerCase();
    bool starts(List<int> magic) =>
        bytes.length >= magic.length &&
        listEquals(bytes.sublist(0, magic.length), magic);
    mime = switch (ext) {
      'pdf' when starts([37, 80, 68, 70, 45]) => 'application/pdf',
      'jpg' || 'jpeg' when starts([255, 216, 255]) => 'image/jpeg',
      'png' when starts([137, 80, 78, 71, 13, 10, 26, 10]) => 'image/png',
      _ => throw Problem.invalid,
    };
  }
  static const maxBytes = 15 * 1024 * 1024;
  final String name;
  final Uint8List bytes;
  late final String mime;
  late final String digest = sha256.convert(bytes).toString();
}

extension EvidenceGateway on Gateway {
  static const _checks = '/api/v1/verification/cases';
  Future<AccountCheckPage> accountChecks(
    Session account, {
    String? type,
    String? cursor,
  }) async {
    if (type != null && !AccountCheck.types.contains(type) ||
        cursor != null && (cursor.isEmpty || cursor.length > 512)) {
      throw Problem.invalid;
    }
    final response = await _request(
      _checks,
      method: 'GET',
      bearer: await _ownerBearer(account),
      filters: {'limit': 20, 'cursor': ?cursor, 'verification_type': ?type},
      paginated: true,
    );
    final data = response['data'];
    final page = _object(response['page']);
    if (data is! List || data.length > 20 || page['has_more'] is! bool) {
      throw Problem.contract;
    }
    final next = page['has_more'] == true ? _text(page, 'next_cursor') : null;
    if (next != null && (next == cursor || next.length > 512 || next.isEmpty)) {
      throw Problem.contract;
    }
    return (
      items: data
          .map((row) => AccountCheck(_object(row), requestedType: type))
          .toList(),
      cursor: next,
    );
  }

  Future<AccountCheck> accountCheck(Session account, String id) async {
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final response = await _request(
      '$_checks/$id',
      method: 'GET',
      bearer: await _ownerBearer(account),
    );
    return AccountCheck(response, requestedId: id);
  }

  String _reviewPath(String? property) {
    if (property == null) return '/api/v1/owner/verification';
    if (!uuidV7.hasMatch(property)) throw Problem.invalid;
    return '/api/v1/owner/properties/$property/verification';
  }

  Future<CasePage> reviewHistory(
    Session account, {
    String? property,
    String? cursor,
  }) async {
    final response = await _request(
      _reviewPath(property),
      method: 'GET',
      bearer: await _ownerBearer(account),
      filters: {'limit': 20, 'cursor': ?cursor},
      paginated: true,
    );
    final page = _object(response['page']);
    final data = response['data'];
    if (data is! List || data.length > 20 || page['has_more'] is! bool) {
      throw Problem.contract;
    }
    return (
      items: data
          .map(
            (v) => ReviewCase(
              _object(v),
              property == null ? 'IDENTITY' : 'PROPERTY_AUTHORITY',
            ),
          )
          .toList(),
      cursor: page['has_more'] == true ? _text(page, 'next_cursor') : null,
    );
  }

  Future<ReviewCase> syncReview(
    Session account,
    String id,
    String key, {
    String? property,
  }) async {
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final result = ReviewCase(
      await _request(
        '/api/v1/owner/verification/$id/sync',
        bearer: await _ownerBearer(account),
        body: {},
        key: key,
      ),
      property == null ? 'IDENTITY' : 'PROPERTY_AUTHORITY',
    );
    if (result.id != id) throw Problem.contract;
    return result;
  }

  Future<Claim> ownership(
    Session account,
    String property, {
    Map<String, Scan>? evidence,
    String? key,
    bool submit = false,
  }) async {
    final path = _reviewPath(property);
    final result = await _request(
      submit ? path : path.replaceFirst('/verification', '/ownership'),
      method: key == null ? 'GET' : 'POST',
      bearer: await _ownerBearer(account),
      key: key,
      body: key == null
          ? null
          : submit
          ? {}
          : {'documents': _ready(evidence!, 'document_type')},
    );
    if (_id(result, 'property_id') != property) throw Problem.contract;
    final primary = _object(result['primary']);
    return (
      status: _text(primary, 'status'),
      reason: primary['reason_code'] as String?,
      documents: (primary['documents'] as List)
          .map(
            (v) => (
              type: _text(_object(v), 'document_type'),
              status: _text(_object(v), 'media_status'),
            ),
          )
          .toList(),
    );
  }

  List<_Json> _ready(Map<String, Scan> evidence, String field) {
    if (evidence.isEmpty ||
        evidence.values.any(
          (s) => s.status != 'READY' || !uuidV7.hasMatch(s.id),
        )) {
      throw Problem.invalid;
    }
    return evidence.entries
        .map((e) => <String, dynamic>{field: e.key, 'media_id': e.value.id})
        .toList();
  }

  Future<ReviewCase> submitIdentity(
    Session account,
    Map<String, Scan> evidence,
    String key,
  ) async {
    if (!evidence.containsKey('ID_DOCUMENT_FRONT')) throw Problem.invalid;
    final body = {'evidence': _ready(evidence, 'evidence_type')};
    return ReviewCase(
      await _request(
        _reviewPath(null),
        body: body,
        key: key,
        bearer: await _ownerBearer(account),
      ),
      'IDENTITY',
    );
  }

  Future<Scan> checkMedia(
    Session account,
    String id, {
    String? completion,
    bool canonical = false,
    String? company,
  }) async {
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final result = await _request(
      '/api/v1/media/$id${completion == null ? '' : '/complete'}',
      method: completion == null ? 'GET' : 'POST',
      key: completion,
      body: completion == null ? null : {},
      bearer: canonical && account.workspaceId == null
          ? account.accessToken
          : company == null
          ? await _ownerBearer(account)
          : await _companyAccess(account, company),
    );
    if (_id(result, 'media_id') != id) throw Problem.contract;
    return (
      id: id,
      status: _text(result, 'status'),
      scan: _text(result, 'scan_status'),
    );
  }

  Future<String> uploadProof(
    Session account,
    String kind,
    ProofFile file,
    String intent,
    CancelToken cancel,
    ProgressCallback progress, {
    String? company,
  }) async {
    final bearer = kind == "PROPERTY_CLAIM" && account.workspaceId == null
        ? account.accessToken
        : company == null
        ? await _ownerBearer(account)
        : await _companyAccess(account, company);
    if (cancel.isCancelled) throw Problem.network;
    final result = await _request(
      '/api/v1/media/uploads',
      bearer: bearer,
      key: intent,
      body: {
        'filename': file.name,
        'size_bytes': file.bytes.length,
        'mime_type': file.mime,
        'checksum_sha256': file.digest,
        'media_class':
            kind == 'STAY_PHOTO' ||
                kind == 'METER_READING' ||
                kind == 'REPAIR_PHOTO'
            ? 'IMAGE'
            : (kind == 'STAY_RECEIPT' ||
                  kind == 'MAINTENANCE' ||
                  kind == 'SERVICE_CHARGE' ||
                  kind == 'UTILITY_BILL' ||
                  kind == 'CONVERSATION' ||
                  kind == 'DISPUTE_EVIDENCE' || kind == 'SALE_EVIDENCE' ||
                  kind == 'AGREEMENT' ||
                  kind == 'TENANCY' ||
                  kind == 'PROPERTY_CLAIM')
            ? 'DOCUMENT'
            : 'VERIFICATION_DOCUMENT',
        'document_type': kind,
        'access_classification': 'DOMAIN_RESTRICTED',
      },
    );
    final id = _id(_object(result['media']), 'media_id');
    await _transfer(_object(result['upload']), file, cancel, progress);
    return id;
  }

  Future<void> _transfer(
    _Json target,
    ProofFile file,
    CancelToken cancel,
    ProgressCallback progress,
  ) => _putBytes(target, file.bytes, cancel, progress);

  Future<void> _putBytes(
    _Json target,
    Uint8List bytes,
    CancelToken cancel,
    ProgressCallback progress,
  ) async {
    if (cancel.isCancelled) throw Problem.network;
    final uri = Uri.tryParse(_text(target, 'url'));
    const local = {'127.0.0.1', 'localhost', '::1', '10.0.2.2'};
    if (target['method'] != 'PUT' ||
        uri == null ||
        uri.host.isEmpty ||
        uri.userInfo.isNotEmpty ||
        uri.hasFragment ||
        !(uri.scheme == 'https' ||
            (kDebugMode &&
                uri.scheme == 'http' &&
                local.contains(uri.host) &&
                local.contains(Uri.parse(_client!.options.baseUrl).host)))) {
      throw Problem.contract;
    }
    final headers = <String, String>{};
    for (final e in _object(target['headers'] ?? <String, dynamic>{}).entries) {
      final key = e.key.toLowerCase();
      if (key == 'content-length' || key == 'host') continue;
      if ({
            'authorization',
            'cookie',
            'proxy-authorization',
            'transfer-encoding',
          }.contains(key) ||
          e.value is! String) {
        throw Problem.contract;
      }
      headers[key] = e.value as String;
    }
    headers['content-length'] = bytes.length.toString();
    // Signed URLs go to object storage in an isolated client, never with an account bearer.
    final storage = Dio(
      BaseOptions(
        connectTimeout: const Duration(seconds: 15),
        sendTimeout: const Duration(minutes: 2),
        receiveTimeout: const Duration(seconds: 30),
        followRedirects: false,
        responseType: ResponseType.plain,
      ),
    );
    try {
      await storage.putUri<void>(
        uri,
        data: Stream.value(bytes),
        options: Options(headers: headers),
        cancelToken: cancel,
        onSendProgress: progress,
      );
    } on DioException {
      throw Problem.network;
    } finally {
      storage.close(force: true);
    }
  }
}
