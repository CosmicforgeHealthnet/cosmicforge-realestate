import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  testWidgets(
    'Conversations stay on the selected assignment through paging and detail',
    (tester) async {
      const scope = {
        'mandate_id': 'one',
        'mandate_source': 'OWNER',
        'property_id': 'here',
      };
      const topic = {
        ...scope,
        'id': 'entry',
        'title': 'Roof repairs',
        'state': 'PENDING_EXTERNAL',
      };
      final cursors = <String?>[];
      final sdk = ManagerClient((ref, {body, query, path, key}) async {
        if (ref == 'P048') {
          expect(path!['context_id'], 'entry');
          return topic;
        }
        expect(ref, 'P046');
        expect(query!['limit'], 20);
        expect(query['mandate_id'], 'one');
        expect(query['mandate_source'], 'OWNER');
        cursors.add(query['cursor'] as String?);
        return {
          'items': [
            if (cursors.last == null)
              {...topic, 'title': 'Gate inspection'}
            else
              topic,
            {...topic, 'property_id': 'another', 'title': 'Private meeting'},
          ],
          'next_cursor': cursors.last == null ? 'older' : null,
        };
      });
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: ListView(
              children: [
                ConversationPanel(sdk, P167ResultItemsItem(scope), () {}),
              ],
            ),
          ),
        ),
      );
      Future<void> tap(String label) async {
        await tester.ensureVisible(find.text(label));
        await tester.tap(find.text(label));
        await tester.pumpAndSettle();
      }

      await tap('CF Meet conversations');
      expect(find.text('Gate inspection'), findsOneWidget);
      expect(find.text('Private meeting'), findsNothing);
      await tap('Older conversations');
      await tap('Roof repairs');
      expect(find.text('Join'), findsNothing);
      await tap('Back to conversations');
      await tap('Newer conversations');
      expect(find.text('Gate inspection'), findsOneWidget);
      expect(cursors, [null, 'older', 'older', null]);
    },
  );
}
