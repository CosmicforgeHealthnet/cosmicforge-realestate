import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('Shared bills need a complete allocation and distinct recipients', () {
    AllocationPlan plan(
      String method,
      int left,
      int right, {
      String name = 'East',
    }) => AllocationPlan(method, [
      (party: 'West', value: left),
      (party: name, value: right),
    ]);
    expect(plan('PERCENTAGE', 6000, 4000).body['shares'], [
      {'party': 'West', 'value': 6000},
      {'party': 'East', 'value': 4000},
    ]);
    expect(plan('EQUAL', 0, 0).shares.length, 2);
    expect(plan('FIXED', 120, 15).shares.first.value, 120);
    expect(plan('SUB_METER', 0, 3).method, 'SUB_METER');
    for (final invalid in [
      () => plan('PERCENTAGE', 6000, 4001),
      () => plan('SUB_METER', 0, 0),
      () => plan('FIXED', 1, -1),
      () => plan('EQUAL', 0, 0, name: ' west '),
      () => plan('OTHER', 1, 1),
    ]) {
      expect(invalid, throwsA(isA<Problem>()));
    }
  });
  test(
    'Utility accounts reject full account numbers and cross-property results',
    () {
      const id = '0193bc5e-f780-7000-8000-000000000001',
          property = '0193bc5e-f780-7000-8000-000000000002';
      const raw = {
        'property_id': property,
        'id': id,
        'provider_name': 'Test water provider',
        'utility_type': 'WATER',
        'responsibility': 'SHARED',
        'meter_type': 'SHARED',
        'version': 1,
        'allocation_rule_version': 0,
        'status': 'ACTIVE',
        'account_ref_last4': '4X20',
      };
      expect(UtilityAccount(raw, property).suffix, '4X20');
      expect(() => UtilityAccount(raw, id), throwsA(isA<Problem>()));
      expect(
        () =>
            UtilityAccount({...raw, 'account_ref_last4': '12121212'}, property),
        throwsA(isA<Problem>()),
      );
    },
  );
}
