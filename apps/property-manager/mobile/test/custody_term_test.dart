import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  test(
    'both mandate sources omit self, inactive, expired and future custodians',
    () {
      final now = DateTime.utc(2027, 1, 1);
      bool visible({
        String id = 'field',
        String state = 'ACTIVE',
        int start = 0,
        int? end,
      }) => currentCustodianCandidate(
        P095ResultItemsItem({
          'account_id': id,
          'state': state,
          'effective_from': now.add(Duration(seconds: start)).toIso8601String(),
          'effective_to': end == null
              ? null
              : now.add(Duration(seconds: end)).toIso8601String(),
        }),
        'current',
        now,
      );
      expect(visible(), isTrue);
      expect(visible(id: 'current'), isFalse);
      expect(visible(state: 'REVOKED'), isFalse);
      expect(visible(start: 1), isFalse);
      expect(visible(start: -2, end: 0), isFalse);
      expect(visible(start: -2, end: 1), isTrue);
    },
  );
}
