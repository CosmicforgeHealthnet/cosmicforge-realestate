import 'package:flutter/material.dart';
import 'package:cosmicforge_property_operations/src/owner_operations.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/professional_services.dart';
import 'package:cosmicforge_property_operations/src/portfolio_home.dart';
import 'package:cosmicforge_property_operations/src/ownesto_theme.dart';

const id = '0193bc5e-f780-7000-8000-000000000001';

class _Session extends Fake implements SessionController {
  final card = Offering({
    'id': id,
    'service': 'VALUATION',
    'provider_name': 'Test firm',
    'title': 'Test service',
    'verified_firm': true,
    'accepting': true,
    'jurisdictions': ['NG'],
    'consultation_modes': ['REMOTE'],
  });
  int writes = 0;
  @override
  Future<void> waitUntilIdle() async {}
  @override
  Future<T?> scopedRequest<T>(
    Workspace workspace,
    Future<T> Function(Session) action, {
    bool write = false,
  }) async {
    if (write) {
      writes++;
      if (writes == 1) {
        return null;
      }
      return QuoteRequest({
            'id': id,
            'service': 'VALUATION',
            'purpose': 'Test scope',
            'scope': 'Test work description',
            'state': 'SUBMITTED',
            'currency': 'NGN',
            'jurisdiction': 'NG',
          })
          as T;
    }
    if (T == Offering) {
      return card as T;
    }
    if (T == OwnerPage<PropertySummary>) {
      return (
            rows: [const PropertySummary(id, 'ACTIVE', 1)],
            next: null as String?,
          )
          as T;
    }
    return (rows: <ProfessionalItem>[card], next: null as String?) as T;
  }
}

class _ManagerSession extends Fake implements SessionController {
  @override
  bool get signedIn => true;
  @override
  Workspace get current => const Workspace(
    id: id,
    title: 'My home',
    kind: WorkspaceKind.individual,
    status: 'ACTIVE',
    role: 'OWNER',
    verification: 'VERIFIED',
    membershipVersion: 1,
  );
  @override
  Future<void> waitUntilIdle() async {}
  @override
  Problem get problem => Problem.unavailable;
  @override
  Future<T?> canonicalRequest<T>(Future<T> Function(Session) action) async =>
      null;
}

void main() {
  testWidgets(
    'Manager guides handle a missing directory, pause, recovery and workspace isolation',
    (t) async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final api = Gateway('http://127.0.0.1:38091');
      addTearDown(api.close);
      final session = _ManagerSession();
      Future<void> open(String key) async {
        await t.pumpWidget(
          MaterialApp(
            theme: ownestoTheme(Brightness.light),
            home: Scaffold(
              body: ManagerPanel(
                key: ValueKey(key),
                session: session,
                workspace: session.current,
                api: api,
                picking: (_) {},
                guide: WorkspaceGuide(prefs, WorkspaceScope('account', key)),
              ),
            ),
          ),
        );
        await t.pumpAndSettle();
      }

      Future<void> tap(String label) async {
        final f = find.text(label);
        await t.ensureVisible(f);
        await t.pumpAndSettle();
        await t.tap(f);
        await t.pumpAndSettle();
      }

      await open('A');
      await tap('Manager guides');
      await tap('Request a manager appointment');
      expect(find.textContaining('1 of 7'), findsOneWidget);
      await tap('Next step');
      expect(find.textContaining('Preview · 2 of 7'), findsOneWidget);
      await tap('Back a step');
      expect(find.textContaining('1 of 7'), findsOneWidget);
      await tap('Find a manager');
      expect(find.textContaining('No matching control here.'), findsOneWidget);
      await tap('Pause guide');
      await open('B');
      expect(find.text('Resume guide'), findsNothing);
      await open('A');
      await tap('Resume guide');
      await tap('Skip guide');
      await tap('Manager guides');
      await tap('Review a manager report');
      expect(find.textContaining('1 of 5'), findsOneWidget);
    },
  );

  testWidgets(
    'Professional coach follows real controls, scopes progress and waits for a successful submission',
    (t) async {
      t.view.devicePixelRatio = 1;
      t.view.physicalSize = const Size(390, 844);
      addTearDown(t.view.resetDevicePixelRatio);
      addTearDown(t.view.resetPhysicalSize);
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final api = Gateway('http://127.0.0.1:38091');
      addTearDown(api.close);
      final session = _Session();
      Future<void> open(String scope) async {
        await t.pumpWidget(
          MaterialApp(
            theme: ownestoTheme(Brightness.dark),
            home: Scaffold(
              body: ProfessionalServices(
                key: ValueKey(scope),
                guide: WorkspaceGuide(prefs, WorkspaceScope('account', scope)),
                api: api,
                session: session,
                workspace: Workspace(
                  id: scope,
                  title: 'Home',
                  kind: WorkspaceKind.individual,
                  status: 'ACTIVE',
                  role: 'OWNER',
                  verification: 'VERIFIED',
                  membershipVersion: 1,
                ),
              ),
            ),
          ),
        );
        await t.pumpAndSettle();
      }

      Future<void> tap(String label) async {
        final match = find.text(label);
        await t.ensureVisible(match);
        await t.pumpAndSettle();
        await t.tap(match);
        await t.pumpAndSettle();
      }

      await open('A');
      await tap('Professional guides');
      await tap('Request a professional quote');
      expect(find.textContaining('1 of 3'), findsOneWidget);
      await tap('Test service');
      expect(find.textContaining('2 of 3'), findsOneWidget);
      await tap('Pause guide');
      await open('B');
      expect(find.text('Resume guide'), findsNothing);
      await open('A');
      await tap('Resume guide');
      await tap('Test service');
      await tap('Request a quote');
      expect(find.textContaining('3 of 3'), findsOneWidget);
      await tap(id);
      for (final field in {
        'Your name': 'Test Owner',
        'Purpose of the work': 'Test scope',
        'Scope of work': 'Test work description',
      }.entries) {
        final control = find.widgetWithText(TextField, field.key);
        await t.ensureVisible(control);
        await t.enterText(control, field.value);
        await t.pumpAndSettle();
      }
      expect(session.writes, 0);
      await tap('Send quote request');
      expect(find.text('Guide complete'), findsNothing);
      expect(session.writes, 1);
      await tap('Send quote request');
      expect(find.text('Guide complete'), findsOneWidget);
      await tap('Professional guides');
      expect(find.text('Replay'), findsOneWidget);
      expect(
        prefs.getKeys().any(
          (key) => prefs.get(key).toString().contains('Test'),
        ),
        isFalse,
      );
    },
  );
}
