part of 'gateway.dart';

class CompanyWork {
  CompanyWork(this.access, this.place, this.family, {this.parent}) {
    if (access.member == null ||
        !access.workspace.active ||
        access.workspace.kind != WorkspaceKind.business ||
        place.canonical == null ||
        !uuidV7.hasMatch(place.canonical!) ||
        !companyRules.containsKey(family) ||
        !access.permits(rule['read'], place.source) ||
        rule['nested'] != (parent != null) ||
        parent != null && !uuidV7.hasMatch(parent!)) {
      throw Problem.denied;
    }
  }
  final InboxAccess access;
  final InboxProperty place;
  final String family;
  final String? parent;
  Map<String, dynamic> get rule => companyRules[family]!;
  String get path =>
      '/api/v1/property-operations/business${(rule['path'] as String).replaceAll('{id}', parent ?? '')}';
  bool get write => access.permits(rule['write'], place.source);
  Map<String, dynamic> get moves => rule['moves'];
  void check(Session s) {
    access.base(s);
    if (s.membershipVersion != access.workspace.membershipVersion) {
      throw Problem.denied;
    }
  }
}

class CompanyRecord {
  CompanyRecord._(this.work, this.raw)
    : id = _id(raw, 'id'),
      version = _revision(raw, 'version'),
      kind = _text(raw, 'kind'),
      state = _text(raw, 'state'),
      title = _text(raw, 'title') {
    if (raw['scope_kind'] != 'PROPERTY' ||
        raw['property_id'] != work.place.source ||
        raw['scope_id'] != work.place.source ||
        raw['parent_id'] != work.parent ||
        !work.rule['states'].contains(state) ||
        !work.rule['kinds'].contains(kind)) {
      throw Problem.contract;
    }
    for (final field in [
      'approval_id',
      'subject_id',
      'assigned_to',
      'last_actor_id',
    ]) {
      if (raw[field] != null) _id(raw, field);
    }
    DateTime.parse(_text(raw, 'created_at'));
    if (raw['ends_at'] != null) DateTime.parse(_text(raw, 'ends_at'));
    if (raw['evidence_refs'] != null) {
      for (final item in raw['evidence_refs']) {
        if (item is! String || !uuidV7.hasMatch(item)) throw Problem.contract;
      }
    }
  }
  final CompanyWork work;
  final String id, kind, state, title;
  final int version;
  final Map<String, dynamic> raw;
  bool get involved => [
    raw['last_actor_id'],
    raw['assigned_to'],
  ].contains(work.access.member!.actor);
  bool get separated =>
      work.write &&
      involved &&
      work.moves.values.any(
        (v) => v['distinct'] == true && v['frm'].contains(state),
      );
  List<String> get actions => [
    if (work.write)
      for (final step in work.moves.entries)
        if (step.value['frm'].contains(state) &&
            !(step.value['distinct'] == true && involved))
          step.key,
  ];
}

extension CompanyWorkGateway on Gateway {
  Future<({CompanyApprovalTerms terms, String room})> roomApproval(
    Session s,
    CompanyWork work, {
    required String roomId,
    required String kind,
    required DateTime ends,
    required String reason,
    required String key,
    CompanyApprovalTerms? preview,
  }) async {
    work.check(s);
    if (!work.write ||
        work.family != 'data_room_grant' ||
        !work.access.permits('approvals:create', work.place.source)) {
      throw Problem.denied;
    }
    if (!uuidV7.hasMatch(roomId) ||
        !work.rule['kinds'].contains(kind) ||
        key.isEmpty ||
        reason.trim().length < 3 ||
        utf8.encode(reason.trim()).length > 2000 ||
        ends.millisecond != 0 ||
        ends.microsecond != 0 ||
        !ends.isAfter(DateTime.now()) ||
        ends.isAfter(DateTime.now().add(const Duration(days: 90)))) {
      throw Problem.invalid;
    }
    final visit = (await caseRead(
      s,
      CompanyWork(work.access, work.place, 'professional_appointment'),
      work.parent!,
    )).record;
    if (![
      'ACCEPTED',
      'IN_PROGRESS',
      'REPORT_SUBMITTED',
    ].contains(visit.state)) {
      throw Problem.conflict;
    }
    final room = (await caseRead(
      s,
      CompanyWork(work.access, work.place, 'data_room'),
      roomId,
    )).record;
    if (room.state != 'OPEN') throw Problem.conflict;
    final payload = {
      'action': 'PROFESSIONAL_DATA_ROOM_GRANT',
      'scope_kind': 'PROPERTY',
      'scope_id': work.place.canonical,
      'risk': 'HIGH',
      'reason': reason.trim(),
      'operation': {
        'domain': work.family,
        'action': 'CREATE',
        'scope_id': work.place.source,
        'parent_id': work.parent,
        'subject_id': roomId,
        'kind': kind,
        'ends_at': ends.toUtc().toIso8601String().replaceFirst('.000Z', 'Z'),
      },
    };
    Future<CompanyApprovalTerms> send(bool receipt) async {
      final path = receipt ? 'approvals' : 'approval-policies/evaluate';
      return CompanyApprovalTerms(
        await _request(
          '${Gateway._po}/business/$path',
          bearer: s.accessToken,
          canonicalProperty: work.place.canonical,
          requireCanonicalHeader: true,
          key: receipt ? key : '$key-evaluate',
          body: payload,
          requiredStatus: receipt ? 201 : 200,
        ),
        work.access.member!,
        grantProperty: work.place.source,
        receipt: receipt,
      );
    }

    final current = await send(false);
    if (preview == null) return (terms: current, room: room.title);
    if (!current.matches(preview)) throw Problem.conflict;
    final result = await send(true);
    if (!result.matches(preview)) throw Problem.conflict;
    return (terms: result, room: room.title);
  }

  Future<InboxPage> casePlaces(
    Session session,
    InboxAccess access, {
    String? after,
  }) async {
    if (access.member == null ||
        !companyRules.values.any((rule) => access.permits(rule['read']))) {
      throw Problem.denied;
    }
    return InboxPage(
      await _request(
        '${access.base(session)}/properties/origins',
        bearer: session.accessToken,
        method: 'GET',
        after: after,
      ),
      access.workspace,
    );
  }

  Future<List<CompanyRecord>> caseList(
    Session session,
    CompanyWork work,
    int offset,
    String? state,
  ) async {
    work.check(session);
    if (offset < 0 ||
        offset % 20 != 0 ||
        state != null && !work.rule['states'].contains(state)) {
      throw Problem.invalid;
    }
    final data = await _request(
      work.path,
      bearer: session.accessToken,
      method: 'GET',
      canonicalProperty: work.place.canonical,
      requireCanonicalHeader: true,
      filters: {
        'scope_id': work.place.canonical!,
        'limit': 20,
        'offset': offset,
        'state': ?state,
      },
    );
    final rows = _leaseList(
      data['items'],
    ).map((v) => CompanyRecord._(work, v)).toList();
    if (data['limit'] != 20 ||
        data['offset'] != offset ||
        rows.length > 20 ||
        rows.map((v) => v.id).toSet().length != rows.length ||
        state != null && rows.any((v) => v.state != state)) {
      throw Problem.contract;
    }
    return rows;
  }

  Future<({CompanyRecord record, List<InboxRow> history})> caseRead(
    Session session,
    CompanyWork work,
    String id,
  ) async {
    work.check(session);
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final data = await _request(
      '${work.path}/$id',
      bearer: session.accessToken,
      method: 'GET',
      canonicalProperty: work.place.canonical,
      requireCanonicalHeader: true,
    );
    final record = CompanyRecord._(work, _object(data['record']));
    final history = _leaseList(data['history']);
    if (record.id != id ||
        history.length > 500 ||
        history.any(
          (v) =>
              v['entity_id'] != id ||
              v['entity_type'] != work.family ||
              v['action'] is! String ||
              v['to_state'] is! String ||
              DateTime.tryParse(_text(v, 'created_at')) == null,
        )) {
      throw Problem.contract;
    }
    return (record: record, history: history);
  }

  Future<CompanyRecord> changeCase(
    Session session,
    CompanyWork work, {
    required String intent,
    required String reason,
    required List<String> evidence,
    CompanyRecord? original,
    String? action,
    String? reference,
    String? title,
    String? kind,
    String? purpose,
    String? subject,
    String? approval,
    DateTime? ends,
    Practitioner? person,
    Offering? card,
  }) async {
    work.check(session);
    if (!work.write) throw Problem.denied;
    if (intent.isEmpty ||
        reason.trim().length < 3 ||
        utf8.encode(reason).length > 2000 ||
        evidence.length > 20 ||
        !evidence.every(uuidV7.hasMatch)) {
      throw Problem.invalid;
    }
    final body = <String, dynamic>{'reason': reason.trim()};
    String url = work.path, state = work.rule['initial'];
    if (original != null) {
      final before = (await caseRead(session, work, original.id)).record;
      if (before.version != original.version ||
          !before.actions.contains(action)) {
        throw Problem.conflict;
      }
      final step = work.moves[action];
      if (step['reference'] == true &&
              (reference == null ||
                  reference.trim().length < 3 ||
                  reference.length > 300) ||
          step['evidence'] == true && evidence.isEmpty) {
        throw Problem.invalid;
      }
      state = step['to'];
      url += '/${before.id}/transitions';
      body.addAll({
        'version': before.version,
        'action': action,
        if (step['reference'] == true) 'external_reference': reference!.trim(),
        if (step['evidence'] == true) 'evidence_refs': evidence,
      });
    } else {
      if (title == null ||
          title.trim().length < 3 ||
          utf8.encode(title).length > 200 ||
          !work.rule['kinds'].contains(kind)) {
        throw Problem.invalid;
      }
      body.addAll({
        'title': title.trim(),
        'kind': kind,
        if (work.parent == null) 'scope_id': work.place.canonical,
      });
      if (work.parent != null) {
        final a = (await caseRead(
          session,
          CompanyWork(work.access, work.place, 'professional_appointment'),
          work.parent!,
        )).record;
        if (![
          'IN_PROGRESS',
          'REPORT_SUBMITTED',
          if (work.family == 'data_room_grant') 'ACCEPTED',
        ].contains(a.state)) {
          throw Problem.conflict;
        }
      }
      if ([
        'professional_appointment',
        'data_room_grant',
      ].contains(work.family)) {
        if (purpose == null ||
            purpose.trim().length < 5 ||
            utf8.encode(purpose).length > 300) {
          throw Problem.invalid;
        }
        body['attributes'] = {'purpose': purpose.trim()};
      }
      if (work.family == 'professional_appointment') {
        if (card == null || person == null) throw Problem.invalid;
        final service = await offering(session, work.access.workspace, card);
        if (!service.accepting ||
            !service.people.any(
              (p) =>
                  p.id == person.id &&
                  p.profession == kind &&
                  p.expiry.isAfter(DateTime.now()),
            )) {
          throw Problem.conflict;
        }
        body['counterparty_reference'] =
            'professional-services-service:account:${person.id}';
      }
      if (work.family == 'professional_finding') {
        if (evidence.isEmpty) throw Problem.invalid;
        body['evidence_refs'] = evidence;
      }
      if (['data_room_grant', 'due_diligence_item'].contains(work.family)) {
        if (subject == null || !uuidV7.hasMatch(subject)) throw Problem.invalid;
        body['subject_id'] = subject;
      }
      if (work.family == 'data_room_grant') {
        if (ends == null ||
            !ends.isAfter(DateTime.now()) ||
            ends.isAfter(DateTime.now().add(const Duration(days: 90))) ||
            approval == null ||
            !uuidV7.hasMatch(approval)) {
          throw Problem.invalid;
        }
        final room = (await caseRead(
          session,
          CompanyWork(work.access, work.place, 'data_room'),
          subject!,
        )).record;
        if (room.state != 'OPEN') throw Problem.conflict;
        body.addAll({
          'ends_at': ends.toUtc().toIso8601String(),
          'approval_id': approval,
        });
      }
    }
    final result = CompanyRecord._(
      work,
      await _request(
        url,
        bearer: session.accessToken,
        canonicalProperty: work.place.canonical,
        requireCanonicalHeader: true,
        key: intent,
        body: body,
        requiredStatus: original == null ? 201 : 200,
      ),
    );
    if (result.state != state ||
        original != null &&
            (result.id != original.id ||
                result.version != original.version + 1) ||
        original == null &&
            (result.title != title!.trim() ||
                result.kind != kind ||
                result.raw['subject_id'] != subject ||
                result.raw['approval_id'] != approval ||
                person != null &&
                    result.raw['counterparty_reference'] !=
                        body['counterparty_reference'])) {
      throw Problem.contract;
    }
    return result;
  }
}
