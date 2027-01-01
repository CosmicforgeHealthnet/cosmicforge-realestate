part of 'gateway.dart';

enum RegisterSection {
  ownership('Authority history', 'ownership', 'claim_type', 'status'),
  history('Property events', 'history', 'summary', 'event_type'),
  parcels('Land parcels', 'parcels', 'parcel_ref', 'status'),
  units('Units', 'units', 'label', 'status'),
  assets('Property assets', 'assets', 'name', 'status'),
  utilities('Utility accounts', 'utilities', 'provider_name', 'status'),
  readings('Meter readings', 'meter-readings', 'unit', 'reading_type'),
  bills('Utility bills', 'utility-bills', 'period_start', 'status'),
  observations('Observations', 'observations', 'summary', 'status'),
  schedules('Preventive work', 'preventive-schedules', 'title', 'status');

  const RegisterSection(this.title, this.path, this.nameKey, this.statusKey);
  final String title, path, nameKey, statusKey;
}

class RegisteredPage {
  const RegisteredPage(this.items, this.next);
  final List<InboxRow> items;
  final String? next;
}

extension RegisterReads on Gateway {
  Future<RegisteredPage> registerRows(
    Session session,
    PassportScope scope,
    RegisterSection key, {
    String? cursor,
    String? account,
    bool archived = false,
  }) async {
    if (scope.access.member != null) throw Problem.denied;
    scope.base(session, PassportTab.records);
    final place = scope.place;
    final ref = place.canonical!;
    final utility =
        key == RegisterSection.bills || key == RegisterSection.readings;
    if (cursor != null &&
            (cursor.isEmpty ||
                cursor.length > 512 ||
                key != RegisterSection.history) ||
        account != null && (!utility || !uuidV7.hasMatch(account)) ||
        archived &&
            key != RegisterSection.units &&
            key != RegisterSection.assets) {
      throw Problem.invalid;
    }
    final base = '${Gateway._po}/personal/properties/$ref';
    final record = await _request(
      base,
      method: 'GET',
      bearer: session.accessToken,
      canonicalProperty: ref,
      requireCanonicalHeader: true,
    );
    if (_id(record, 'id') != place.source) throw Problem.contract;
    final ownership = key == RegisterSection.ownership;
    final result = await _request(
      '$base/${key.path}',
      method: 'GET',
      bearer: session.accessToken,
      canonicalProperty: ref,
      requireCanonicalHeader: true,
      paginated: !ownership,
      filters: {
        if (key == RegisterSection.history) 'limit': 20,
        'cursor': ?cursor,
        'utility_account_id': ?account,
        if (archived)
          (key == RegisterSection.units
                  ? 'include_archived'
                  : 'include_retired'):
              'true',
      },
    );
    final List<InboxRow> rows;
    String? next;
    if (ownership) {
      if (_id(result, 'property_id') != place.source ||
          !result.containsKey('primary')) {
        throw Problem.contract;
      }
      rows = [
        if (result['primary'] != null)
          {..._object(result['primary']), 'current': true},
        for (final prev in _leaseList(result['previous_records']))
          {...prev, 'current': false},
      ];
    } else {
      rows = _leaseList(result['data']);
      final page = _object(result['page']);
      if (page['has_more'] is! bool) throw Problem.contract;
      if (page['has_more']) {
        next = _text(page, 'next_cursor');
        if (next == cursor ||
            rows.isEmpty ||
            key != RegisterSection.history ||
            next.length > 512) {
          throw Problem.contract;
        }
      }
    }
    final seen = <String>{};
    for (final row in rows) {
      if (!seen.add(_id(row, 'id')) ||
          (!ownership && key != RegisterSection.history && !utility ||
                  row.containsKey('property_id')) &&
              _id(row, 'property_id') != place.source) {
        throw Problem.contract;
      }
      _text(row, key.statusKey);
      if (key == RegisterSection.history && row['summary'] == '') {
        row['summary'] = _text(row, key.statusKey);
      }
      _text(row, key.nameKey);
      if (utility) {
        final owner = _id(row, 'utility_account_id');
        if (account != null && owner != account) throw Problem.contract;
        if (key == RegisterSection.bills) {
          if (row['amount_minor'] is! int ||
              !RegExp(r'^[A-Z]{3}$').hasMatch(_text(row, 'currency'))) {
            throw Problem.contract;
          }
          _text(row, 'period_end');
        } else if (row['value'] is! num) {
          throw Problem.contract;
        }
      }
    }
    return RegisteredPage(rows, next);
  }
}
