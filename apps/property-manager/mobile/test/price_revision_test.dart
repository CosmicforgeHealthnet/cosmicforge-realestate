import 'dart:async';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  testWidgets('Only a matching price preview can create a new version', (
    tester,
  ) async {
    final amounts = <int>[];
    final delayed = Completer<Map<String, dynamic>>();
    final preview = {'valid': true, 'problems': [], 'points': []};
    final sdk = ManagerClient((ref, {body, query, path, key}) async {
      amounts.add(body!['rule']['unit_amount_minor'] as int);
      if (ref == 'P174') return amounts.length == 1 ? delayed.future : preview;
      expect(ref, 'P177');
      return {'id': 'new'};
    });
    final book = P171ResultItemsItem({'id': 'book', 'currency': 'NGN'});
    var saves = 0;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SingleChildScrollView(
            child: RateEditor(sdk, 'package', () => saves++, book: book),
          ),
        ),
      ),
    );
    Future<void> tap(String label) async {
      final item = find.text(label);
      await tester.ensureVisible(item);
      await tester.tap(item);
      await tester.pumpAndSettle();
    }

    Future<void> confirm(String label) async {
      await tap(label);
      await tap('Confirm');
    }

    Future<void> edit(String text) async {
      await tester.enterText(find.byKey(const ValueKey('fee')), text);
      await tester.pumpAndSettle();
    }

    const save = 'Save new price version';
    await tap('Revise price');
    await edit('50000');
    await confirm('Preview revision');
    await edit('51000');
    delayed.complete(preview);
    await tester.pumpAndSettle();
    expect(find.text(save), findsNothing);
    await confirm('Preview revision');
    expect(find.text(save), findsOneWidget);
    await edit('52000');
    expect(find.text(save), findsNothing);
    await confirm('Preview revision');
    await confirm(save);
    expect(amounts, [5000000, 5100000, 5200000, 5200000]);
    expect(saves, 1);
  });
}
