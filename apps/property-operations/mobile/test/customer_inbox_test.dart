import 'package:cosmicforge_property_operations/src/customer_inbox.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

const id = '0193bc5e-f780-7000-8000-000000000001',
    source = '0193bc5e-f780-7000-8000-000000000002',
    other = '0193bc5e-f780-7000-8000-000000000003',
    thread = '0193bc5e-f780-7000-8000-000000000004';
const personal = Workspace(
  id: id,
  title: 'My home',
  kind: WorkspaceKind.individual,
  status: 'ACTIVE',
  role: 'OWNER',
  verification: 'VERIFIED',
  membershipVersion: 1,
);
const company = Workspace(
  id: other,
  title: 'Company',
  kind: WorkspaceKind.business,
  status: 'ACTIVE',
  role: 'STAFF',
  verification: 'VERIFIED',
  membershipVersion: 1,
);
final owner = InboxAccess(personal, null);
final session = Session(
  accountId: other,
  id: thread,
  accessToken: 'test-scoped',
  refreshToken: 'test-refresh',
  expiresAt: DateTime.utc(2035),
  workspaceId: id,
  membershipVersion: 1,
);
const stamp = '2025-01-01T10:00:00Z';
InboxRow place() => {
  'origin': 'OWNER',
  'source_property_id': source,
  'property_id': other,
  'name': 'Acacia Court',
};
InboxRow info() => {
  'id': thread,
  'kind': 'viewing',
  'record_id': id,
  'property_id': source,
  'customer_name': 'Kemi',
  'title': 'Viewing',
  'open': true,
  'unread': 1,
  'version': 1,
  'i_shared_contact': false,
  'they_shared_contact': true,
  'their_contact': 'hidden',
  'created_at': stamp,
};
InboxRow page() => {
  'conversation': info(),
  'messages': [
    {
      'id': id,
      'mine': false,
      'side': 'CUSTOMER',
      'files': 0,
      'warnings': ['PAYMENT_OUTSIDE'],
      'body': 'Please confirm the floor plan.',
      'created_at': stamp,
    },
  ],
  'calls': <InboxRow>[],
};

class _Fake extends SessionController {
  _Fake(super.api);
  @override
  Workspace get current => personal;
  int reads = 0;
  bool wrote = false;
  @override
  Future<T?> scopedRequest<T>(
    Workspace workspace,
    Future<T> Function(Session) action, {
    bool write = false,
  }) async {
    expect(workspace, personal);
    wrote = write;
    reads++;
    if (reads == 1) {
      return InboxPage({
            'items': [place()],
          }, personal)
          as T;
    }
    if (reads == 2) return [info()] as T;
    return InboxThread(page(), source, thread) as T;
  }
}

void main() {
  test(
    'Staff references hide names and check inherited grants and property denies',
    () {
      final item = InboxPage({
        'items': [
          {...place(), 'origin': 'BUSINESS'},
        ],
      }, company).items.single;
      expect(item.name, isEmpty);
      final access = InboxAccess(
        company,
        MemberAuthority(other, id, {
          'account_id': thread,
          'role_name': 'Support',
          'status': 'ACTIVE',
          'grants': [
            for (final deny in [false, true])
              {
                'scope_id': deny ? source : id,
                'scope_kind': deny ? 'PROPERTY' : 'COMPANY',
                'inherit': true,
                'deny': deny,
                'capability': 'support:read',
                'effective_at': stamp,
                'require_mfa': false,
              },
          ],
        }),
      );
      expect(access.permits('support:read', source), isFalse);
      expect(access.permits('support:read', other), isTrue);
      expect(access.permits('reviews:write', other), isFalse);
      expect(() => access.base(session), throwsA(Problem.denied));
      expect(() => InboxAccess(company, null), throwsA(Problem.denied));
    },
  );
  test(
    'Thread refuses another property, unconsented contacts and wrong cursors',
    () {
      expect(InboxThread(page(), source, thread).info['their_contact'], isNull);
      expect(
        () => InboxThread(page(), other, thread),
        throwsA(Problem.contract),
      );
      expect(
        () => InboxThread(page(), source, other),
        throwsA(Problem.contract),
      );
      expect(
        () => InboxThread({...page(), 'next_before': other}, source, thread),
        throwsA(Problem.contract),
      );
      expect(
        () => InboxPage({
          'items': [place()],
          'next_cursor': other,
        }, personal),
        throwsA(Problem.contract),
      );
    },
  );
  testWidgets(
    'Customer inbox reads the selected property and only sends on explicit action',
    (tester) async {
      tester.view.devicePixelRatio = 1;
      tester.view.physicalSize = const Size(390, 1100);
      addTearDown(tester.view.resetDevicePixelRatio);
      addTearDown(tester.view.resetPhysicalSize);
      final api = Gateway('http://127.0.0.1:38091');
      final controller = _Fake(api);
      addTearDown(api.close);
      addTearDown(controller.dispose);
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: CustomerInbox(
              workspace: personal,
              api: api,
              session: controller,
              picking: (_) {},
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      for (final name in ['Acacia Court', 'Kemi', 'Write message']) {
        await tester.tap(find.text(name));
        await tester.pumpAndSettle();
      }
      expect(find.text('hidden'), findsNothing);
      await tester.enterText(find.byType(TextField), 'We can confirm.');
      await tester.pumpAndSettle();
      expect(controller.wrote, isFalse);
      await tester.tap(find.widgetWithText(FilledButton, 'Send message'));
      await tester.pumpAndSettle();
      expect(controller.wrote, isTrue);
      expect(find.text('Message sent.'), findsOneWidget);
    },
  );
}
