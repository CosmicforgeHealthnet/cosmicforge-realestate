import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/owner_operations.dart';
import 'package:cosmicforge_property_operations/src/ownesto_theme.dart';

const id = '0193bc5e-f780-7000-8000-000000000001';

class _StaySession extends Fake implements SessionController {
  _StaySession(String state)
    : ticket = Stay({
        'id': id,
        'property_id': '0193bc5e-f780-7000-8000-000000000002',
        'listing_id': '0193bc5e-f780-7000-8000-000000000003',
        'version': 1,
        'currency': 'NGN',
        'status': state,
        'payment_collection': 'OFF_PLATFORM',
        'total_minor': 9000000,
        'paid_minor': 0,
        'refund_due_minor': 0,
        'refunded_minor': 0,
        'extensions_total_minor': 1500000,
        'check_in': '2026-08-03',
        'check_out': '2026-08-06',
        'guests': 2,
      });
  final Stay ticket;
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
    if (reads == 2) return ticket as T;
    return <StayEntry>[
          StayEntry(StayTab.jobs, {
            'id': id,
            'booking_id': ticket.id,
            'listing_id': ticket.listing,
            'version': 1,
            'status': 'SCHEDULED',
            'job_type': 'CLEANING',
            'assignee_type': 'OWNER',
            'scheduled_for': '2026-08-06T12:00:00Z',
            'checklist': <String>[],
          }, ticket),
        ]
        as T;
  }
}

void main() {
  for (final state in ['CHECKED_IN', 'CHECKED_OUT']) {
    testWidgets(
      'Stay keeps original price separate and excludes duplicate cleaning jobs · $state',
      (tester) async {
        tester.view.devicePixelRatio = 1;
        tester.view.physicalSize = const Size(390, 844);
        addTearDown(tester.view.resetDevicePixelRatio);
        addTearDown(tester.view.resetPhysicalSize);
        final api = Gateway('http://127.0.0.1:38091');
        addTearDown(api.close);
        final session = _StaySession(state);
        await tester.pumpWidget(
          MaterialApp(
            theme: ownestoTheme(
              state == 'CHECKED_IN' ? Brightness.dark : Brightness.light,
            ),
            home: Scaffold(
              body: OwnerOperations(
                tool: OwnerTool.stays,
                api: api,
                session: session,
                picking: (_) {},
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();
        await tester.tap(find.text(session.ticket.title));
        await tester.pumpAndSettle();
        expect(find.textContaining('Original stay'), findsOneWidget);
        expect(find.textContaining('Applied extensions'), findsOneWidget);
        final tab = find.text('Turnover');
        await tester.ensureVisible(tab);
        await tester.tap(tab);
        await tester.pumpAndSettle();
        final add = find.text('Add turnover job');
        await tester.ensureVisible(add);
        await tester.tap(add);
        await tester.pumpAndSettle();
        final picker = find.byType(DropdownButtonFormField<String>).first;
        await tester.ensureVisible(picker);
        await tester.tap(picker);
        await tester.pumpAndSettle();
        expect(find.text('Cleaning'), findsNothing);
        expect(find.text('Restock'), findsWidgets);
        expect(session.reads, 3);
      },
    );
  }
}
