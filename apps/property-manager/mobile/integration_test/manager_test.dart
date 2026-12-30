import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:http/http.dart' as http;
import 'package:property_manager/main.dart' as app;
import 'package:property_manager/gateway.dart';

// Record operation labels and failure status only. No account data or credentials.
class DeviceGateway extends Gateway {
  final Set<String> seen;
  bool Function(String)? matchesDelivery;
  bool disconnected = false;
  DeviceGateway(this.seen);
  @override
  Future<Map<String, dynamic>> send(
    String ref, {
    Map<String, dynamic>? path,
    Map<String, dynamic>? query,
    Map<String, dynamic>? body,
    String? key,
  }) async {
    if (disconnected) throw const GatewayError(0, 'NO_NETWORK');
    if (ref == 'P035' && matchesDelivery != null) {
      final matches = matchesDelivery!(body?['code'] as String);
      matchesDelivery = null;
      expect(matches, isTrue, reason: 'Submitted digits changed after entry');
    }
    late final Map<String, dynamic> result;
    try {
      result = await super.send(
        ref,
        path: path,
        query: query,
        body: body,
        key: key,
      );
    } on GatewayError catch (e) {
      debugPrint('Device request failed $ref HTTP ${e.status}');
      rethrow;
    }
    if (RegExp(r'^P[0-9]{3}$').hasMatch(ref)) {
      seen.add(ref);
      debugPrint('Device request completed $ref');
    }
    return result;
  }
}

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();
  testWidgets(
    'registration, guided action, secure restoration, daily records and logout',
    (tester) async {
      final inbox = Uri.parse(const String.fromEnvironment('TEST_INBOX'));
      expect(inbox.host, '127.0.0.1');
      expect(Uri.parse(Gateway.defaultUrl).host, '127.0.0.1');
      Future<void> waitFor(Finder f) async {
        for (var i = 0; i < 240 && !f.tryEvaluate(); i++) {
          await tester.pump(const Duration(milliseconds: 200));
        }
        expect(f, findsWidgets);
        await tester.pumpAndSettle();
      }

      Future<void> tap(String label, {bool last = false}) async {
        await waitFor(find.text(label));
        final f = last ? find.text(label).last : find.text(label).first;
        FocusManager.instance.primaryFocus?.unfocus();
        await tester.pumpAndSettle();
        for (int attempt = 0; attempt < 10; attempt++) {
          await Scrollable.ensureVisible(tester.element(f), alignment: 0.5);
          await tester.pumpAndSettle();
          if (f.hitTestable().tryEvaluate()) break;
          await tester.pump(const Duration(milliseconds: 200));
        }
        expect(f.hitTestable(), findsOneWidget);
        await tester.tap(f);
        await tester.pumpAndSettle();
      }

      Future<void> scroll(String label) async {
        await tester.scrollUntilVisible(
          find.text(label),
          210,
          scrollable: find.byType(Scrollable).first,
        );
        await tester.pumpAndSettle();
      }

      final seen = <String>{};
      final g = DeviceGateway(seen);
      addTearDown(() async {
        await g.clear();
        g.client.close();
      });
      await tester.pumpWidget(app.ManagerApp(gateway: g));
      await tap('Create a manager account');
      final inputs = find.byType(TextField);
      await tester.enterText(inputs.at(0), 'Nora');
      await tester.enterText(
        inputs.at(1),
        const String.fromEnvironment('TEST_PHONE'),
      );
      await tester.enterText(
        inputs.at(2),
        const String.fromEnvironment('TEST_ADDRESS'),
      );
      await tap('Send code');
      await waitFor(find.text('Check your messages'));
      for (var i = 0; i < 80; i++) {
        final r = await http.post(inbox.resolve('/message'));
        if (r.statusCode == 200) {
          await tester.enterText(inputs.first, r.body);
          break;
        }
        await tester.pump(const Duration(milliseconds: 250));
      }
      await tap('Verify code');
      await waitFor(find.text('Today, Nora'));
      await tap('Show me where');
      await tap('Back to guide');
      await tap('Next');
      await waitFor(find.text('Review sign-in details'));
      await tap('Check progress');
      await waitFor(find.text('Confirmed from your records.'));
      await tap('Remind me later');
      await waitFor(find.text('Personal settings'));
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
      final restored = DeviceGateway(seen);
      addTearDown(restored.client.close);
      await tester.pumpWidget(app.ManagerApp(gateway: restored));
      await waitFor(find.text('Today, Nora'));
      await waitFor(find.text('Customise dashboard'));
      expect(find.text('Review sign-in details'), findsNothing);
      expect((await http.post(inbox.resolve('/home'))).statusCode, 200);
      await scroll('Task activity');
      await scroll('Created · 0');
      await tap('Created · 0');
      await waitFor(find.textContaining(RegExp(r'Created · [0-9-]+ UTC')));
      await waitFor(find.text('No records to show.'));
      await tap('More');
      Future<void> read(String name, String operation) async {
        await tap(name);
        for (var i = 0; i < 80 && !seen.contains(operation); i++) {
          await tester.pump(const Duration(milliseconds: 250));
        }
        expect(seen, contains(operation), reason: name);
      }

      await scroll('Fees & earnings');
      await read('Fees & earnings', 'P070');
      await read('Earnings by currency', 'P068');
      await waitFor(find.text('No fee activity.'));
      await read('Fee statements', 'P069');
      await waitFor(find.text('No fees for this period.'));
      await read('Payout accounts', 'P162');
      await read('Payout requests', 'P164');
      await scroll('Security & privacy');
      await tap('Security & privacy');
      await read('Recognised devices', 'P062');
      await read('Recent security events', 'P249');
      await read('Delivery preferences', 'P169');
      await waitFor(find.text('Quiet hours for email'));
      await read('Consent', 'P054');
      await scroll('Ownesto ID & linked accounts');
      await read('Ownesto ID & linked accounts', 'P285');
      await waitFor(find.text('Link another account'));
      await waitFor(find.text('No entries yet.'));
      expect(seen, contains('P277'));
      await read('Linked accounts', 'P271');
      await read('Alerts', 'P273');
      await read('History', 'P272');
      await scroll('Sign out');
      await tap('Sign out');
      await waitFor(find.text('Welcome back'));
      expect(await restored.restore(), isFalse);
      expect(
        seen,
        containsAll([
          'P032',
          'P035',
          'P039',
          'P056',
          'P074',
          'P142',
          'P269',
          'P270',
        ]),
      );
      await tester.enterText(
        inputs.first,
        const String.fromEnvironment('TEST_MANAGER'),
      );
      expect((await http.post(inbox.resolve('/begin'))).statusCode, 204);
      await tap('Send code');
      await waitFor(find.text('Check your messages'));
      var delivered = false;
      for (var i = 0; i < 80; i++) {
        final r = await http.post(inbox.resolve('/sign-in'));
        if (r.statusCode == 200) {
          final entry = find.byKey(const ValueKey('entry-code'));
          expect(r.body.length, 6);
          restored.matchesDelivery = (value) => value == r.body;
          await tester.enterText(entry, r.body);
          await tester.pumpAndSettle();
          expect(
            tester.widget<TextField>(entry).controller!.text == r.body,
            isTrue,
            reason: 'Entered digits changed',
          );
          delivered = true;
          break;
        }
        await tester.pump(const Duration(milliseconds: 250));
      }
      expect(delivered, isTrue);
      await tap('Verify code');
      await waitFor(find.text('Portfolio'));
      expect(find.text('Today, Nora'), findsNothing);
      await read('Portfolio', 'P167');
      const property = String.fromEnvironment('TEST_PROPERTY');
      await tap('Owner · ${property.substring(28)}');
      await read('Manage this property', 'P057');
      await read('Listings', 'P126');
      await tap('Published');
      const pause = 'Pause because all viewings are full';
      await tap(pause);
      await tap(pause, last: true);
      await read('Confirm', 'P059');
      await waitFor(find.textContaining('Committed · '));
      await waitFor(find.text('Paused'));
      await Scrollable.ensureVisible(
        tester.element(find.text('Paused')),
        alignment: 0.6,
      );
      await tester.pumpAndSettle();
      expect((await http.post(inbox.resolve('/listing'))).statusCode, 200);
      await tap('Work');
      const visit = 'Courtyard inspection';
      Future<void> openVisit() async {
        await tap(visit, last: true);
        await waitFor(find.text('Task details'));
      }

      Future<void> answer(String item) async {
        await tap(item);
        await tap('Outcome');
        await tap('PASS', last: true);
        await tap('Save observation');
      }

      await openVisit();
      await read('Start task', 'P086');
      await openVisit();
      await read('Open checklist without location', 'P081');
      await openVisit();
      await answer('Entrance gate');
      await waitFor(find.text('Saved visits'));
      expect(seen, contains('P083'));
      await openVisit();
      await tap('Save for offline work');
      await waitFor(find.text('Saved on this device'));
      await tester.pageBack();
      await waitFor(find.text('Saved locally · 0 pending'));
      restored.disconnected = true;
      await tap(visit);
      await answer('Outdoor lighting');
      await waitFor(find.text('Awaiting upload · 1 pending'));
      expect(seen, isNot(contains('P147')));
      expect((await http.post(inbox.resolve('/field'))).statusCode, 200);
      restored.disconnected = false;
      final sync = find.byTooltip('Sync saved work');
      await Scrollable.ensureVisible(tester.element(sync), alignment: 0.5);
      await tester.pumpAndSettle();
      await tester.tap(sync);
      await waitFor(find.text('Confirmed · 0 pending'));
      expect(seen, contains('P147'));
      await openVisit();
      await read('Finish inspection', 'P082');
      await openVisit();
      await tap('Submit for review');
      await read('Confirm', 'P087');
      await waitFor(find.text('Saved visits'));
      await tap('More');
      await scroll('Sign out');
      await tap('Sign out');
      await waitFor(find.text('Welcome back'));
      expect(await restored.restore(), isFalse);
      debugPrint('Device operations ${(seen.toList()..sort()).join(" ")}');
    },
  );
}
