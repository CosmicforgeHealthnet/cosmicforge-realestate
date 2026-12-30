part of 'gateway.dart';

extension HandoverMandate on ClientMandate {
  bool get ended =>
      raw['provider_accepted_at'] != null &&
      {'COMPLETED', 'TERMINATED', 'CLOSED', 'EXPIRED'}.contains(state);
  bool receives(ClientMandate from) =>
      from.ended &&
      id != from.id &&
      state == 'ACTIVE' &&
      raw['lead_id'] is String &&
      uuidV7.hasMatch(raw['lead_id']);
}

class HandoverSelection {
  HandoverSelection(
    this.from,
    this.to,
    List<RoomDocument> documents,
    List<DeliveredRow> reports,
  ) : files = List.unmodifiable(documents),
      records = List.unmodifiable(reports) {
    if (!to.receives(from) ||
        files.isEmpty && records.isEmpty ||
        files.length > 200 ||
        records.length > 100 ||
        files.any((v) => !eligible(v, from)) ||
        records.any((r) => r.mandate != from.id) ||
        fileIds.toSet().length != files.length ||
        reportIds.toSet().length != records.length) {
      throw Problem.invalid;
    }
  }
  final ClientMandate from, to;
  final List<RoomDocument> files;
  final List<DeliveredRow> records;
  List<String> get fileIds => files.map((f) => f.id).toList();
  List<String> get reportIds => records.map((v) => v.id).toList();
  static bool eligible(RoomDocument v, ClientMandate from) =>
      v.mandate == from.id &&
      v.canOpen &&
      {'PROVIDED', 'ACCEPTED'}.contains(v.state);
  void check(
    ClientMandate origin,
    ClientMandate target,
    List<RoomDocument> recent,
  ) {
    if (!target.receives(origin) ||
        origin.id != from.id ||
        from.version != origin.version ||
        target.id != to.id ||
        to.version != target.version ||
        target.raw['lead_id'] != to.raw['lead_id']) {
      throw Problem.conflict;
    }
    for (final doc in files) {
      if (!recent.any(
        (v) =>
            v.id == doc.id &&
            v.version == doc.version &&
            v.raw['sha256'] == doc.raw['sha256'] &&
            eligible(v, from),
      )) {
        throw Problem.conflict;
      }
    }
  }
}

extension HandoverGateway on Gateway {
  Future<String> handoverFiles(
    Session s,
    Workspace ws,
    HandoverSelection selection,
    String reason,
    String intent,
  ) async {
    if (reason.trim().length < 5 || reason.length > 1000) throw Problem.invalid;
    final origin = await readMandate(s, ws, selection.from.id);
    final target = await readMandate(s, ws, selection.to.id);
    selection.check(
      origin,
      target,
      selection.files.isEmpty ? [] : await sharedDocuments(s, ws, origin.id),
    );
    final result = await _request(
      '${_professionalPath(s, ws)}/mandates/${origin.id}/handover',
      bearer: s.accessToken,
      key: intent,
      body: {
        'reason': reason.trim(),
        'to_mandate': target.id,
        'evidence_ids': selection.fileIds,
        'report_ids': selection.reportIds,
      },
    );
    if (result['from_mandate'] != origin.id ||
        result['to_mandate'] != target.id ||
        !listEquals(
          (result['evidence_ids'] as List).cast<String>(),
          selection.fileIds,
        ) ||
        !listEquals(
          (result['report_ids'] as List).cast<String>(),
          selection.reportIds,
        )) {
      throw Problem.contract;
    }
    return _id(result, 'id');
  }
}
