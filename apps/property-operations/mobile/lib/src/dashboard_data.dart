part of 'gateway.dart';

const dashboardWidgets = {
  'ACTION_ITEMS',
  'PORTFOLIO',
  'CALENDAR',
  'RENT',
  'SHORTLET',
  'MAINTENANCE',
  'LEADS',
  'INSIGHTS',
};

class DashboardSnapshot {
  DashboardSnapshot(Map<String, dynamic> source) {
    final portfolio = _object(source['portfolio']);
    int count(Object? n) {
      if (n is! int || n < 0) throw Problem.contract;
      return n;
    }

    Map<String, int> group(Object? value, {bool money = false}) =>
        _object(value).map((key, n) {
          if (key.isEmpty ||
              n is! int ||
              (money && !RegExp(r'^[A-Z]{3}$').hasMatch(key))) {
            throw Problem.contract;
          }
          return MapEntry(key, money ? n : count(n));
        });
    properties = count(source['properties']);
    tenancies = count(source['active_tenancies']);
    propertiesByStatus = group(portfolio['properties_by_status']);
    verification = group(portfolio['property_verification']);
    pipeline = group(portfolio['pipeline']);
    operations = group(portfolio['operations']);
    identity = _text(portfolio, 'identity_verification');
    actions = group(source['action_items']);
    listings = group(source['listings_by_status']);
    basis = _text(source, 'money_basis');
    money = {
      'Rent collected · last 30 days': group(
        source['rent_collected_30d'],
        money: true,
      ),
      'Rent due · next 30 days': group(
        source['obligations_due_next_30d'],
        money: true,
      ),
      'Arrears · last 30 days': group(source['arrears'], money: true),
      'Deposits held': group(source['deposits_held'], money: true),
      'Short-let revenue · last 30 days': group(
        source['shortlet_revenue_30d'],
        money: true,
      ),
    };
    final prefs = _object(source['preferences']);
    final layout = prefs['widgets'];
    if (layout is! List ||
        layout.any((v) => v is! String || !dashboardWidgets.contains(v))) {
      throw Problem.contract;
    }
    widgets = List.unmodifiable(layout.cast<String>());
    defaultProperty = prefs['default_property_id'] == null
        ? null
        : _id(prefs, 'default_property_id');
    final items = source['upcoming'];
    if (items is! List) throw Problem.contract;
    calendar = items
        .map(
          (item) => (
            date: _text(_object(item), 'date'),
            title: _text(_object(item), 'title'),
            kind: _text(_object(item), 'kind'),
          ),
        )
        .toList();
  }
  late final List<String> widgets;
  late final String? defaultProperty;
  late final int properties, tenancies;
  late final Map<String, int> propertiesByStatus,
      verification,
      pipeline,
      operations,
      actions,
      listings;
  late final Map<String, Map<String, int>> money;
  late final String identity, basis;
  late final List<({String date, String title, String kind})> calendar;
}

extension DashboardApi on Gateway {
  Future<bool> updateLayout(
    Session account,
    List<String> widgets,
    String? property,
    String key,
  ) async {
    final result = await _request(
      '/api/v1/owner/dashboard/preferences',
      method: 'PUT',
      body: {'widgets': widgets, 'default_property_id': ?property},
      key: key,
      bearer: await _ownerBearer(account),
    );
    final saved = result['widgets'];
    if (saved is! List ||
        !listEquals(saved, widgets) ||
        result['default_property_id'] != property) {
      throw Problem.contract;
    }
    return true;
  }

  Future<DashboardSnapshot> dashboard(Session account) async =>
      DashboardSnapshot(
        await _request(
          '/api/v1/owner/dashboard',
          method: 'GET',
          bearer: await _ownerBearer(account),
        ),
      );
}
