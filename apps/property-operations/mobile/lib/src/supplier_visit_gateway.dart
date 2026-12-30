part of 'gateway.dart';

enum VisitTask {
  entry('AUTHORIZE', 'Issue entry code', 'SCHEDULED'),
  revoke('REVOKE', 'Revoke entry', 'SCHEDULED'),
  absent('NO_SHOW', 'Report no-show', 'NO_SHOW'),
  accept('ACCEPT', 'Accept work', 'COMPLETED'),
  rework('REWORK', 'Request rework', 'REWORK'),
  review('REVIEW', 'Review artisan', ''),
  complaint('COMPLAINT', 'Submit complaint', ''),
  appeal('APPEAL', 'Appeal decision', '');

  const VisitTask(this.action, this.label, this.state);
  final String action, label, state;
  bool get feedback => state.isEmpty;
  bool get work => this == accept || this == rework;
}

class SupplierVisit {
  SupplierVisit(this.site, this.order) {
    site.validate(order);
    if (!site.write ||
        order['action'] != 'SUPPLY_SERVICE' ||
        order['state'] != 'ACCEPTED' ||
        order['pending'] != null) {
      throw Problem.denied;
    }
    booking = _id(_object(order['provider']), 'booking_id');
  }
  final SupplySite site;
  final InboxRow order;
  late final String booking;
  bool get approve =>
      site.access.permits('maintenance:approve', site.place.source);
  void check(InboxRow r, {bool feedback = false}) {
    if (_id(r, 'booking_id') != booking ||
        r['source_digest'] != order['digest'] ||
        _id(r, 'command_id') != order['id'] ||
        _id(r, 'request_id') != order['provider']['id']) {
      throw Problem.contract;
    }
    _revision(r, 'version');
    if (r['report_digest'] != null &&
        !RegExp('^[a-f0-9]{64}\$').hasMatch(_text(r, 'report_digest'))) {
      throw Problem.contract;
    }
    if (feedback) {
      final rows = _leaseList(r['items']);
      if (rows.length > 100) throw Problem.contract;
      for (final item in rows) {
        _id(item, 'id');
        _text(item, 'kind');
        _text(item, 'state');
        DateTime.parse(_text(item, 'created_at'));
      }
      return;
    }
    _text(r, 'state');
    if (!DateTime.parse(
      _text(r, 'ends_at'),
    ).isAfter(DateTime.parse(_text(r, 'starts_at')))) {
      throw Problem.contract;
    }
    for (final name in ['before_count', 'after_count']) {
      final count = r[name];
      if (count is! int || count < 0 || count > 8) {
        throw Problem.contract;
      }
    }
    if (r['delay'] != null) {
      final delay = _object(r['delay']);
      if (_revision(delay, 'version') != r['version']) throw Problem.contract;
      DateTime.parse(_text(delay, 'estimated_arrival'));
    }
  }

  bool allowed(InboxRow r, VisitTask task) {
    check(r);
    final ended = !DateTime.parse(r['ends_at']).isAfter(DateTime.now());
    return switch (task) {
      VisitTask.entry => r['state'] == 'SCHEDULED' && !ended,
      VisitTask.revoke => r['state'] == 'SCHEDULED',
      VisitTask.absent => r['state'] == 'SCHEDULED' && ended,
      VisitTask.accept || VisitTask.rework =>
        approve && r['state'] == 'SUBMITTED' && r['report_digest'] != null,
      VisitTask.review =>
        r['state'] == 'COMPLETED' && r['report_digest'] != null,
      _ => true,
    };
  }
}

extension SupplierVisitGateway on Gateway {
  Future<InboxRow> supplierVisit(
    Session s,
    SupplierVisit target, {
    bool feedback = false,
    InboxRow? before,
    VisitTask? task,
    InboxRow? body,
    String? intent,
    String? phase,
    int? index,
  }) async {
    final site = target.site;
    final path =
        '${_supplyRoot(site)}/supply/orders/${target.order["id"]}/visit';
    final bearer = await _supplyBearer(s, site);
    if (feedback) {
      final r = await _request('$path/feedback', method: 'GET', bearer: bearer);
      target.check(r, feedback: true);
      return r;
    }
    final live = await _request(path, method: 'GET', bearer: bearer);
    target.check(live);
    if (task == null && phase == null) return live;
    if (before == null ||
        before['version'] != live['version'] ||
        before['report_digest'] != live['report_digest'] ||
        intent == null) {
      throw Problem.conflict;
    }
    target.check(before);
    if (phase != null) {
      if (!['BEFORE', 'AFTER'].contains(phase) ||
          index == null ||
          index < 0 ||
          index >= live[phase == 'BEFORE' ? 'before_count' : 'after_count'] ||
          live['report_digest'] == null) {
        throw Problem.invalid;
      }
      final link = await _request(
        '$path/evidence',
        bearer: bearer,
        key: intent,
        body: {
          'phase': phase,
          'index': index,
          'report_digest': live['report_digest'],
        },
      );
      if (!DateTime.parse(_text(link, 'expires_at')).isAfter(DateTime.now())) {
        throw Problem.unavailable;
      }
      return link;
    }
    if (task == null || body == null || !target.allowed(live, task)) {
      throw Problem.denied;
    }
    final result = await _request(
      task.feedback ? '$path/feedback' : path,
      bearer: bearer,
      key: intent,
      body: {
        ...body,
        'version': live['version'],
        if (task.feedback) 'kind': task.action else 'action': task.action,
        if (task.feedback || task.work) 'report_digest': ?live['report_digest'],
      },
    );
    if (task.feedback) {
      target.check(result, feedback: true);
      final entries = _leaseList(result['items']);
      if (result['version'] != live['version'] ||
          result['report_digest'] != live['report_digest'] ||
          entries.length != 1 ||
          entries.single['kind'] != task.action) {
        throw Problem.contract;
      }
    } else if (result['id'] != target.booking ||
        result['version'] != live['version'] + 1 ||
        result['state'] != task.state) {
      throw Problem.contract;
    }
    return result;
  }

  Future<Uint8List> supplierPhoto(
    Session s,
    SupplierVisit target,
    InboxRow v,
    String phase,
    int index,
    CancelToken token,
  ) async {
    final link = await supplierVisit(
      s,
      target,
      before: v,
      phase: phase,
      index: index,
      intent: newIntent(),
    );
    final bytes = await _privateDownload(
      _text(link, 'url'),
      token,
      15 * 1024 * 1024,
    );
    if (!DateTime.parse(_text(link, 'expires_at')).isAfter(DateTime.now()) ||
        bytes.length < 8 ||
        !(bytes[0] == 255 && bytes[1] == 216 && bytes[2] == 255 ||
            bytes[0] == 137 &&
                String.fromCharCodes(bytes.skip(1).take(3)) == 'PNG')) {
      throw Problem.contract;
    }
    return bytes;
  }
}
