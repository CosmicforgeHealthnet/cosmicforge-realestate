import 'package:cosmicforge_property_operations/src/account_settings.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

class _Preferences extends SessionController {
  _Preferences(super.api);
  int reads = 0;
  bool mismatch = false;
  @override
  Future<T?> canonicalRequest<T>(Future<T> Function(Session) action) async {
    reads++;
    return (reads == 1
            ? <String, dynamic>{'display_name': 'Owner'}
            : <String, dynamic>{
                'preferences': [
                  for (final cat in ['ACCOUNT', 'ACTIVITY', 'TRANSACTIONAL'])
                    for (final ch in ['PUSH', 'EMAIL', 'SMS'])
                      <String, dynamic>{
                        'category': cat,
                        'channel': ch,
                        'enabled': true,
                      },
                ],
                'quiet_hours': reads == 3 && !mismatch
                    ? <String, dynamic>{
                        'start': '22:00',
                        'end': '07:00',
                        'timezone': 'Africa/Lagos',
                      }
                    : null,
                'always_on_categories': ['SECURITY'],
              })
        as T;
  }
}

void main() {
  for (final mismatch in [false, true]) {
    testWidgets(
      mismatch
          ? 'A different server window is not shown as saved'
          : 'Enable, validate and clear quiet hours',
      (tester) async {
        tester.view.devicePixelRatio = 1;
        tester.view.physicalSize = const Size(440, 1200);
        addTearDown(tester.view.resetDevicePixelRatio);
        addTearDown(tester.view.resetPhysicalSize);
        final gateway = Gateway('http://127.0.0.1:38091');
        final session = _Preferences(gateway)..mismatch = mismatch;
        addTearDown(session.dispose);
        addTearDown(gateway.close);
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: SingleChildScrollView(
                child: MobileAccountSettings(
                  controller: session,
                  gateway: gateway,
                ),
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();
        Future<void> tap(String text) async {
          final widget = find.text(text);
          if (widget.evaluate().isEmpty) {
            await tester.scrollUntilVisible(
              widget,
              140,
              scrollable: find
                  .descendant(
                    of: find.byType(ListView),
                    matching: find.byType(Scrollable),
                  )
                  .first,
            );
          }
          await tester.ensureVisible(widget);
          await tester.pumpAndSettle();
          await tester.tap(widget);
          await tester.pumpAndSettle();
        }

        await tap('Notification preferences');
        await tap('Quiet hours');
        expect(find.text('Start · 22:00'), findsOneWidget);
        await tester.enterText(find.byType(TextField), '');
        await tap('Save preferences');
        expect(session.reads, 2);
        expect(find.textContaining('enter a time zone'), findsOneWidget);
        await tester.enterText(find.byType(TextField), 'Africa/Lagos');
        await tap('Save preferences');
        expect(session.reads, 3);
        if (mismatch) {
          expect(find.text('Preferences saved.'), findsNothing);
          expect(find.text(Problem.conflict.message), findsOneWidget);
          return;
        }
        expect(find.text('Preferences saved.'), findsOneWidget);
        await tap('Quiet hours');
        await tap('Save preferences');
        expect(session.reads, 4);
        expect(find.text('Preferences saved.'), findsOneWidget);
        expect(find.text('Start · 22:00'), findsNothing);
      },
    );
  }
}
