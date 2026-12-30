import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/owner_operations.dart';

class _Session extends Fake implements SessionController {
  _Session(this.data);
  final List<Object> data;
  int count = 0;
  @override
  Workspace? get current => null;
  @override
  Future<void> waitUntilIdle() async {}
  @override
  Future<T?> workspaceRequest<T>(Future<T> Function(Session) action) async {
    final index = count++;
    await Future<void>.delayed(const Duration(milliseconds: 35));
    return data[index] as T;
  }
}

void main() {
  const listing = {
    'id': '0193bc5e-f780-7000-8000-000000000001',
    'property_id': '0193bc5e-f780-7000-8000-000000000002',
    'status': 'DRAFT',
    'title': 'Garden flat',
    'transaction_type': 'RENT_LONG_TERM',
    'version': 2,
    'allowed_next_statuses': ['ARCHIVED'],
  };
  testWidgets(
    'opening a listing fetches its price once and keeps draft fields mounted during a slow response',
    (tester) async {
      final item = OwnerListing(listing, detail: true);
      final fake = _Session([
        (rows: <OperationRecord>[item], next: null as String?),
        item,
        ListingPrice({
          'listing_id': item.id,
          'version': 0,
          'active': null,
        }, item.id),
        MarketWindow({
          'status': 'AVAILABLE',
          'version': 2,
          'allowed_next_statuses': ['SOLD', 'OFF_MARKET', 'OCCUPIED'],
        }, item.type),
      ]);
      final gateway = Gateway('http://127.0.0.1:38091');
      addTearDown(gateway.close);
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: OwnerOperations(
              tool: OwnerTool.listings,
              api: gateway,
              session: fake,
              picking: (_) {},
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('Garden flat'));
      await tester.pump();
      for (var i = 0; i < 15; i++) {
        await tester.pump(const Duration(milliseconds: 16));
      }
      expect(fake.count, 3);
      expect(find.text('Save details'), findsOneWidget);
      final market = find.text('Availability, cost and history');
      await tester.ensureVisible(market);
      await tester.pumpAndSettle();
      await tester.tap(market);
      await tester.pumpAndSettle();
      expect(find.text('Save availability'), findsOneWidget);
      expect(fake.count, 4);
      final costs = find.text('Customer cost');
      await tester.ensureVisible(costs);
      await tester.pumpAndSettle();
      await tester.tap(costs);
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField).last, '601');
      final calculate = find.text('Calculate customer cost');
      await tester.ensureVisible(calculate);
      await tester.pumpAndSettle();
      await tester.tap(calculate);
      await tester.pumpAndSettle();
      expect(find.text('Enter a term from 1 to 600 months.'), findsOneWidget);
      expect(fake.count, 4);
      expect(tester.takeException(), isNull);
    },
  );
}
