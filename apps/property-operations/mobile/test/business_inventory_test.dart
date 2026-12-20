import 'dart:async';

import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:cosmicforge_property_operations/src/workspaces.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/fake_api.dart';

class _InventoryApi extends FakeApi implements BusinessInventoryApi {
  final readsAt = <int>[];
  Problem? failure;
  Completer<InventoryPage>? delayed;

  @override
  Future<List<PropertySummary>> properties(Session session) async => [
    const PropertySummary(office, 'VERIFIED', 1),
    const PropertySummary(home, 'VERIFIED', 1),
  ];

  @override
  Future<InventoryPage> inventory(
    Session session,
    PropertyDetails property, {
    required int offset,
  }) async {
    readsAt.add(offset);
    if (failure case final error?) {
      failure = null;
      throw error;
    }
    if (delayed case final pending?) return pending.future;
    return InventoryPage(property.id, offset, [
      if (offset == 0) ...[
        const InventoryNode(office, 'North block', 'PROPERTY', 'ACTIVE'),
        const InventoryNode(
          testAccount,
          'Study',
          'ROOM',
          'ACTIVE',
          parentId: office,
          roomTypeId: sessionId,
        ),
        for (var i = 2; i < InventoryPage.size; i++)
          InventoryNode(
            '019a5fb0-0000-7000-8000-0000000001${i.toString().padLeft(2, '0')}',
            'Facility $i',
            'FACILITY',
            'ACTIVE',
          ),
      ],
    ]);
  }
}

void main() {
  late _InventoryApi api;
  late SessionController app;
  Future<void> start() async {
    await app.signIn(Origin.owner, 'test@example.invalid', 'synthetic');
    await app.select(business);
    await app.open(Area.properties);
    await app.readProperty(office);
    await app.readDetails();
    expect(app.supportsInventory, isTrue);
  }

  setUp(() {
    api = _InventoryApi();
    app = SessionController(api, clock: () => api.now);
    addTearDown(app.dispose);
  });

  test(
    'inventory is scoped to the current property, grant and workspace',
    () async {
      await start();
      final old = app.scope!;
      api.failure = Problem.expired;
      await app.readInventory();
      expect(api.rotations, 1);
      expect(api.readsAt, [0, 0]);
      expect(old.inventory!.hasNext, isTrue);
      await app.readProperty(home);
      expect(old.inventory, isNull);
      await app.readDetails();
      await app.readInventory();
      expect(old.inventory!.propertyId, home);
      await app.readDetails();
      expect(old.inventory, isNull);
      await app.readInventory();
      await app.chooseWorkspace();
      expect(old.inventory, isNull);
      await app.select(personal);
      expect(app.supportsInventory, isFalse);
      expect(app.scope!.inventory, isNull);
      await app.readInventory();
      expect(api.readsAt, [0, 0, 0, 0]);
    },
  );

  test('permission loss on a later page discards all property data', () async {
    await start();
    final old = app.scope!;
    await app.readInventory();
    api.failure = Problem.denied;
    await app.readInventory(offset: 50);
    expect(app.problem, Problem.denied);
    expect(old.selected, isNull);
    expect(old.inventory, isNull);
    expect(app.scope, isNull);
  });

  for (final end in ['logout', 'revocation']) {
    test(
      'late inventory page cannot repopulate the scope after $end',
      () async {
        await start();
        await app.readInventory();
        final old = app.scope!;
        api.delayed = Completer<InventoryPage>();
        final read = app.readInventory(offset: 50);
        expect(api.readsAt, [0, 50]);
        if (end == 'logout') {
          await app.logout();
        } else {
          app.revoke();
        }
        await start();
        api.delayed!.complete(InventoryPage(office, 50, const []));
        await read;
        expect(old.inventory, isNull);
        expect(app.scope, isNot(same(old)));
        expect(app.scope!.inventory, isNull);
        expect(app.problem, isNull);
      },
    );
  }

  testWidgets(
    'inventory controls show only relationships visible on this page',
    (tester) async {
      await start();
      tester.view.physicalSize = const Size(680, 1600);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: ListenableBuilder(
              listenable: app,
              builder: (_, _) => PropertyPanel(session: app),
            ),
          ),
        ),
      );
      Future<void> tap(String label) async {
        await tester.tap(find.text(label));
        await tester.pumpAndSettle();
      }

      await tap('View inventory');
      expect(find.text('Page 1'), findsOneWidget);
      expect(find.textContaining('In North block'), findsOneWidget);
      expect(find.textContaining(sessionId), findsNothing);
      expect(find.textContaining('Room type'), findsNothing);
      await tap('Next page');
      expect(find.text('No inventory on this page.'), findsOneWidget);
      expect(find.text('Study'), findsNothing);
      await tap('Previous page');
      expect(find.text('Study'), findsOneWidget);
      expect(api.readsAt, [0, 50, 0]);
    },
  );
}
