import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  for (final selection in ['member:ada', 'unassigned']) {
    testWidgets('Workload pages keep the open filter for $selection', (
      tester,
    ) async {
      final queries = <Json>[];
      final sdk = ManagerClient((ref, {body, query, path, key}) async {
        expect(ref, 'P074');
        queries.add(query!);
        return {'items': [], 'has_more': queries.length == 1};
      });
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(body: TaskPages(sdk, 'firm', selection, (_) {})),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Next page'));
      await tester.pumpAndSettle();
      expect(queries, [
        for (final offset in [0, 30])
          {
            'firm_id': 'firm',
            'offset': offset,
            'limit': 30,
            'open': 'only',
            if (selection == 'member:ada')
              'assignee_id': 'ada'
            else
              'assigned': 'unassigned',
          },
      ]);
    });
  }
  testWidgets(
    'chart totals and drill-down keep the day, activity and firm through page two',
    (tester) async {
      final points = List.generate(
        60,
        (i) => P056ResultActivityItem({
          'day': DateTime.utc(
            2026,
            1,
            i + 1,
          ).toIso8601String().substring(0, 10),
          'created': 1,
          'completed': i == 59 ? 5 : 2,
        }),
      );
      var selection = '';
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: SizedBox(
                width: 320,
                child: ActivityChart(points, (v) => selection = v),
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('31'), findsOneWidget);
      expect(find.text('+3 vs prior 14 days'), findsOneWidget);
      await tester.ensureVisible(find.text('Completed · 5'));
      await tester.tap(find.text('Completed · 5'));
      expect(selection, 'COMPLETED@2026-03-01');
      final queries = <Json>[];
      final sdk = ManagerClient((ref, {body, query, path, key}) async {
        expect(ref, 'P074');
        queries.add(query!);
        return {'items': [], 'has_more': queries.length == 1};
      });
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(body: TaskPages(sdk, 'firm', selection, (_) {})),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Next page'));
      await tester.pumpAndSettle();
      expect(queries, [
        for (final offset in [0, 30])
          {
            'firm_id': 'firm',
            'offset': offset,
            'limit': 30,
            'activity': 'COMPLETED',
            'activity_day': '2026-03-01',
          },
      ]);
    },
  );

  test('assignment requires a different active colleague in term', () {
    final now = DateTime.utc(2027);
    final person = <String, dynamic>{
      'account_id': 'staff',
      'state': 'ACTIVE',
      'effective_from': '2026-01-01T00:00:00Z',
    };
    expect(canAssignNow(P095ResultItemsItem(person), null, now), isTrue);
    expect(canAssignNow(P095ResultItemsItem(person), 'staff', now), isFalse);
    for (final changes in [
      {'effective_from': '2028-01-01T00:00:00Z'},
      {'effective_to': '2027-01-01T00:00:00Z'},
      {'state': 'REVOKED'},
    ]) {
      expect(
        canAssignNow(P095ResultItemsItem({...person, ...changes}), null, now),
        isFalse,
      );
    }
  });
  testWidgets('overdue filter and firm are applied before paging', (
    tester,
  ) async {
    final queries = <Json>[];
    final sdk = ManagerClient((ref, {body, query, path, key}) async {
      expect(ref, 'P074');
      queries.add(query!);
      return {'items': [], 'has_more': queries.length == 1};
    });
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(body: TaskPages(sdk, 'firm', 'overdue', (_) {})),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Next page'));
    await tester.pumpAndSettle();
    expect(queries, [
      for (final offset in [0, 30])
        {'firm_id': 'firm', 'offset': offset, 'limit': 30, 'overdue': 'only'},
    ]);
  });
  testWidgets('assignee cannot review their own submission', (tester) async {
    final task = P076Result({
      'assignee_id': 'actor',
      'created_by': 'lead',
      'state': 'EVIDENCE_SUBMITTED',
      'id': 'task',
      'version': 2,
    });
    final sdk = ManagerClient((ref, {body, query, path, key}) async => {});
    Future<void> check(String actor) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(body: FieldActions(sdk, task, actor, null, () {})),
        ),
      );
      await tester.pumpAndSettle();
    }

    await check('actor');
    expect(find.text('Start review'), findsNothing);
    expect(find.text('Cancel task'), findsNothing);
    await check('lead');
    expect(find.text('Start review'), findsOneWidget);
  });
}
