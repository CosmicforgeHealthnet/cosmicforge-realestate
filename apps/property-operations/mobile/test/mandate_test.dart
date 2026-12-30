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
    'Only the active mandate can decide the exact professional work proposal',
    () {
      final m = ClientMandate(row, detail: true);
      final review = <String, dynamic>{
        'mandate_id': id,
        'id': other,
        'version': 2,
        'title': 'Review estimate',
        'subject_type': 'VARIATION',
        'subject_id': other,
        'amount_minor': -250000,
        'currency': 'NGN',
        'detail': {'after_minor': 125000},
        'digest': 'a' * 64,
        'state': 'PENDING',
      };
      MandateItem item(Map<String, dynamic> edit) =>
          MandateItem(MandateSection.approvals, {...review, ...edit}, id);
      expect(item({}).available(m), [
        MandateAction.approve,
        MandateAction.decline,
      ]);
      expect(item({'state': 'STALE'}).available(m), isEmpty);
      expect(
        item({}).available(ClientMandate({...row, 'id': other, 'changes': []})),
        isEmpty,
      );
      expect(
        item({}).available(ClientMandate({...row, 'state': 'TERMINATED'})),
        isEmpty,
      );
      expect(() => item({'mandate_id': other}), throwsA(Problem.contract));
      expect(() => item({'digest': 'bad'}), throwsA(Problem.contract));
      expect(() => item({'currency': ''}), throwsA(Problem.contract));
      expect(
        item({
          'subject_type': 'DRAWING',
          'amount_minor': 0,
          'currency': '',
        }).available(m),
        hasLength(2),
      );
    },
  );
  test(
    'Read acknowledgement is separate from resolution and clients cannot answer their own questions',
    () {
      final m = ClientMandate(row);
      final ref = <String, dynamic>{
        'id': other,
        'mandate_id': id,
        'version': 1,
        'state': 'OPEN',
      };
      final safety = {
        ...ref,
        'title': 'Restricted access',
        'case_id': other,
        'advice': 'East entrance',
      };
      expect(MandateItem(MandateSection.escalations, safety, id).available(m), [
        MandateAction.read,
      ]);
      expect(
        MandateItem(MandateSection.escalations, {
          ...safety,
          'state': 'ACKNOWLEDGED',
        }, id).available(m),
        isEmpty,
      );
      final q = {...ref, 'side': 'PROVIDER', 'question': 'Which office?'};
      expect(MandateItem(MandateSection.questions, q, id).available(m), [
        MandateAction.reply,
      ]);
      expect(
        MandateItem(MandateSection.questions, {
          ...q,
          'side': 'CLIENT',
        }, id).available(m),
        isEmpty,
      );
      expect(
        MandateItem(MandateSection.questions, {
          ...q,
          'state': 'ANSWERED',
        }, id).available(m),
        isEmpty,
      );
      expect(
        () => MandateItem(MandateSection.questions, {
          ...q,
          'mandate_id': other,
        }, id),
        throwsA(Problem.contract),
      );
    },
  );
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
