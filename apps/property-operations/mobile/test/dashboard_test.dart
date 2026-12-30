import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/portfolio_home.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  test('render native minor units without currency conversion', () {
    expect(formatAmount('JPY', 4001), 'JPY 4,001');
    expect(formatAmount('KWD', -1), '-KWD 0.001');
    expect(formatAmount('NGN', 123456789), 'NGN 1,234,567.89');
  });
  test(
    'guide and financial privacy follow both account and workspace',
    () async {
      SharedPreferences.setMockInitialValues({});
      final store = await SharedPreferences.getInstance();
      WorkspaceGuide guide(String a, String w) =>
          WorkspaceGuide(store, WorkspaceScope(a, w));
      await guide('a', 'personal').save('paused:draft');
      await guide('a', 'personal').mask(true);
      expect(guide('a', 'personal').step, 'paused:draft');
      expect(guide('a', 'personal').hidden, isTrue);
      for (final other in [guide('b', 'personal'), guide('a', 'company')]) {
        expect(other.step, 'welcome');
        expect(other.hidden, isFalse);
      }
    },
  );
  test('missing aggregates, mixed units and invalid layouts fail closed', () {
    final raw = <String, dynamic>{
      'properties': 146,
      'active_tenancies': 12,
      'action_items': <String, dynamic>{},
      'portfolio': <String, dynamic>{
        'properties_by_status': {'ACTIVE': 145, 'DRAFT': 1},
        'property_verification': {'PENDING': 2},
        'identity_verification': 'VERIFIED',
        'pipeline': <String, dynamic>{},
        'operations': <String, dynamic>{},
      },
      'listings_by_status': {'PUBLISHED': 10},
      'money_basis': 'Payment projections',
      'rent_collected_30d': {'NGN': 100, 'USD': 10},
      'obligations_due_next_30d': <String, dynamic>{},
      'arrears': <String, dynamic>{},
      'deposits_held': <String, dynamic>{},
      'shortlet_revenue_30d': <String, dynamic>{},
      'preferences': {
        'widgets': ['RENT', 'PORTFOLIO'],
      },
      'upcoming': [],
    };
    final data = DashboardSnapshot(raw);
    expect(data.properties, 146);
    expect(data.money.values.first, {'NGN': 100, 'USD': 10});
    expect(data.widgets, ['RENT', 'PORTFOLIO']);
    for (final change in [
      {'properties': -1},
      {'arrears': null},
      {
        'deposits_held': {'NGN': 12.5},
      },
      {
        'preferences': {
          'widgets': ['UNKNOWN'],
        },
      },
    ]) {
      expect(
        () => DashboardSnapshot({...raw, ...change}),
        throwsA(Problem.contract),
      );
    }
  });
}
