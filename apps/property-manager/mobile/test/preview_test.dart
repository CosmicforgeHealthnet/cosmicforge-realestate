import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import '../preview/main.dart';

void main() {
  testWidgets(
    'Every preview module renders on a phone and tablet without overflow',
    (tester) async {
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetDevicePixelRatio);
      addTearDown(tester.view.resetPhysicalSize);
      for (final width in [320.0, 390.0, 820.0]) {
        tester.view.physicalSize = Size(width, 860);
        await tester.pumpWidget(Preview(key: ValueKey(width)));
        await tester.pumpAndSettle();
        expect(find.text('Today, Ada'), findsOneWidget);
        expect(find.textContaining(' · Lagos'), findsWidgets);
        Future<void> tap(Finder loc) async {
          await tester.ensureVisible(loc.first);
          await tester.pumpAndSettle();
          await tester.tap(loc.first);
          await tester.pumpAndSettle();
        }

        await tap(find.byTooltip('Switch workspace'));
        await tap(find.text("Company lead"));
        for (final name in [
          'Portfolio',
          'Work',
          'Inbox',
          'Appointments',
          'Listings & tenancy',
          'Maintenance',
          'Professionals',
          'Guest operations',
          'Keys & handover',
          'Finance',
          'Reports',
          'Team',
          'Practice',
          'Account',
        ]) {
          await tap(find.text('More'));
          final panel = find.descendant(
            of: find.byType(BottomSheet),
            matching: find.text(name),
          );
          if (panel.evaluate().isEmpty) {
            await tester.scrollUntilVisible(
              panel,
              180,
              scrollable: find
                  .descendant(
                    of: find.byType(BottomSheet),
                    matching: find.byType(Scrollable),
                  )
                  .first,
            );
          }
          await tap(panel);
          expect(find.text(name), findsWidgets, reason: name);
          expect(tester.takeException(), isNull, reason: '$name at $width');
        }
      }
    },
  );
  testWidgets('Manage a sample property, create a visit and change role', (
    tester,
  ) async {
    await tester.pumpWidget(const Preview());
    await tester.pumpAndSettle();
    Future<void> tap(String text) async {
      if (find.text(text).evaluate().isEmpty &&
          find.byType(BottomSheet).evaluate().isNotEmpty) {
        await tester.scrollUntilVisible(
          find.text(text),
          160,
          scrollable: find
              .descendant(
                of: find.byType(BottomSheet),
                matching: find.byType(Scrollable),
              )
              .first,
        );
      }
      final f = find.text(text).first;
      await tester.ensureVisible(f);
      await tester.pumpAndSettle();
      await tester.tap(f);
      await tester.pumpAndSettle();
    }

    await tap('Portfolio');
    await tap('Palm Court');
    expect(find.text('Management authority'), findsOneWidget);
    await tap('Work');
    await tap('Create task');
    await tester.tap(find.byTooltip('Close'));
    await tester.pumpAndSettle();
    await tap('Keep editing');
    final fields = find.byType(DropdownButtonFormField<String>);
    final last = fields.evaluate().length - 1;
    expect(last, greaterThan(0));
    expect(
      tester.getTopLeft(fields.at(last)).dy -
          tester.getBottomLeft(fields.at(last - 1)).dy,
      greaterThanOrEqualTo(12),
    );
    await tester.enterText(
      find
          .descendant(
            of: find.byType(BottomSheet),
            matching: find.byType(TextField),
          )
          .first,
      'Inspect balcony',
    );
    await tap('Review details');
    await tester.scrollUntilVisible(
      find
          .descendant(
            of: find.byType(BottomSheet),
            matching: find.text('Create task'),
          )
          .last,
      120,
      scrollable: find
          .descendant(
            of: find.byType(BottomSheet),
            matching: find.byType(Scrollable),
          )
          .first,
    );
    await tester.pumpAndSettle();
    await tester.tap(
      find
          .descendant(
            of: find.byType(BottomSheet),
            matching: find.text('Create task'),
          )
          .last,
    );
    await tester.pumpAndSettle();
    expect(find.text('Inspect balcony'), findsWidgets);
    await tap('Start inspection');
    await tap('Review details');
    await tester.scrollUntilVisible(
      find
          .descendant(
            of: find.byType(BottomSheet),
            matching: find.text('Start inspection'),
          )
          .last,
      120,
      scrollable: find
          .descendant(
            of: find.byType(BottomSheet),
            matching: find.byType(Scrollable),
          )
          .first,
    );
    await tester.pumpAndSettle();
    await tester.tap(
      find
          .descendant(
            of: find.byType(BottomSheet),
            matching: find.text('Start inspection'),
          )
          .last,
    );
    await tester.pumpAndSettle();
    expect(find.text('In progress'), findsWidgets);
    await tester.tap(find.byTooltip('Close'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Switch workspace'));
    await tester.pumpAndSettle();
    await tap('Field officer');
    expect(find.text('Today, Tomi'), findsOneWidget);
    await tap('More');
    expect(find.text('Finance'), findsNothing);
  });
}
