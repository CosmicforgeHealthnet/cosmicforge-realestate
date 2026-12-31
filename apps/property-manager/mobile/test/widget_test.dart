import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/gateway.dart';
import 'package:property_manager/generated.dart';

void main() {
  testWidgets(
    'Help searches only available lessons and returns a lesson without verifying it',
    (tester) async {
      final steps = guideLessons('STAFF', null);
      String? selected;
      await tester.binding.setSurfaceSize(const Size(320, 640));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      await tester.pumpWidget(
        MaterialApp(
          home: Builder(
            builder: (context) => Scaffold(
              body: TextButton(
                onPressed: () async {
                  selected = await Navigator.push<String>(
                    context,
                    MaterialPageRoute(builder: (_) => GuideHelp(steps, 0)),
                  );
                },
                child: const Text('Open help'),
              ),
            ),
          ),
        ),
      );
      await tester.tap(find.text('Open help'));
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField), 'bank payout');
      await tester.pumpAndSettle();
      expect(find.text('0 topics'), findsOneWidget);
      await tester.tap(find.text('Clear filters'));
      await tester.pumpAndSettle();
      await tester.tap(find.text("What's new"));
      await tester.enterText(find.byType(TextField), 'unknown retry');
      await tester.pumpAndSettle();
      expect(find.text('1 topic'), findsOneWidget);
      await tester.tap(find.text('An action has no confirmed outcome'));
      await tester.pumpAndSettle();
      final open = find.text('Open guide · Check outcomes');
      await tester.ensureVisible(open);
      await tester.pumpAndSettle();
      await tester.tap(open);
      await tester.pumpAndSettle();
      expect(selected, 'inbox');
      expect(tester.takeException(), isNull);
    },
  );

  test(
    'pending and failed report files give different recovery instructions',
    () {
      expect(
        const GatewayError(409, 'DOCUMENT_NOT_READY').toString(),
        contains('shortly'),
      );
      expect(
        const GatewayError(409, 'DOCUMENT_FAILED').toString(),
        contains('report reference'),
      );
    },
  );

  setUp(() => FlutterSecureStorage.setMockInitialValues({}));
  testWidgets('recovery resumes separately and deletes a cancelled case', (
    tester,
  ) async {
    final responses = <String>[];
    final g = Gateway(
      transport: MockClient((request) async {
        expect(request.headers.containsKey('Authorization'), isFalse);
        expect(jsonDecode(request.body), {'recovery_token': 'case-reference'});
        final op = request.url.pathSegments.last;
        responses.add(op);
        if (op == 'cancel') return http.Response('', 204);
        return http.Response(
          jsonEncode({
            'data': {'status': 'IN_REVIEW'},
          }),
          200,
        );
      }),
    );
    await g.storage.write(
      key: '${g.storageKey}.recovery',
      value: 'case-reference',
    );
    await tester.pumpWidget(ManagerApp(gateway: g));
    await tester.pumpAndSettle();
    final link = find.text('Lost access to your contact details?');
    await tester.ensureVisible(link);
    await tester.tap(link);
    await tester.pumpAndSettle();
    expect(find.text('In review'), findsOneWidget);
    await tester.tap(find.text('Cancel recovery'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Confirm'));
    await tester.pumpAndSettle();
    expect(await g.storage.read(key: '${g.storageKey}.recovery'), isNull);
    expect(responses, ['status', 'cancel']);
    expect(find.text('Welcome back'), findsOneWidget);
  });
  testWidgets(
    'completed recovery discards its handle and offers a fresh sign in',
    (tester) async {
      final g = Gateway(
        transport: MockClient((request) async {
          expect(request.url.pathSegments.last, 'status');
          expect(request.headers.containsKey('Authorization'), isFalse);
          return http.Response(
            jsonEncode({
              'data': {'status': 'COMPLETED'},
            }),
            200,
          );
        }),
      );
      final slot = '${g.storageKey}.recovery';
      await g.storage.write(key: slot, value: 'recovery-test');
      await tester.pumpWidget(ManagerApp(gateway: g));
      await tester.pumpAndSettle();
      final link = find.text('Lost access to your contact details?');
      await tester.ensureVisible(link);
      await tester.tap(link);
      await tester.pumpAndSettle();
      expect(find.text('Completed'), findsOneWidget);
      expect(find.text('Cancel recovery'), findsNothing);
      expect(await g.storage.read(key: slot), isNull);
      await tester.tap(find.text('Back to sign in'));
      await tester.pumpAndSettle();
      expect(find.text('Welcome back'), findsOneWidget);
    },
  );
  test('public registry excludes internal operations', () {
    expect(routes.length, 290);
    expect(routes['P285']!['path'], '/api/v1/property-manager/me/ownesto-id');
    expect(
      routes.values.every(
        (r) => (r['path'] as String).startsWith('/api/v1/property-manager/'),
      ),
      isTrue,
    );
    expect(
      () => Gateway(url: 'http://example.test'),
      throwsA(isA<GatewayError>()),
    );
  });
  testWidgets('registration requires an invitation for employees', (
    tester,
  ) async {
    await tester.pumpWidget(ManagerApp(gateway: Gateway()));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Create a manager account'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Independent manager').last);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Invited employee').last);
    await tester.pumpAndSettle();
    expect(find.text('Invitation token'), findsOneWidget);
  });
  testWidgets('passwordless sign-in, dashboard and secure sign-out', (
    tester,
  ) async {
    final requests = <String>[];
    Map<String, dynamic>? saved;
    final g = Gateway(
      transport: MockClient((r) async {
        final path = r.url.path.split('/property-manager/').last;
        requests.add(path);
        if (path == 'dashboard-preferences' && r.method == 'PUT') {
          expect(r.headers['Idempotency-Key'], isNotEmpty);
          expect(jsonDecode(r.body)['revision'], 0);
          saved = {
            ...jsonDecode(r.body) as Map<String, dynamic>,
            'revision': 1,
          };
        }
        if (!path.startsWith('auth/otp/')) {
          expect(r.headers['Authorization'], 'Bearer fixture');
        }
        final now = DateTime.now().toUtc();
        final data = switch (path) {
          'auth/otp/request' => {
            'challenge_id': 'test',
            'channel': 'EMAIL',
            'expires_at': now
                .add(const Duration(minutes: 10))
                .toIso8601String(),
            'resend_after_seconds': 30,
          },
          'auth/otp/verify' => {
            'access_token': 'fixture',
            'refresh_token': 'refresh',
            'access_token_expires_at': now
                .add(const Duration(hours: 1))
                .toIso8601String(),
          },
          'me' => {
            'id': 'one',
            'version': 1,
            'timezone': 'Africa/Lagos',
            'locale': 'en-NG',
            'account_type': 'INDEPENDENT_MANAGER',
            'status': 'ACTIVE',
            'display_name': 'Ada Okafor',
            'email': 'ada@example.test',
          },
          'performance' => {
            'subject': {'type': 'ACCOUNT', 'id': 'one'},
            'metrics': [],
            'period': {
              'from': now.subtract(const Duration(days: 30)).toIso8601String(),
              'to': now.toIso8601String(),
            },
          },
          'guide-progress' => {
            'status': 'ACTIVE',
            'version': 1,
            'position': 'welcome',
            'revision': 0,
            'hints': true,
          },
          'dashboard-preferences' =>
            saved ??
                {
                  'revision': 0,
                  'sections': [
                    'MANDATES',
                    'TASKS',
                    'WORKLOAD',
                    'SCHEDULE',
                    'PERFORMANCE',
                    'EARNINGS',
                  ],
                  'density': 'COMFORTABLE',
                  'compare': false,
                  'days': 30,
                },
          'dashboard' => {
            'commands': {'unknown_outcome': 1},
            'mandates': {'total': 8, 'fresh': 5, 'stale': 2, 'not_live': 1},
            'approvals': {'pending': 2},
            'reconciliation': {'open': 0},
            'tasks': {'overdue': 0, 'by_state': <String, dynamic>{}},
            'workload': <String, dynamic>{},
            'calendar_next': r.url.queryParameters.containsKey('calendar_after')
                ? null
                : 'next-visit',
            'calendar': [
              {
                'task_id': 'visit',
                'title': r.url.queryParameters['calendar_after'] == 'next-visit'
                    ? 'Last scheduled visit'
                    : 'Initial visit',
                'state': 'ASSIGNED',
                'scheduled_start': now.toIso8601String(),
              },
            ],
            'generated_at': now.toIso8601String(),
          },
          _ => {'items': []},
        };
        return http.Response(jsonEncode({'data': data}), 200);
      }),
    );
    await tester.pumpWidget(ManagerApp(gateway: g));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'ada@example.test');
    await tester.tap(find.text('Send code'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), '12345');
    await tester.tap(find.text('Verify code'));
    await tester.pumpAndSettle();
    expect(find.text('Enter all six digits before verifying.'), findsOneWidget);
    await tester.enterText(find.byType(TextField), '123456');
    await tester.tap(find.text('Verify code'));
    await tester.pumpAndSettle();
    expect(find.text('Today, Ada'), findsOneWidget);
    expect(find.text('1 awaiting confirmation'), findsOneWidget);
    await tester.scrollUntilVisible(
      find.text('Mandate health'),
      200,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('Mandate health'));
    await tester.pumpAndSettle();
    expect(find.text('Stale'), findsOneWidget);
    expect(find.byType(LinearProgressIndicator), findsNWidgets(3));
    await tester.scrollUntilVisible(
      find.byTooltip('Later visits'),
      200,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Later visits'));
    await tester.pumpAndSettle();
    expect(find.text('Last scheduled visit'), findsOneWidget);
    expect(find.text('Page 2'), findsOneWidget);
    await tester.ensureVisible(find.text('Customise dashboard'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Customise dashboard'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Move Tasks by state up'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(
      find.text('Save dashboard'),
      200,
      scrollable: find
          .descendant(
            of: find.byType(BottomSheet),
            matching: find.byType(Scrollable),
          )
          .first,
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('Save dashboard'));
    await tester.pumpAndSettle();
    expect(saved?['sections'].first, 'TASKS');
    expect(
      tester.getTopLeft(find.text('Tasks by state')).dy,
      lessThan(tester.getTopLeft(find.text('Mandate health')).dy),
    );
    await tester.tap(find.text('More'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(
      find.text('Sign out'),
      250,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('Sign out'));
    await tester.pumpAndSettle();
    expect(requests, contains('auth/logout'));
    expect(await g.storage.read(key: g.storageKey), isNull);
    expect(find.text('Welcome back'), findsOneWidget);
  });
}
