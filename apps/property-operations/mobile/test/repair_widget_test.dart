import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/owner_operations.dart';
import 'package:cosmicforge_property_operations/src/ownesto_theme.dart';

const id = '0193bc5e-f780-7000-8000-000000000001';

class _WorkSession extends Fake implements SessionController {
  _WorkSession(String rail)
    : ticket = MaintenanceTicket({
        'id': id,
        'property_id': '0193bc5e-f780-7000-8000-000000000002',
        'title': 'Water pump',
        'description': 'Leak near valve',
        'category': 'PLUMBING',
        'priority': 'HIGH',
        'currency': 'NGN',
        'status': 'COMPLETION_REVIEW',
        'responsibility': 'OWNER',
        'version': 6,
        'created_at': '2026-03-04T10:00:00Z',
        'job': {
          'id': id,
          'amount_minor': 1500000,
          'paid_minor': 0,
          'status': 'COMPLETION_SUBMITTED',
          'currency': 'NGN',
          'payment_collection': rail,
        },
      });
  final MaintenanceTicket ticket;
  int reads = 0;
  @override
  Workspace? get current => null;
  @override
  Future<void> waitUntilIdle() async {}
  @override
  Future<T?> workspaceRequest<T>(Future<T> Function(Session) action) async {
    reads++;
    if (reads == 1) {
      return (rows: <OperationRecord>[ticket], next: null as String?) as T;
    }
    return ticket as T;
  }
}

void main() {
  for (final rail in ['PLATFORM', 'OFF_PLATFORM']) {
    testWidgets(
      'Work review only offers acceptance for off-platform jobs · $rail',
      (tester) async {
        tester.view.devicePixelRatio = 1;
        tester.view.physicalSize = const Size(390, 844);
        addTearDown(tester.view.resetDevicePixelRatio);
        addTearDown(tester.view.resetPhysicalSize);
        final api = Gateway('http://127.0.0.1:38091');
        addTearDown(api.close);
        final session = _WorkSession(rail);
        await tester.pumpWidget(
          MaterialApp(
            theme: ownestoTheme(
              rail == 'PLATFORM' ? Brightness.dark : Brightness.light,
            ),
            home: Scaffold(
              body: OwnerOperations(
                tool: OwnerTool.maintenance,
                api: api,
                session: session,
                picking: (_) {},
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();
        await tester.tap(find.text('Water pump'));
        await tester.pumpAndSettle();
        await tester.ensureVisible(find.text('Review work'));
        await tester.tap(find.text('Review work'));
        await tester.pumpAndSettle();
        expect(find.text('Document payment'), findsNothing);
        final picker = find.byType(DropdownButtonFormField<String>);
        await tester.ensureVisible(picker);
        await tester.tap(picker);
        await tester.pumpAndSettle();
        expect(
          find.text('Accept'),
          rail == 'PLATFORM' ? findsNothing : findsWidgets,
        );
        expect(find.text('Rework'), findsWidgets);
        expect(session.reads, 2);
      },
    );
  }
}
