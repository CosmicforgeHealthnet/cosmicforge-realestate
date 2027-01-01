import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  testWidgets(
    'owner and business offers keep pages and authority checks separate',
    (tester) async {
      final reads = <String>[];
      final client = ManagerClient((ref, {body, query, path, key}) async {
        reads.add(ref);
        if (ref == 'P149' || ref == 'P129') {
          final next = query?['cursor'];
          expect(query?['limit'], 20);
          if (next != null) expect(next, ref);
          return {
            'items': [
              {
                'id': ref,
                'role_type': 'FULL_MANAGEMENT',
                'title': 'Business offer',
                'state': 'ACTIVE',
                'owner_status': 'ACTIVE',
                'property_id': 'Property ${next == null ? "A" : "B"}',
              },
            ],
            'next_cursor': next == null ? ref : null,
          };
        }
        if (ref == 'P130') {
          expect(path?['id'], 'P129');
          return {
            'mandate': {
              'id': 'P129',
              'title': 'Business offer',
              'state': 'ACTIVE',
              'business_state': 'ACTIVE',
              'property_id': 'Property B',
              'capabilities': ['maintenance:write'],
            },
            'actions': [],
          };
        }
        if (ref == 'P132') {
          expect(query?['capability'], 'maintenance:write');
          return {
            'mandate_id': 'different',
            'capability': 'maintenance:write',
            'allowed': true,
          };
        }
        throw StateError('Unexpected operation $ref');
      });
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(child: SourceOffers(client, () {})),
          ),
        ),
      );
      Future<void> tap(String name) async {
        await tester.ensureVisible(find.text(name));
        await tester.pumpAndSettle();
        await tester.tap(find.text(name));
        await tester.pumpAndSettle();
      }

      await tap('Offers and terms');
      await tap('Owner mandates');
      expect(find.text('Active · Property A'), findsOneWidget);
      await tap('Older mandates');
      expect(find.text('Active · Property B'), findsOneWidget);
      await tap('Business mandates');
      expect(find.text('Active · Property A'), findsOneWidget);
      await tap('Older mandates');
      await tap('Business offer');
      await tap('Check live permission');
      expect(find.textContaining('No permission'), findsOneWidget);
      expect(find.textContaining('Allowed now'), findsNothing);
      expect(reads, ['P149', 'P149', 'P129', 'P129', 'P130', 'P132']);
    },
  );
}
