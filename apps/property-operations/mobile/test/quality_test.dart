import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  String id(int number) =>
      '0193bc5e-f780-7000-8000-${number.toString().padLeft(12, "0")}';
  Map<String, dynamic> record(
    String state, {
    int version = 1,
    int days = 1,
    String proposal = '',
  }) => {
    'id': id(1),
    'mandate_id': id(2),
    'version': version,
    'state': state,
    'kind': 'SERVICE',
    'statement': 'The response does not resolve the issue.',
    'wanted': 'Clarification',
    'response': '',
    'proposal': proposal,
    'resolution': '',
    'evidence_ids': [],
    'respond_by': DateTime.now()
        .toUtc()
        .add(Duration(days: days))
        .toIso8601String(),
  };
  test(
    'early escalation, unanswered proposals and final decisions are unavailable',
    () {
      expect(ClientComplaint(record('OPEN')).choices, [QualityAction.withdraw]);
      expect(
        ClientComplaint(record('OPEN', days: -1)).choices,
        contains(QualityAction.escalate),
      );
      expect(
        ClientComplaint(record('ANSWERED')).choices,
        isNot(contains(QualityAction.accept)),
      );
      expect(
        ClientComplaint(
          record('ANSWERED', proposal: 'We will correct it.'),
        ).choices,
        contains(QualityAction.accept),
      );
      expect(ClientComplaint(record('DISMISSED')).choices, [
        QualityAction.appeal,
      ]);
      expect(ClientComplaint(record('RESOLVED')).choices, isEmpty);
    },
  );
  test(
    'complaint receipts require the correct mandate, state, case and version',
    () {
      final row = ClientComplaint(record('ANSWERED'));
      final updated = record('ESCALATED', version: 2);
      QualityReceipt accept(Map<String, dynamic> m) =>
          QualityReceipt(m, QualityAction.escalate, id(2), selected: row);
      expect(accept(updated).state, 'ESCALATED');
      for (final patch in [
        {'version': 1},
        {'mandate_id': id(3)},
        {'id': id(3)},
        {'state': 'WITHDRAWN'},
      ]) {
        expect(() => accept({...updated, ...patch}), throwsA(Problem.contract));
      }
    },
  );
  test(
    'review publication is taken from the service and appeal subject is checked',
    () {
      final result = {
        'id': id(5),
        'mandate_id': id(2),
        'revision': 1,
        'state': 'PUBLISHED',
        'show_comment': false,
      };
      expect(
        QualityReceipt(result, QualityAction.review, id(2)).message,
        contains('private'),
      );
      final c = ClientComplaint(record('DISMISSED'));
      final response = {
        'id': id(5),
        'subject_type': 'COMPLAINT',
        'state': 'OPEN',
        'side': 'CLIENT',
        'subject_id': c.id,
      };
      expect(
        QualityReceipt(
          response,
          QualityAction.appeal,
          id(2),
          selected: c,
        ).state,
        'OPEN',
      );
      expect(
        () => QualityReceipt(
          {...response, 'subject_id': id(4)},
          QualityAction.appeal,
          id(2),
          selected: c,
        ),
        throwsA(Problem.contract),
      );
    },
  );
}
