import 'dart:typed_data';
import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/media.dart';
import 'package:property_manager/generated.dart';
import 'package:property_manager/gateway.dart';

void main() {
  test('professional part plans cannot skip bytes or overrun the document', () {
    final input = Uint8List.fromList(List.generate(9, (i) => i));
    expect(professionalPart(input, 4, 2, 4), [4, 5, 6, 7]);
    expect(professionalPart(input, 4, 3, 1), [8]);
    for (final p in [(0, 4), (1, 3), (4, 1), (3, 2), (2, 5)]) {
      expect(
        () => professionalPart(input, 4, p.$1, p.$2),
        throwsA(isA<GatewayError>()),
      );
    }
  });
  test('private evidence must match the signed digest and supported type', () {
    final bytes = Uint8List.fromList([37, 80, 68, 70, 45, 1]);
    final expected = sha256.convert(bytes).toString();
    expect(checkedExtension(bytes, expected), 'pdf');
    bytes.last = 2;
    expect(
      () => checkedExtension(bytes, expected),
      throwsA(isA<GatewayError>()),
    );
    final unknown = Uint8List.fromList([0, 5, 2]);
    expect(
      () => checkedExtension(unknown, sha256.convert(unknown).toString()),
      throwsA(isA<GatewayError>()),
    );
  });
  test('only answered complaints allow accepting a proposal', () {
    final now = DateTime.utc(2027);
    List<String> options(String state, String respondBy) => settlementOptions(
      P188ResultItemsItem({
        'id': 'case',
        'state': state,
        'version': 1,
        'respond_by': respondBy,
      }),
      now,
    );
    expect(options('OPEN', '2027-01-03T00:00:00Z'), ['WITHDRAW']);
    expect(options('OPEN', '2026-12-30T00:00:00Z'), ['WITHDRAW', 'ESCALATE']);
    expect(options('ANSWERED', '2027-01-03T00:00:00Z'), [
      'ACCEPT',
      'WITHDRAW',
      'ESCALATE',
    ]);
    expect(options('DISMISSED', '2027-01-03T00:00:00Z'), isEmpty);
  });
}
