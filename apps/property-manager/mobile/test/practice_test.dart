import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/gateway.dart';

void main() {
  test('price entry converts exact whole and fractional currency units', () {
    expect(inputMinor('50000.01', 'NGN'), 5000001);
    expect(inputMinor('50000', 'JPY'), 50000);
    expect(inputMinor('0.009', 'KWD'), 9);
    expect(inputMinor('90071992547409.93', 'USD'), 9007199254740993);
  });
  test(
    'price entry never rounds an excess digit or accepts exponent notation',
    () {
      for (final input in [
        '0',
        '5.555',
        '1e2',
        '-1',
        '1,000',
        '99.',
        '999999999999999999999999999',
      ]) {
        expect(() => inputMinor(input, 'NGN'), throwsA(isA<GatewayError>()));
      }
      expect(() => inputMinor('1.01', 'JPY'), throwsA(isA<GatewayError>()));
    },
  );
}
