import 'package:cosmicforge_property_operations/src/canonical_models.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/passwordless_entry.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

Map<String, dynamic> newChallenge() => {
  'challenge_id': '0193bc5e-f780-7000-8000-000000000001',
  'channel': 'EMAIL',
  'expires_at': DateTime.now()
      .toUtc()
      .add(const Duration(minutes: 5))
      .toIso8601String(),
};

void main() {
  testWidgets('phone sign-in sends only the identifier and confirms an OTP', (
    tester,
  ) async {
    final requests = <AccountAction>[];
    bool authenticated = false;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: PasswordlessEntry(
            request: (action, data) async {
              requests.add(action);
              if (action == AccountAction.login) {
                expect(data, {'phone': '+2348030000008'});
                return newChallenge();
              }
              expect(action, AccountAction.verify);
              if (data['code'] != '123456') throw Problem.challenge;
              return {
                'status': 'AUTHENTICATED',
                'tokens': {'fixture': true},
              };
            },
            onAuthenticated: (tokens) async {
              expect(tokens, {'fixture': true});
              authenticated = true;
            },
          ),
        ),
      ),
    );
    await tester.enterText(find.byType(TextFormField), '+2348030000008');
    await tester.tap(find.text('Send sign-in code'));
    await tester.pumpAndSettle();
    expect(find.text('Enter your sign-in code'), findsOneWidget);
    await tester.enterText(find.byType(TextFormField), '654321');
    await tester.tap(find.text('Verify code'));
    await tester.pumpAndSettle();
    expect(find.text(Problem.challenge.message), findsOneWidget);
    expect(authenticated, isFalse);
    await tester.enterText(find.byType(TextFormField), '123456');
    await tester.tap(find.text('Verify code'));
    await tester.pumpAndSettle();
    expect(authenticated, isTrue);
    expect(requests, [
      AccountAction.login,
      AccountAction.verify,
      AccountAction.verify,
    ]);
    await tester.pumpWidget(const SizedBox.shrink());
  });

  testWidgets(
    'enrols a required authenticator and clears recovery codes before sign-in',
    (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: PasswordlessEntry(
              request: (action, body) async => switch (action) {
                AccountAction.login => newChallenge(),
                AccountAction.verify => {
                  'status': 'SETUP_REQUIRED',
                  'setup_token': 'fixture-proof',
                  'required': ['MFA_ENROLMENT'],
                },
                AccountAction.startAuthenticator => {'secret': 'FIXTUREKEY'},
                AccountAction.confirmAuthenticator => {
                  'recovery_codes': ['fixture-code'],
                  'required': ['SIGN_IN'],
                },
                AccountAction.completeSetup => {
                  'status': 'SIGN_IN_REQUIRED',
                  'required': ['SIGN_IN'],
                },
                _ => throw StateError('Unexpected fixture request'),
              },
              onAuthenticated: (_) async =>
                  fail('Setup cannot enter a workspace'),
            ),
          ),
        ),
      );
      await tester.enterText(find.byType(TextFormField), 'ada@example.test');
      await tester.tap(find.text('Send sign-in code'));
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextFormField), '123456');
      await tester.tap(find.text('Verify code'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Get setup key'));
      await tester.pumpAndSettle();
      expect(find.text('FIXTUREKEY'), findsOneWidget);
      await tester.enterText(find.byType(TextFormField), '123456');
      await tester.tap(find.text('Confirm authenticator'));
      await tester.pumpAndSettle();
      expect(find.text('fixture-code'), findsOneWidget);
      await tester.tap(find.text('I’ve saved my codes'));
      await tester.pumpAndSettle();
      expect(find.text('Sign in to Ownesto'), findsOneWidget);
      expect(find.text('fixture-code'), findsNothing);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );
}
