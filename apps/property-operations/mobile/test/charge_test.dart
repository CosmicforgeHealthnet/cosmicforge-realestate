import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const id = '0193bc5e-f780-7000-8000-000000000001',
      property = '0193bc5e-f780-7000-8000-000000000002';
  const raw = {
    'property_id': property,
    'id': id,
    'status': 'APPROVED',
    'period_start': '2027-01-01',
    'period_end': '2027-12-31',
    'currency': 'NGN',
    'version': 2,
    'total_expected_minor': 4500000,
    'lines': [
      {
        'category': 'CLEANING',
        'expected_minor': 4500000,
        'actual_minor': 0,
        'billed_minor': 375000,
        'paid_minor': 0,
        'adjusted_minor': -12500,
      },
    ],
  };
  final b = ServiceBudget(raw, property);
  test(
    'Service charge approvals preserve the ordered categories and exclude item totals',
    () {
      expect(b.lines.single.adjusted, -12500);
      expect(b.draft['categories'], [
        {'category': 'CLEANING', 'expected_minor': 4500000},
      ]);
      expect(
        () => ServiceBudget({...raw, 'total_expected_minor': 0}, property),
        throwsA(isA<Problem>()),
      );
      expect(() => ServiceBudget(raw, id), throwsA(isA<Problem>()));
    },
  );
  test(
    'Block late entries, paid items without evidence and unlinked adjustments locally',
    () async {
      final api = Gateway('http://127.0.0.1:1');
      addTearDown(api.close);
      final s = Session(
        accountId: property,
        id: id,
        accessToken: 'fixture-token',
        refreshToken: 'fixture-refresh',
        expiresAt: DateTime.now().add(const Duration(minutes: 10)),
      );
      Future<ChargeEntry> add(ServiceBudget row, String type) =>
          api.addCharge(s, row, {
            'category': 'CLEANING',
            'item_type': type,
            'amount_minor': 100,
            'evidence_media_ids': <String>[],
          }, api.newIntent());
      for (final kind in ['ACTUAL', 'PAID', 'ADJUSTMENT']) {
        await expectLater(add(b, kind), throwsA(Problem.invalid));
      }
      final closed = ServiceBudget({...raw, 'status': 'CLOSED'}, property);
      await expectLater(add(closed, 'BILLED'), throwsA(Problem.invalid));
      await expectLater(api.advanceBudget(s, closed), throwsA(Problem.invalid));
    },
  );
}
