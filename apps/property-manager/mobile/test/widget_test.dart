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
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));
  test('public registry excludes internal operations', () {
    expect(routes.length, 285);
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
    final g = Gateway(
      transport: MockClient((r) async {
        final path = r.url.path.split('/property-manager/').last;
        requests.add(path);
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
            'account_type': 'INDEPENDENT_MANAGER',
            'status': 'ACTIVE',
            'display_name': 'Ada Okafor',
            'email': 'ada@example.test',
          },
          'guide-progress' => {'status': 'ACTIVE'},
          'dashboard' => {
            'commands': {'unknown_outcome': 1},
            'mandates': {'total': 8},
            'approvals': {'pending': 2},
            'reconciliation': {'open': 0},
            'tasks': {'overdue': 0},
            'calendar': [],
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
    await tester.enterText(find.byType(TextField), '123456');
    await tester.tap(find.text('Verify code'));
    await tester.pumpAndSettle();
    expect(find.text('Today, Ada'), findsOneWidget);
    expect(find.text('1 awaiting confirmation'), findsOneWidget);
    await tester.tap(find.text('More'));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('Sign out'));
    await tester.tap(find.text('Sign out'));
    await tester.pumpAndSettle();
    expect(requests, contains('auth/logout'));
    expect(await g.storage.read(key: g.storageKey), isNull);
    expect(find.text('Welcome back'), findsOneWidget);
  });
}
