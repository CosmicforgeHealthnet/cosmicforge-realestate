part of 'gateway.dart';

enum RepairAction {
  triage('', 'Save assessment'),
  source('request-quotes', 'Open quoting'),
  quote('quotes', 'Record quote'),
  approve('approve', 'Confirm quote decision'),
  split('cost-share', 'Offer tenant split'),
  update('job-events', 'Save job update'),
  review('completion', 'Confirm work review'),
  payment('offline-payment', 'Record external payment'),
  warranty('warranty-claim', 'Request warranty work'),
  cancel('cancel', 'Cancel request'),
  change('change-orders', 'Add extra work'),
  decision('decision', 'Decide change order');

  const RepairAction(this.path, this.label);
  final String path, label;
}

extension RepairGateway on Gateway {
  String _repairPath(MaintenanceTicket r) =>
      '/api/v1/owner/maintenance/${r.id}';
  void _checkRepairLink(
    MaintenanceTicket r,
    Map<String, dynamic> data, {
    bool split = false,
  }) {
    if (_id(data, 'request_id') != r.id) throw Problem.contract;
    if (split) {
      _id(data, 'quote_id');
      _revision(data, 'request_version');
      _text(data, 'state');
      if (_currency(data) != r.currency ||
          _text(data, 'digest').length != 64 ||
          _integer(data, 'owner_minor') + _integer(data, 'resident_minor') !=
              _integer(data, 'owner_fronts_minor')) {
        throw Problem.contract;
      }
    } else if (_id(data, 'job_id') != r.job?['id']) {
      throw Problem.contract;
    }
  }

  Future<List<Map<String, dynamic>>> repairChanges(
    Session s,
    MaintenanceTicket r,
  ) async {
    final raw = await _request(
      '${_repairPath(r)}/change-orders',
      method: 'GET',
      bearer: await _ownerBearer(s),
      paginated: true,
    );
    if (_object(raw['page'])['has_more'] != false) throw Problem.contract;
    final list = _leaseList(raw['data']);
    for (final row in list) {
      if (_id(row, 'request_id') != r.id ||
          _currency(row) != r.currency ||
          _integer(row, 'amount_minor') <= 0) {
        throw Problem.contract;
      }
      _id(row, 'id');
      _revision(row, 'version');
      _text(row, 'status');
    }
    return list;
  }

  Future<Map<String, dynamic>> repairEvidence(
    Session s,
    MaintenanceTicket r, {
    required bool split,
  }) async {
    final raw = await _request(
      '${_repairPath(r)}/${split ? "cost-share" : "asset-service"}',
      method: 'GET',
      bearer: await _ownerBearer(s),
    );
    _checkRepairLink(r, raw, split: split);
    if (!split) {
      if (_id(raw, 'asset_id') != r.asset) throw Problem.contract;
      for (final visit in _leaseList(raw['history'] ?? [])) {
        _object(visit['report']);
      }
    }
    return raw;
  }

  Future<MaintenanceTicket> repairUpdate(
    Session s,
    MaintenanceTicket r,
    RepairAction action,
    Map<String, dynamic> body,
    String intent, {
    Map<String, dynamic>? change,
  }) async {
    final triage = action == RepairAction.triage;
    final decide = action == RepairAction.decision;
    if (action == RepairAction.approve &&
        body['decision'] == 'APPROVE' &&
        body['payment_collection'] != 'OFF_PLATFORM') {
      throw Problem.invalid;
    }
    if (action == RepairAction.review &&
        body['decision'] == 'ACCEPT' &&
        r.job?['payment_collection'] != 'OFF_PLATFORM') {
      throw Problem.invalid;
    }
    if (action == RepairAction.update &&
        body['event_type'] == 'PAYMENT_ACKNOWLEDGED') {
      throw Problem.invalid;
    }
    if (decide &&
        (change == null ||
            change['request_id'] != r.id ||
            change['job_id'] != r.job?['id'] ||
            change['status'] != 'PROPOSED')) {
      throw Problem.invalid;
    }
    final suffix = triage
        ? ''
        : decide
        ? '/change-orders/${_id(change!, "id")}/decision'
        : '/${action.path}';
    final raw = await _request(
      _repairPath(r) + suffix,
      method: triage ? 'PATCH' : 'POST',
      body: {...body, if (action == RepairAction.update) 'event_id': intent},
      key: intent,
      version: triage
          ? r.version
          : decide
          ? _revision(change!, 'version')
          : null,
      bearer: await _ownerBearer(s),
    );
    if (decide ||
        action == RepairAction.change ||
        action == RepairAction.split) {
      _checkRepairLink(r, raw, split: action == RepairAction.split);
      if (decide && raw['id'] != change!['id'] ||
          action == RepairAction.split && raw['quote_id'] != body['quote_id']) {
        throw Problem.contract;
      }
      return r;
    }
    final row = MaintenanceTicket(raw);
    if (row.propertyId != r.propertyId ||
        (action == RepairAction.warranty
            ? row.source != r.id
            : row.id != r.id)) {
      throw Problem.contract;
    }
    return row;
  }
}
