import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/inspection_location.dart';

void main() {
  testWidgets(
    'one-time permission needs confirmation and can be withdrawn before submission',
    (tester) async {
      final starts = <Map<String, dynamic>>[];
      final keys = <String>[];
      var reads = 0;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: InspectionConsent(
              busy: false,
              locate: () async {
                reads++;
                if (reads == 3) throw StateError('not authorised');
                return (
                  lat: 6.45,
                  lon: 3.39,
                  accuracy: 12.0,
                  at: DateTime.now().subtract(
                    Duration(minutes: reads == 4 ? 5 : 0),
                  ),
                );
              },
              start: (key, body) {
                keys.add(key);
                starts.add(body.data);
              },
            ),
          ),
        ),
      );
      Future<void> click(String text) async {
        await tester.tap(find.text(text));
        await tester.pumpAndSettle();
      }

      expect(reads, 0);
      await click('Use my location once');
      expect(starts, isEmpty);
      await click('Remove location');
      await click('Open checklist without location');
      expect(starts.single, {'location_consented': false});
      await click('Use my location once');
      await click('Open checklist with location');
      await click('Open checklist with location');
      expect(starts.last, {
        'location_consented': true,
        'latitude': 6.45,
        'longitude': 3.39,
      });
      expect(keys.last, keys[1]);
      expect(keys.last, isNot(keys.first));
      await click('Remove location');
      await click('Use my location once');
      expect(find.textContaining('Location unavailable'), findsOneWidget);
      await click('Use my location once');
      await click('Open checklist with location');
      expect(find.textContaining('Location expired'), findsOneWidget);
      expect(starts, hasLength(3));
    },
  );
}
