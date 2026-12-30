part of 'gateway.dart';

const recoveryLabels = {
  'IDENTITY_DOCUMENT': 'Identity document',
  'PHOTO_WITH_DOCUMENT': 'Photo with your identity document',
};
const recoveryStates = {
  'EVIDENCE_NEEDED': 'Evidence needed',
  'IN_REVIEW': 'Under review',
  'APPROVED': 'Approved. The contact will change after the waiting period.',
  'REFUSED': 'Recovery declined',
  'CANCELLED': 'Recovery cancelled',
  'COMPLETED': 'Recovery complete. Sign in with your new contact.',
  'EXPIRED': 'Recovery expired',
};
typedef RecoveryStatus = ({String status, DateTime? ready});
typedef RecoveryTicket = ({String token, List<String> evidence});

extension RecoveryApi on Gateway {
  static const _base = '${Gateway._po}/auth/identity-recovery';

  Future<String> recoverContact(String before, String after) async {
    Map<String, String> address(String s) {
      final v = s.trim();
      if (RegExp(r'^[^@\s]+@[^@\s]+\.[^@\s]+$').hasMatch(v)) {
        return {'email': v};
      }
      if (RegExp(r'^\+[1-9]\d{7,14}$').hasMatch(v)) return {'phone': v};
      throw Problem.invalid;
    }

    final result = await _request(
      _base,
      requiredStatus: 202,
      body: {'account': address(before), 'contact': address(after)},
    );
    return _id(result, 'challenge_id');
  }

  Future<RecoveryTicket> proveContact(String challenge, String code) async {
    final result = await _request(
      '$_base/verify',
      body: {'challenge_id': challenge, 'code': code},
      requiredStatus: 200,
      authError: Problem.challenge,
    );
    final token = _text(result, 'recovery_token');
    final items = result['evidence_required'];
    if (token.length < 40 ||
        token.length > 60 ||
        items is! List ||
        items.isEmpty ||
        !items.every(recoveryLabels.containsKey)) {
      throw Problem.contract;
    }
    return (token: token, evidence: items.cast<String>().toSet().toList());
  }

  Future<String> sendRecoveryFile(
    String token,
    String kind,
    ProofFile file,
    CancelToken cancel,
    ProgressCallback progress,
  ) async {
    if (file.name.length > 200 || !recoveryLabels.containsKey(kind)) {
      throw Problem.invalid;
    }
    final result = await _request(
      '$_base/evidence',
      requiredStatus: 201,
      body: {
        'recovery_token': token,
        'evidence_type': kind,
        'filename': file.name,
        'mime_type': file.mime,
        'size_bytes': file.bytes.length,
        'checksum_sha256': file.digest,
      },
    );
    final media = _id(result, 'media_id');
    await _transfer(_object(result['upload']), file, cancel, progress);
    return media;
  }

  Future<void> registerRecoveryFile(String token, String media) async {
    await _request(
      '$_base/evidence/complete',
      requiredStatus: 204,
      body: {'recovery_token': token, 'media_id': media},
    );
  }

  Future<RecoveryStatus> recoveryStatus(
    String token, {
    String? submitName,
  }) async {
    final action = submitName == null ? 'status' : 'submit';
    final data = await _request(
      '$_base/$action',
      requiredStatus: submitName == null ? 200 : 202,
      body: {'recovery_token': token, 'full_name': ?submitName},
    );
    final status = _text(data, 'status');
    if (!recoveryStates.containsKey(status)) throw Problem.contract;
    return (
      status: status,
      ready: data['ready_at'] == null
          ? null
          : DateTime.parse(_text(data, 'ready_at')).toLocal(),
    );
  }

  Future<void> stopRecovery({String? token, String? notice}) async {
    if ((token == null) == (notice == null)) throw Problem.invalid;
    await _request(
      '$_base/cancel',
      requiredStatus: 204,
      body: {'recovery_token': ?token, 'cancel_code': ?notice},
    );
  }
}
