import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  String id(int number) =>
      '0193bc5e-f780-7000-8000-${number.toString().padLeft(12, "0")}';
  ClientMandate appointment(int n, String state, {int lead = 3}) =>
      ClientMandate({
        'id': id(n),
        'version': 2,
        'title': 'Review',
        'state': state,
        'service': 'VALUATION',
        'lead_id': id(lead),
        'currency': 'NGN',
        'source_fee': false,
        'fee_minor': 500,
        'expense_cap_minor': 0,
        'jurisdiction': 'NG',
        'provider_accepted_at': '2026-03-01T10:00:00Z',
      });
  final from = appointment(1, 'COMPLETED'), to = appointment(2, 'ACTIVE');
  RoomDocument file({
    int version = 1,
    int parent = 1,
    String state = 'PROVIDED',
  }) => RoomDocument({
    'id': id(4),
    'mandate_id': id(parent),
    'client_visible': true,
    'confidentiality': 'STANDARD',
    'required': true,
    'category': 'SURVEY',
    'label': 'Survey',
    'state': state,
    'version': version,
    'revision': 1,
    'media_id': id(6),
    'sha256': 'a' * 64,
    'size_bytes': 150,
  }, id(parent));
  test(
    'handover requires separate accepted appointments and explicit eligible items',
    () {
      expect(
        () => HandoverSelection(from, to, [], []),
        throwsA(Problem.invalid),
      );
      expect(
        () => HandoverSelection(from, appointment(1, 'ACTIVE'), [file()], []),
        throwsA(Problem.invalid),
      );
      expect(
        () => HandoverSelection(from, appointment(2, 'PENDING'), [file()], []),
        throwsA(Problem.invalid),
      );
      expect(
        () => HandoverSelection(from, to, [file(parent: 5)], []),
        throwsA(Problem.invalid),
      );
      expect(
        () => HandoverSelection(from, to, [file(), file()], []),
        throwsA(Problem.invalid),
      );
      expect(
        () => HandoverSelection(from, to, [file(state: 'QUARANTINED')], []),
        throwsA(Problem.invalid),
      );
    },
  );
  test('handover changes require another review', () {
    final selection = HandoverSelection(from, to, [file()], []);
    selection.check(from, to, [file()]);
    expect(
      () => selection.check(from, to, [file(version: 2)]),
      throwsA(Problem.conflict),
    );
    expect(() => selection.check(from, to, []), throwsA(Problem.conflict));
    expect(
      () => selection.check(from, appointment(2, 'ACTIVE', lead: 7), [file()]),
      throwsA(Problem.conflict),
    );
  });
}
