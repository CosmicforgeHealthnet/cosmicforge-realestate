part of 'gateway.dart';

enum SiteAction {
  receipt('Review handover', ''),
  accept('Accept handover', ''),
  defects('View defects', '/defects'),
  report('Report defect', '/defects'),
  care('View aftercare', '/aftercare'),
  link('Link aftercare', '/aftercare'),
  photo('Review private photo', '/evidence');

  const SiteAction(this.title, this.path);
  final String title, path;
  bool get write => this == accept || this == report || this == link;
}

extension ProjectCompletion on ProjectSite {
  bool allowed(SiteAction a) {
    if (!read) return false;
    if (a == SiteAction.accept) return can(ProjectAction.approve);
    if (a.write && !access.permits('projects:write', place.source)) {
      return false;
    }
    if (a == SiteAction.care || a == SiteAction.link) {
      for (final name in ['maintenance', 'housekeeping']) {
        if (!access.permits('$name:read', place.source) ||
            a.write && !access.permits('$name:write', place.source)) {
          return false;
        }
      }
    }
    return true;
  }

  void validateReceipt(InboxRow r, String reference) {
    final h = _object(r['handover']), o = _object(h['outcome']);
    if (r['acceptance_id'] != null) {
      _id(r, 'acceptance_id');
      if (DateTime.tryParse(_text(r, 'accepted_at')) == null) {
        throw Problem.contract;
      }
    } else if (r['accepted_at'] != null) {
      throw Problem.contract;
    }
    _id(h, 'id');
    _revision(h, 'version');
    _text(h, 'summary');
    _text(h, 'finding');
    _id(o, 'contract_id');
    if (h['state'] != 'APPROVED' ||
        _id(h, 'contractor_account_id') == _id(h, 'inspector_account_id') ||
        o['grant_id'] != reference ||
        o['currency'] != 'NGN' ||
        !RegExp(r'^[a-f0-9]{64}$').hasMatch(_text(h, 'digest'))) {
      throw Problem.contract;
    }
    final lines = _leaseList(o['lines']);
    final ids = <String>{};
    var total = 0;
    if (lines.isEmpty || lines.length > 100) {
      throw Problem.contract;
    }
    for (final l in lines) {
      if (!ids.add(_id(l, 'line_id')) ||
          l['amount_minor'] is! int ||
          l['amount_minor'] < 0) {
        throw Problem.contract;
      }
      total += l['amount_minor'] as int;
      _id(l, 'request_id');
      _text(l, 'evidence_digest');
      if (l['booking_id'] != null) {
        _id(l, 'booking_id');
      }
      if (l['workmanship'] != null) {
        final w = _object(l['workmanship']);
        _id(w, 'warranty_id');
        _text(w, 'terms');
        if (w['booking_id'] != l['booking_id'] ||
            DateTime.tryParse(_text(w, 'starts_at')) == null ||
            DateTime.tryParse(_text(w, 'ends_at')) == null) {
          throw Problem.contract;
        }
      }
      if (l['hire'] != null) {
        final e = _object(l['hire']);
        if (e['refunded_deposit_minor'] is! int || e['usage_minutes'] is! int) {
          throw Problem.contract;
        }
      }
      if (l['invoice_matches'] != null) {
        for (final m in _leaseList(l['invoice_matches'])) {
          _id(m, 'invoice_id');
          _id(m, 'order_id');
          if (m['amount_minor'] is! int) {
            throw Problem.contract;
          }
        }
      }
    }
    if (total != o['supply_total_minor'] || total > 9000000000000000) {
      throw Problem.contract;
    }
    if (r['development_milestone'] != null) {
      milestone(_object(r['development_milestone']));
    }
  }

  void milestone(InboxRow value) {
    for (final k in ['development', 'milestone', 'certification']) {
      _id(value, '${k}_id');
      _revision(value, '${k}_version');
    }
  }
}

extension SiteHandoverGateway on Gateway {
  Future<InboxRow> siteHandover(
    Session s,
    ProjectSite site,
    String reference,
    SiteAction action, {
    InboxRow? receipt,
    String? before,
    String? intent,
    InboxRow values = const {},
  }) async {
    if (!site.allowed(action) ||
        !uuidV7.hasMatch(reference) ||
        action == SiteAction.photo) {
      throw Problem.denied;
    }
    final route =
        '${site.root(s, ProjectAction.read)}/$reference/handover${action.path}';
    if (action.write && !uuidV7.hasMatch(intent ?? '')) {
      throw Problem.invalid;
    }
    if (before != null &&
        (action != SiteAction.defects || !uuidV7.hasMatch(before))) {
      throw Problem.invalid;
    }
    InboxRow? body;
    final a = receipt?['acceptance_id'];
    final h = receipt?['handover'];
    if (action != SiteAction.receipt) {
      if (receipt == null) {
        throw Problem.invalid;
      }
      site.validateReceipt(receipt, reference);
      if ((a == null) != (action == SiteAction.accept)) {
        throw Problem.conflict;
      }
    }
    String text(String key, int max) {
      final value = _optional(values, key).trim();
      if (value.length < 3 || utf8.encode(value).length > max) {
        throw Problem.invalid;
      }
      return value;
    }

    if (action == SiteAction.accept) {
      final company = site.access.member != null;
      if (company && !uuidV7.hasMatch('${values["approval_id"]}')) {
        throw Problem.invalid;
      }
      final link = values['development_milestone'];
      if (link != null) {
        if (!company) {
          throw Problem.denied;
        }
        site.milestone(_object(link));
      }
      body = {
        'reason': text('reason', 1000),
        'digest': h['digest'],
        'version': h['version'],
        if (company) 'approval_id': values['approval_id'],
        'development_milestone': ?link,
      };
    } else if (action == SiteAction.report) {
      body = {
        'acceptance_id': a,
        'reference': intent,
        'handover_digest': h['digest'],
        'issue': text('issue', 1500),
      };
    } else if (action == SiteAction.link) {
      final cleaning = values['cleaning_id'], schedule = values['schedule_id'];
      if (cleaning == schedule ||
          !uuidV7.hasMatch('$cleaning') ||
          !uuidV7.hasMatch('$schedule')) {
        throw Problem.invalid;
      }
      body = {
        'cleaning_id': cleaning,
        'schedule_id': schedule,
        'acceptance_id': a,
        'digest': h['digest'],
      };
    }
    final row = await _request(
      route,
      method: body == null ? 'GET' : 'POST',
      key: action.write ? intent : null,
      body: body,
      bearer: s.accessToken,
      filters: before == null ? null : {'before': before},
      canonicalProperty: site.place.canonical,
      requireCanonicalHeader: true,
    );
    if (action == SiteAction.receipt || action == SiteAction.accept) {
      site.validateReceipt(row, reference);
      final checked = _object(row['handover']);
      if (action.write &&
          (checked['digest'] != h['digest'] ||
              checked['version'] != h['version'] ||
              row['acceptance_id'] == null ||
              site.access.member != null &&
                  row['acceptance_id'] != values['approval_id'])) {
        throw Problem.conflict;
      }
    } else if (action == SiteAction.care || action == SiteAction.link) {
      final work = _object(row['work']);
      _id(work, 'cleaning_id');
      _id(work, 'schedule_id');
      _revision(row, 'interval_days');
      _text(row, 'next_due_on');
      if (row['project_authorization_id'] != reference ||
          row['property_id'] != site.place.source ||
          work['acceptance_id'] != a ||
          work['digest'] != h['digest'] ||
          action.write &&
              (work['cleaning_id'] != values['cleaning_id'] ||
                  work['schedule_id'] != values['schedule_id'])) {
        throw Problem.contract;
      }
    } else {
      final scope = _object(row['scope']), items = _leaseList(row['items']);
      if (scope['grant_id'] != reference ||
          scope['handover_digest'] != h['digest'] ||
          scope['acceptance_id'] != a ||
          items.length > 100 ||
          action.write && items.length != 1) {
        throw Problem.contract;
      }
      var cursor = before;
      for (final d in items) {
        _revision(d, 'version');
        _text(d, 'state');
        final report = _object(d['report']), ref = _id(report, 'reference');
        if (report['acceptance_id'] != a ||
            report['handover_digest'] != h['digest'] ||
            cursor != null && ref.compareTo(cursor) >= 0 ||
            action.write &&
                (ref != intent || report['issue'] != body!['issue'])) {
          throw Problem.contract;
        }
        cursor = ref;
      }
    }
    return row;
  }

  Future<Uint8List> sitePhoto(
    Session s,
    ProjectSite site,
    String reference,
    InboxRow receipt,
    InboxRow line,
    String phase,
    int index,
    CancelToken token,
  ) async {
    site.validateReceipt(receipt, reference);
    if (!uuidV7.hasMatch(reference) ||
        receipt['acceptance_id'] != null ||
        !['BEFORE', 'AFTER'].contains(phase) ||
        index < 0 ||
        index >= 8 ||
        line['booking_id'] == null ||
        !_leaseList(receipt['handover']['outcome']['lines']).any(
          (item) =>
              item['booking_id'] == line['booking_id'] &&
              item['request_id'] == line['request_id'] &&
              item['evidence_digest'] == line['evidence_digest'],
        )) {
      throw Problem.denied;
    }
    final link = await _request(
      '${site.root(s, ProjectAction.read)}/$reference/handover/evidence',
      bearer: s.accessToken,
      body: {
        'request_id': line['request_id'],
        'booking_id': line['booking_id'],
        'report_digest': line['evidence_digest'],
        'phase': phase,
        'index': index,
      },
      canonicalProperty: site.place.canonical,
      requireCanonicalHeader: true,
    );
    if (!DateTime.parse(_text(link, 'expires_at')).isAfter(DateTime.now())) {
      throw Problem.unavailable;
    }
    return _privateDownload(_text(link, 'url'), token, 15 * 1024 * 1024);
  }
}
