import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  testWidgets(
    'personal settings read the latest profile after verification and refuse another user',
    (tester) async {
      const initial = P142Result({
        'id': 'account',
        'version': 1,
        'display_name': 'Old name',
        'locale': 'en-NG',
        'timezone': 'Africa/Lagos',
      });
      final updated = {
        ...initial.data,
        'version': 4,
        'display_name': 'Updated name',
        'timezone': 'Europe/Rome',
      };
      final calls = <String>[];
      P142Result? saved;
      final client = ManagerClient((ref, {body, query, path, key}) async {
        calls.add(ref);
        if (ref == 'P142') return updated;
        expect(ref, 'P143');
        expect(body, {
          'display_name': 'Nora Ade',
          'version': 4,
          'locale': 'en-NG',
          'timezone': 'Europe/Rome',
        });
        expect(key, isNotEmpty);
        return {...updated, ...body!, 'version': 5};
      });
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: PersonalSettings(client, initial, (v) => saved = v),
            ),
          ),
        ),
      );
      expect(calls, isEmpty);
      Future<void> toggle() async {
        await tester.tap(find.text('Personal settings'));
        await tester.pumpAndSettle();
      }

      await toggle();
      expect(find.text('Updated name'), findsOneWidget);
      await tester.enterText(find.byType(TextFormField).first, 'Nora Ade');
      await tester.tap(find.text('Save settings'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Confirm'));
      await tester.pumpAndSettle();
      expect(saved?.version, 5);
      expect(saved?.display_name, 'Nora Ade');
      await toggle();
      updated['id'] = 'other';
      await toggle();
      expect(find.text('Save settings'), findsNothing);
      expect(find.text('Updated name'), findsNothing);
      expect(find.text('Sign in again to check your account.'), findsOneWidget);
      expect(calls, ['P142', 'P143', 'P142']);
    },
  );
  for (final field in ['id', 'display_name', 'version', 'timezone', 'locale']) {
    testWidgets('reject inconsistent personal settings receipt for $field', (
      tester,
    ) async {
      const me = P142Result({
        'id': 'original',
        'display_name': 'Nora',
        'version': 4,
        'timezone': 'Africa/Lagos',
        'locale': 'en-NG',
      });
      var accepted = false;
      final client = ManagerClient((ref, {body, query, path, key}) async {
        if (ref == 'P142') return me.data;
        expect(ref, 'P143');
        return {
          ...me.data,
          'version': 5,
          field: field == 'version' ? 4 : 'other',
        };
      });
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: PersonalSettings(client, me, (_) => accepted = true),
            ),
          ),
        ),
      );
      await tester.tap(find.text('Personal settings'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Save settings'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Confirm'));
      await tester.pumpAndSettle();
      expect(accepted, isFalse);
      expect(
        find.text(
          field == 'id'
              ? 'Access is unavailable in this workspace.'
              : 'This record changed. Refresh and review it again.',
        ),
        findsOneWidget,
      );
    });
  }
}
