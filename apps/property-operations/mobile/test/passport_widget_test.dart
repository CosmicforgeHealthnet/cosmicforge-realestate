import 'package:flutter/material.dart';
import 'package:cosmicforge_property_operations/src/registered_records.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/passports.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';

const id = '0193bc5e-f780-7000-8000-000000000001',
    source = '0193bc5e-f780-7000-8000-000000000002',
    mapped = '0193bc5e-f780-7000-8000-000000000003',
    record = '0193bc5e-f780-7000-8000-000000000004';
const personal = Workspace(
  id: id,
  title: 'My home',
  kind: WorkspaceKind.individual,
  status: 'ACTIVE',
  role: 'OWNER',
  verification: 'VERIFIED',
  membershipVersion: 1,
);
final access = InboxAccess(personal, null);
final place = InboxProperty(source, 'Acacia Court', mapped);
final scope = PassportScope(access, place);
final session = Session(
  accountId: record,
  id: record,
  accessToken: 'test-scoped',
  refreshToken: 'test-refresh',
  expiresAt: DateTime.utc(2035),
  workspaceId: id,
  membershipVersion: 1,
);
InboxRow view() => {
  'audience': 'OWNER',
  'source': 'individual-owner',
  'property_id': source,
  'sections': {
    'known': true,
    'ownership_verified': true,
    'completed_maintenance': 3,
  },
  'notice': 'Limited to submitted evidence.',
  'components': <InboxRow>[],
};

class _Fake extends SessionController {
  _Fake(super.api);
  @override
  Workspace get current => personal;
  int reads = 0;
  int writes = 0;
  @override
  Future<T?> scopedRequest<T>(
    Workspace workspace,
    Future<T> Function(Session) action, {
    bool write = false,
  }) async {
    expect(workspace, personal);
    if (write) {
      writes++;
      return <String, dynamic>{'state': 'REQUESTED'} as T;
    }
    reads++;
    if (reads == 1) {
      return InboxPage({
            'items': [
              {
                'origin': 'OWNER',
                'source_property_id': source,
                'property_id': mapped,
                'name': 'Acacia Court',
              },
            ],
          }, personal)
          as T;
    }
    if (reads == 2) return view() as T;
    return <String, dynamic>{
          'items': <InboxRow>[
            if (writes > 0)
              {
                'state': 'REQUESTED',
                'intended_use': 'RENT',
                'evidence': [record],
                'note': 'Please check the deed',
              },
          ],
        }
        as T;
  }
}

class _Read extends _Fake {
  _Read(super.api);
  @override
  Future<T?> scopedRequest<T>(
    Workspace workspace,
    Future<T> Function(Session) action, {
    bool write = false,
  }) async {
    expect(write, isFalse);
    return RegisteredPage([
          {
            'id': record,
            'claim_type': 'SOLE_OWNER',
            'current': true,
            'status': 'VERIFIED',
          },
        ], null)
        as T;
  }
}

void main() {
  testWidgets(
    'Registered property review preserves the workspace and returns to the passport',
    (tester) async {
      final api = Gateway('http://127.0.0.1:38093');
      final controller = _Read(api);
      addTearDown(api.close);
      addTearDown(controller.dispose);
      var closed = false;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: RegisteredRecords(
              api: api,
              scope: scope,
              session: controller,
              close: () => closed = true,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Primary · SOLE_OWNER'), findsOneWidget);
      expect(find.textContaining(mapped), findsOneWidget);
      await tester.tap(find.text('Back to passport'));
      await tester.pumpAndSettle();
      expect(closed, true);
    },
  );

  for (final dark in [false, true]) {
    testWidgets(
      'Passport review needs evidence and deliberate consent in ${dark ? "dark" : "light"} mode',
      (tester) async {
        tester.view.devicePixelRatio = 1;
        tester.view.physicalSize = const Size(390, 1100);
        addTearDown(tester.view.resetDevicePixelRatio);
        addTearDown(tester.view.resetPhysicalSize);
        final api = Gateway('http://127.0.0.1:38091');
        final session = _Fake(api);
        addTearDown(session.dispose);
        addTearDown(api.close);
        await tester.pumpWidget(
          MaterialApp(
            theme: dark ? ThemeData.dark() : ThemeData.light(),
            home: Scaffold(
              body: Passports(workspace: personal, session: session, api: api),
            ),
          ),
        );
        await tester.pumpAndSettle();
        Future<void> tap(String text) async {
          final f = find.text(text);
          await tester.ensureVisible(f);
          await tester.pumpAndSettle();
          await tester.tap(f);
          await tester.pumpAndSettle();
        }

        await tap('Acacia Court');
        expect(find.text('Ownership evidence verified'), findsOneWidget);
        await tap('Legal reviews');
        await tap('Request or update review');
        expect(
          tester.widget<FilledButton>(find.byType(FilledButton)).onPressed,
          isNull,
        );
        await tap('I have checked the property and confirm this action.');
        await tap('Confirm request legal review');
        expect(session.writes, 0);
        expect(
          find.textContaining('Check the document references'),
          findsOneWidget,
        );
        await tester.enterText(find.byType(TextField).last, record);
        await tap('Confirm request legal review');
        expect(session.writes, 1);
        expect(find.text('Please check the deed'), findsOneWidget);
        expect(tester.takeException(), isNull);
      },
    );
  }
}
