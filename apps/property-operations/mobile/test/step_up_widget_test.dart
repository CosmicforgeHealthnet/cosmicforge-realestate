import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/security_proof.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

class _Tickets extends SessionController {
  _Tickets(super.api);
  int issued = 0;
  bool expired = false;
  @override
  Future<T?> canonicalRequest<T>(Future<T> Function(Session) action) async {
    issued++;
    if (issued == 1) return null;
    return (
          id: 'ticket-$issued',
          hint: 'masked',
          expiry: DateTime.now().add(Duration(minutes: expired ? -1 : 5)),
        )
        as T;
  }
}

void main() {
  testWidgets(
    'Switching, pausing and resending discard old codes. Only explicit confirmation submits.',
    (tester) async {
      final api = Gateway('http://127.0.0.1:38091');
      final session = _Tickets(api);
      addTearDown(session.dispose);
      addTearDown(api.close);
      final calls = <(String, String, String?)>[];
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SecurityProof(
              session: session,
              api: api,
              busy: false,
              confirm: (method, code, id) async {
                calls.add((method, code, id));
              },
            ),
          ),
        ),
      );
      Future<void> tap(String text) async {
        await tester.tap(find.text(text).last);
        await tester.pumpAndSettle();
      }

      final field = find.byType(TextField);
      String value() => tester.widget<TextField>(field).controller!.text;
      await tester.enterText(field, '123456');
      await tap('Authenticator app');
      await tap('Verified phone');
      expect(field, findsNothing);
      await tap('Send security code');
      expect(find.textContaining('Delivery unavailable'), findsOneWidget);
      await tap('Send security code');
      expect(value(), isEmpty);
      await tester.enterText(field, '123456');
      await tap('Send another security code');
      expect(value(), isEmpty);
      await tester.enterText(field, '123456');
      for (final state in [
        AppLifecycleState.inactive,
        AppLifecycleState.hidden,
        AppLifecycleState.paused,
        AppLifecycleState.hidden,
        AppLifecycleState.inactive,
        AppLifecycleState.resumed,
      ]) {
        tester.binding.handleAppLifecycleStateChanged(state);
      }
      await tester.pumpAndSettle();
      expect(value(), isEmpty);
      await tester.enterText(field, '222');
      await tap('Confirm security code');
      expect(find.textContaining('complete security code'), findsOneWidget);
      await tester.enterText(field, '222222');
      expect(calls, isEmpty);
      await tap('Confirm security code');
      expect(calls, [('SMS', '222222', 'ticket-3')]);
      expect(value(), isEmpty);
      await tap('Verified phone');
      await tap('Verified email');
      expect(field, findsNothing);
      session.expired = true;
      await tap('Send security code');
      await tester.enterText(field, '333333');
      await tap('Confirm security code');
      expect(find.textContaining('Code expired'), findsOneWidget);
      expect(field, findsNothing);
      await tap('Verified email');
      await tap('Recovery code');
      await tester.enterText(field, 'fixture');
      await tap('Confirm security code');
      expect(calls, [
        ('SMS', '222222', 'ticket-3'),
        ('RECOVERY_CODE', 'fixture', null),
      ]);
    },
  );
}
