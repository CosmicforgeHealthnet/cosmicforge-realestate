import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const id = '0193bc5e-f780-7000-8000-000000000001',
      other = '0193bc5e-f780-7000-8000-000000000002';
  final change = {
    'id': other,
    'mandate_id': id,
    'state': 'PROPOSED',
    'kind': 'FEE',
    'amount_minor': 150000,
    'description': 'Second inspection',
    'digest': 'a' * 64,
  };
  final row = <String, dynamic>{
    'id': id,
    'state': 'ACTIVE',
    'version': 2,
    'title': 'Review of title',
    'service': 'TITLE_SEARCH',
    'jurisdiction': 'NG',
    'fee_minor': 5000000,
    'expense_cap_minor': 200000,
    'currency': 'NGN',
    'source_fee': false,
    'members': [],
    'changes': [change],
  };
  test(
    'Mandate controls follow the current state and exclude foreign changes',
    () {
      final m = ClientMandate(row, detail: true);
      expect(m.canAnswer(m.changes.single), isTrue);
      expect(m.canEnd, isTrue);
      expect(m.canAnswer({...change, 'id': id}), isFalse);
      for (final status in ['TERMINATED', 'EXPIRED', 'COMPLETED', 'CLOSED']) {
        final done = ClientMandate({...row, 'state': status}, detail: true);
        expect(done.canEnd, isFalse);
        expect(done.canAnswer(done.changes.single), isFalse);
      }
      final extension = ClientMandate({
        ...row,
        'state': 'EXPIRED',
        'changes': [
          {
            ...change,
            'kind': 'EXTENSION',
            'amount_minor': 0,
            'ends_on': '2030-03-05T00:00:00Z',
          },
        ],
      }, detail: true);
      expect(extension.canAnswer(extension.changes.single), isTrue);
    },
  );
  test(
    'Mandate rejects unrelated team, wrong change, invalid fee or incomplete readback',
    () {
      for (final bad in <Map<String, dynamic>>[
        {'fee_minor': -1},
        {
          'changes': [
            {...change, 'mandate_id': other},
          ],
        },
        {
          'members': [
            {
              'account_id': other,
              'mandate_id': other,
              'active': true,
              'role': 'LEAD',
              'discipline': 'TITLE_SEARCH',
            },
          ],
        },
      ]) {
        expect(
          () => ClientMandate({...row, ...bad}, detail: true),
          throwsA(Problem.contract),
        );
      }
      expect(
        () => ClientMandate({...row}..remove('members'), detail: true),
        throwsA(Problem.contract),
      );
    },
  );
}
