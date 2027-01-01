import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/property_register.dart';

const id = '0193bc5e-f780-7000-8000-000000000001';

class _Session extends Fake implements SessionController {
  @override
  Workspace get current => const Workspace(
    id: '0193bc5e-f780-7000-8000-000000000002',
    title: 'Personal',
    kind: WorkspaceKind.individual,
    status: 'ACTIVE',
    role: 'OWNER',
    verification: 'VERIFIED',
    membershipVersion: 1,
  );

  int reads = 0;
  @override
  Future<void> waitUntilIdle() async {}
  @override
  Future<T?> workspaceRequest<T>(Future<T> Function(Session) action) async {
    reads++;
    await Future<void>.delayed(const Duration(milliseconds: 80));
    if (reads == 1) {
      return PropertyProfile({
            'id': id,
            'title': 'West House',
            'version': 2,
            'property_type': 'APARTMENT',
            'status': 'ACTIVE',
            'timezone': 'Africa/Lagos',
          }, id)
          as T;
    }
    if (T == List<FacilityRecord>) return <FacilityRecord>[] as T;
    if (T == List<ServiceBudget>) return <ServiceBudget>[] as T;
    return <UtilityAccount>[] as T;
  }
}

void main() {
  test(
    'Preventive schedules require the right property, version and lifecycle',
    () {
      const assetId = '0193bc5e-f780-7000-8000-000000000003';
      const data = {
        'property_id': id,
        'id': assetId,
        'category': 'PUMP',
        'title': 'Inspect pump',
        'status': 'RETIRED',
        'next_due_on': '2027-03-03',
        'interval_days': 30,
        'lead_days': 3,
        'priority': 'NORMAL',
        'version': 2,
      };
      FacilityRecord parse(Map<String, dynamic> o) =>
          FacilityRecord(FacilityArea.schedules, o, id);
      expect(parse(data).canChange, isFalse);
      expect(parse({...data, 'status': 'PAUSED'}).canChange, isTrue);
      expect(
        () => parse({...data, 'property_id': assetId}),
        throwsA(Problem.contract),
      );
      expect(() => parse({...data, 'version': 0}), throwsA(Problem.contract));
      expect(
        () => parse({...data, 'priority': 'EMERGENCY'}),
        throwsA(Problem.contract),
      );
    },
  );

  for (final entry in {
    'Service charges': 'No budget recorded for this property.',
    'Assets and servicing': 'No records for this property yet.',
    'Utilities': 'No utility accounts for this property yet.',
  }.entries) {
    testWidgets(
      '${entry.key} retains its result across delayed workspace requests',
      (tester) async {
        final gateway = Gateway('http://127.0.0.1:38091');
        addTearDown(gateway.close);
        final session = _Session();
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: PropertyRegisterPanel(
                id: id,
                session: session,
                api: gateway,
                close: () {},
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(
          find.text('Use this property for professional services'),
          findsOneWidget,
        );
        await tester.ensureVisible(find.text(entry.key));
        await tester.tap(find.text(entry.key));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 30));
        expect(find.byType(LinearProgressIndicator), findsOneWidget);
        await tester.pumpAndSettle(
          const Duration(milliseconds: 100),
          EnginePhase.sendSemanticsUpdate,
          const Duration(seconds: 2),
        );
        expect(find.text(entry.value), findsOneWidget);
        expect(session.reads, 2);
      },
    );
  }
}
