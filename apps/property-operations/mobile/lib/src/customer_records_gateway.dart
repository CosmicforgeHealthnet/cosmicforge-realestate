part of 'gateway.dart';

enum CustomerRegister {
  passes('customer-access', 'Access passes'),
  files('customer-files', 'Shared files'),
  remedies('remedies', 'Remedies'),
  financing('financing-statuses', 'Financing');

  const CustomerRegister(this.path, this.label);
  final String path, label;
}

void _holderRow(
  InboxRow row,
  CustomerRegister register,
  InboxAccess access,
  String property,
) {
  final deal = register == CustomerRegister.files ? row['deal'] : row;
  final personal = access.member == null;
  if (deal is! InboxRow ||
      deal['source_domain'] !=
          (personal ? 'individual-owner' : 'business-operations') ||
      _id(row, 'property_id') != property) {
    throw Problem.contract;
  }
  _id(deal, 'record_id');
  _text(deal, 'kind');
  _id(row, register == CustomerRegister.financing ? 'request_id' : 'id');
  void time(String name) {
    DateTime.parse(_text(row, name));
  }

  switch (register) {
    case CustomerRegister.passes:
      for (final name in ['purpose', 'method', 'state']) {
        _text(row, name);
      }
      if (row.containsKey('code') ||
          row['one_time'] is! bool ||
          row['has_code'] is! bool ||
          row['reset_due'] is! bool ||
          row['manual_fallback'] is! String) {
        throw Problem.contract;
      }
      time('starts_at');
      time('ends_at');
      if (row['device_failed_at'] != null) time('device_failed_at');
      _revision(row, 'version');
    case CustomerRegister.financing:
      time('updated_at');
      if (![
        'PENDING',
        'MET',
        'NOT_MET',
        'NO_LONGER_SHARED',
      ].contains(row['status'])) {
        throw Problem.contract;
      }
    case CustomerRegister.files:
      time('expires_at');
      _text(row, 'category');
      _text(row, 'title');
      _integer(row, 'reads');
      for (final name in ['withdrawn_at', 'last_read_at']) {
        if (row[name] != null) time(name);
      }
    case CustomerRegister.remedies:
      _revision(row, 'version');
      time('answer_by');
      _text(row, 'reason');
      _text(row, 'wanted');
      _text(row, 'state');
      if (row['due_on'] != null) time('due_on');
      if (row['amount_minor'] != null) {
        _integer(row, 'amount_minor');
        _text(row, 'currency');
      }
      if (row['facts_support_it'] is! bool) throw Problem.contract;
  }
  if (row['history'] != null) {
    for (final entry in _leaseList(row['history'])) {
      DateTime.parse(_text(entry, 'at'));
      _text(entry, 'action');
      _text(entry, 'by');
    }
  }
}

extension HolderApi on Gateway {
  String _holderPath(
    Session s,
    InboxAccess a,
    String property,
    CustomerRegister register, {
    bool write = false,
  }) {
    if (!uuidV7.hasMatch(property) ||
        !a.permits('pms:read', property) ||
        write && !a.permits('pms:write', property)) {
      throw Problem.denied;
    }
    return '${a.base(s)}/${register.path}';
  }

  Future<List<InboxRow>> holderList(
    Session s,
    InboxAccess a,
    String property,
    CustomerRegister register,
  ) async {
    final raw = await _request(
      _holderPath(s, a, property, register),
      method: 'GET',
      bearer: s.accessToken,
      filters: {'property_id': property},
    );
    final rows = _leaseList(raw['items']);
    if (rows.length > 200) throw Problem.contract;
    for (final row in rows) {
      _holderRow(row, register, a, property);
    }
    return rows;
  }

  Future<InboxRow> holderPass(
    Session s,
    InboxAccess a,
    String property,
    String pass,
  ) async {
    if (!uuidV7.hasMatch(pass)) throw Problem.invalid;
    const register = CustomerRegister.passes;
    final row = await _request(
      '${_holderPath(s, a, property, register)}/$pass',
      method: 'GET',
      bearer: s.accessToken,
    );
    _holderRow(row, register, a, property);
    if (_id(row, 'id') != pass) throw Problem.contract;
    return row;
  }

  Future<InboxRow> changeHolderRecord(
    Session s,
    InboxAccess a,
    String property,
    CustomerRegister register,
    InboxRow input,
    String intent, {
    String? id,
  }) async {
    var path = _holderPath(s, a, property, register, write: true);
    if (register == CustomerRegister.financing) throw Problem.denied;
    final body = {...input};
    if (id == null) {
      if (register == CustomerRegister.remedies ||
          !uuidV7.hasMatch(_text(input, 'record_id'))) {
        throw Problem.invalid;
      }
      body['property_id'] = property;
      if (register == CustomerRegister.files) {
        _id(body, 'media_id');
        if (!DateTime.parse(
          _text(body, 'expires_at'),
        ).isAfter(DateTime.now())) {
          throw Problem.invalid;
        }
      } else {
        final starts = DateTime.parse(_text(body, 'starts_at')),
            ends = DateTime.parse(_text(body, 'ends_at'));
        final temporary = [
          'VIEWING',
          'MOVE_IN',
          'MOVE_OUT',
          'MAINTENANCE',
        ].contains(body['purpose']);
        if (!ends.isAfter(starts) ||
            !ends.isAfter(DateTime.now()) ||
            temporary && ends.difference(starts) > const Duration(days: 1) ||
            ![
              'viewing',
              'tenancy',
              if (a.member == null) 'shortlet',
            ].contains(body['kind']) ||
            ['CODE', 'LOCKBOX'].contains(body['method']) !=
                _optional(body, 'code').isNotEmpty ||
            ['CODE', 'LOCKBOX', 'DIGITAL_KEY'].contains(body['method']) &&
                _optional(body, 'manual_fallback').length < 5) {
          throw Problem.invalid;
        }
      }
    } else {
      if (!uuidV7.hasMatch(id)) throw Problem.invalid;
      final old = register == CustomerRegister.passes
          ? await holderPass(s, a, property, id)
          : (await holderList(
              s,
              a,
              property,
              register,
            )).where((v) => v['id'] == id).firstOrNull;
      if (old == null ||
          old['version'] != body['version'] ||
          old['withdrawn_at'] != null) {
        throw Problem.conflict;
      }
      path +=
          '/$id/${register == CustomerRegister.files ? "withdraw" : "steps"}';
    }
    final row = await _request(
      path,
      bearer: s.accessToken,
      key: intent,
      body: body,
    );
    _holderRow(row, register, a, property);
    final deal = register == CustomerRegister.files ? row['deal'] : row;
    if (id == null) {
      if (deal['record_id'] != input['record_id'] ||
          deal['kind'] != input['kind'] ||
          register == CustomerRegister.files &&
              (row['category'] != input['category'] ||
                  row['withdrawn_at'] != null) ||
          register == CustomerRegister.passes &&
              (row['purpose'] != input['purpose'] ||
                  row['method'] != input['method'] ||
                  row['one_time'] != input['one_time'] ||
                  row['has_code'] != _optional(input, 'code').isNotEmpty ||
                  ['starts_at', 'ends_at'].any(
                    (k) => !DateTime.parse(
                      row[k],
                    ).isAtSameMomentAs(DateTime.parse(input[k])),
                  ))) {
        throw Problem.contract;
      }
    } else if (row['id'] != id ||
        (register == CustomerRegister.files
            ? row['withdrawn_at'] == null
            : row['version'] != input['version'] + 1) ||
        register == CustomerRegister.remedies &&
            row['state'] !=
                {
                  'OFFER': 'OFFERED',
                  'REFUSE': 'REFUSED',
                  'DONE': 'DONE',
                }[input['action']]) {
      throw Problem.contract;
    }
    return row;
  }
}
