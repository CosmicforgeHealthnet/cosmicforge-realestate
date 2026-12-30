import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';

void main() {
  test('scope options narrow both roles and assignment type', () {
    const options = [
      'inspection.perform',
      'report.submit',
      'viewing.coordinate',
      'finance.view',
    ];
    expect(grantOptions(options, options, 'INSPECTION_ONLY'), [
      'inspection.perform',
      'report.submit',
    ]);
    expect(grantOptions(options, options, 'VIEWING_ONLY'), [
      'viewing.coordinate',
      'report.submit',
    ]);
    expect(
      grantOptions(options, ['finance.view', 'inspection.perform'], 'PRIMARY'),
      ['inspection.perform'],
    );
    expect(
      grantOptions(['report.submit'], ['dispatch.assign'], 'PRIMARY'),
      isEmpty,
    );
  });
  test('emergency and temporary assignments require bounded terms', () {
    final now = DateTime.utc(2027);
    expect(validGrantTerm('PRIMARY', null, now, ''), isTrue);
    expect(validGrantTerm('PRIMARY', now, now, ''), isFalse);
    expect(validGrantTerm('TEMPORARY', null, now, ''), isFalse);
    expect(
      validGrantTerm('TEMPORARY', now.add(const Duration(days: 91)), now, ''),
      isFalse,
    );
    expect(
      validGrantTerm(
        'EMERGENCY',
        now.add(const Duration(hours: 72)),
        now,
        'Flood',
      ),
      isTrue,
    );
    expect(
      validGrantTerm(
        'EMERGENCY',
        now.add(const Duration(hours: 73)),
        now,
        'Flood',
      ),
      isFalse,
    );
    expect(
      validGrantTerm('EMERGENCY', now.add(const Duration(hours: 1)), now, ' '),
      isFalse,
    );
  });
}
