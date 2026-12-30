import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  testWidgets(
    'pending history stays in the firm and checks only the original receipt',
    (tester) async {
      final original = {
        'id': 'one',
        'actor_account_id': 'user',
        'firm_id': 'a',
        'mandate_id': 'm',
        'mandate_source': 'OWNER',
        'command_key': 'cmd',
        'property_id': 'prop',
        'state': 'SENT',
        'action': 'MAINTENANCE_CREATE',
        'created_at': '2027-01-01T10:00:00Z',
      };
      int checks = 0;
      final sdk = ManagerClient((ref, {body, query, path, key}) async {
        expect(body, isNull);
        expect(key, isNull);
        if (ref == 'P060') {
          expect(path!['command_id'], 'one');
          checks++;
          return {...original, 'state': 'COMMITTED', 'details_withheld': true};
        }
        expect(ref, 'P058');
        expect(query!['outcome'], 'UNCERTAIN');
        expect(query['view'], 'SUMMARY');
        expect(query['firm_id'], 'a');
        if (query['offset'] == 0) {
          return {
            'items': [
              {...original, 'firm_id': 'other'},
            ],
            'has_more': true,
          };
        }
        expect(query['offset'], 25);
        return {
          'items': [original],
          'has_more': false,
        };
      });
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: ListView(children: [ReceiptHistory(sdk, 'user', 'a', true)]),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.byType(ExpansionTile), findsNothing);
      await tester.tap(find.text('Older actions'));
      await tester.pumpAndSettle();
      await tester.tap(find.byType(ExpansionTile));
      await tester.pumpAndSettle();
      await tester.ensureVisible(find.text('Check original request'));
      await tester.tap(find.text('Check original request'));
      await tester.pumpAndSettle();
      expect(checks, 1);
      expect(find.textContaining('Only the outcome'), findsOneWidget);
      expect(find.text(commandPending), findsNothing);
    },
  );
}
