import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  testWidgets(
    'Totals remain labelled, tappable and in scope at larger text scales',
    (tester) async {
      const data = P056Result({
        'mandates': {'total': 1000},
        'tasks': {'overdue': 39},
        'approvals': {'pending': 3},
        'reconciliation': {'open': 1},
      });
      final events = <(int, String)>[];
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetDevicePixelRatio);
      addTearDown(tester.view.resetPhysicalSize);
      for (final (width, scale, dark) in [
        (320.0, 1.0, false),
        (320.0, 2.0, true),
        (414.0, 1.25, false),
        (820.0, 1.0, true),
      ]) {
        tester.view.physicalSize = Size(width, 1000);
        await tester.pumpWidget(
          MaterialApp(
            theme: theme(dark),
            home: Scaffold(
              body: MediaQuery(
                data: MediaQueryData(textScaler: TextScaler.linear(scale)),
                child: Padding(
                  padding: const EdgeInsets.all(18),
                  child: ManagerTotals(data, (t, f) => events.add((t, f))),
                ),
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull);
        expect(find.bySemanticsLabel('Mandates, 1000'), findsOneWidget);
        events.clear();
        for (final label in [
          'Mandates',
          'Overdue',
          'Approvals',
          'Sync issues',
        ]) {
          final tile = find.widgetWithText(InkWell, label);
          expect(tester.getSize(tile).height, greaterThanOrEqualTo(48));
          await tester.tap(tile);
          await tester.pumpAndSettle();
        }
        expect(events, [
          (1, ''),
          (2, 'overdue'),
          (3, 'approvals'),
          (3, 'sync'),
        ]);
      }
    },
  );
}
