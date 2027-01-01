import 'dart:io';
import 'package:image_picker_platform_interface/image_picker_platform_interface.dart'
    as camera;
import 'package:path_provider/path_provider.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:http/http.dart' as http;
import 'package:property_manager/main.dart' as app;
import 'package:property_manager/gateway.dart';

// The test supplies a synthetic document in place of interacting with the
// OS picker. The signed upload, scan, verification and readback run normally.
final class _Evidence extends PlatformFile {
  @override
  Stream<Uint8List> readAsByteStream() async* {
    final bytes = await rootBundle.load('assets/mark.png');
    yield bytes.buffer.asUint8List(bytes.offsetInBytes, bytes.lengthInBytes);
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _Picker extends FilePickerPlatform {
  @override
  Future<PlatformFile?> pickFile({
    String? dialogTitle,
    String? initialDirectory,
    FileType type = FileType.any,
    List<String>? allowedExtensions,
    Function(FilePickerStatus)? onFileLoading,
    int compressionQuality = 0,
    AndroidOptions androidOptions = const AndroidOptions(),
    DarwinOptions darwinOptions = const DarwinOptions(),
    WindowsOptions windowsOptions = const WindowsOptions(),
    LinuxOptions linuxOptions = const LinuxOptions(),
    WebOptions webOptions = const WebOptions(),
  }) async {
    expect(allowedExtensions, contains('png'));
    return _Evidence();
  }
}

// Only the camera handoff is simulated. The app must erase the temporary
// capture, store sealed bytes and send those bytes to Media after reconnection.
class _Camera extends camera.ImagePickerPlatform {
  late File output;
  @override
  Future<camera.XFile?> getImageFromSource({
    required camera.ImageSource source,
    camera.ImagePickerOptions options = const camera.ImagePickerOptions(),
  }) async {
    expect(source, camera.ImageSource.camera);
    expect(options.requestFullMetadata, isFalse);
    final image = await rootBundle.load('assets/mark.png');
    output = File('${(await getTemporaryDirectory()).path}/${intent()}.png');
    await output.writeAsBytes(
      image.buffer.asUint8List(image.offsetInBytes, image.lengthInBytes),
      flush: true,
    );
    return camera.XFile(output.path);
  }
}

// Record operation labels and failure status only. No account data or credentials.
class DeviceGateway extends Gateway {
  final Set<String> seen;
  bool Function(String)? matchesDelivery;
  bool disconnected = false;
  bool registrationUnavailable = false;
  int registrationStarts = 0;
  String? lostPhotoKey;
  int attachments = 0;
  int mediaStarts = 0;
  int conflictReads = 0;
  int guideConflicts = 0;
  int verifiedRefreshes = 0;
  bool mismatchNextRefresh = false;
  int dashboardReads = 0;
  bool? compact;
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
    if (ref == 'P039') registrationStarts++;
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
      if (ref == 'P270' && e.status == 409) guideConflicts++;
      if (ref == 'P039' && e.status == 503) {
        registrationUnavailable = true;
      }
      debugPrint('Device request failed $ref HTTP ${e.status}');
      rethrow;
    }
    if (ref == 'P143') {
      expect(
        body?['display_name'] == 'Nora Field Manager' &&
            result['display_name'] == body?['display_name'],
        isTrue,
        reason: 'Name save did not match the edited setting',
      );
    }
    if (ref == 'P288') {
      dashboardReads++;
      compact = result['density'] == 'COMPACT';
    }
    if (ref == 'P168' && result['verified'] == true) {
      if (mismatchNextRefresh) {
        mismatchNextRefresh = false;
        // Corrupt one response at the transport boundary after the real request.
        return {...result, 'mandate_source': 'BUSINESS'};
      }
      verifiedRefreshes++;
    }
    if (ref == 'mediaStart') mediaStarts++;
    if (ref == 'P235') conflictReads++;
    if (ref == 'P147' && body?['operations'].single['op'] == 'TASK_EVIDENCE') {
      expect(key, isNotNull);
      expect(result['receipts'].single['outcome'], 'APPLIED');
      attachments++;
      if (lostPhotoKey == null) {
        lostPhotoKey = key;
        // The gateway committed, but this response did not reach the queue.
        throw const GatewayError(0, 'CONNECTION_LOST');
      }
      expect(key, lostPhotoKey);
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
      expect((await http.post(inbox.resolve('/ready'))).statusCode, 204);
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
      Future<void> registrationField(String label, String value) async {
        final field = find.byWidgetPredicate(
          (w) => w is TextField && w.decoration?.labelText == label,
        );
        await waitFor(field);
        await Scrollable.ensureVisible(tester.element(field), alignment: 0.5);
        await tester.pumpAndSettle();
        await tester.enterText(field, value);
        await tester.pumpAndSettle();
        FocusManager.instance.primaryFocus?.unfocus();
        await tester.pumpAndSettle();
        expect(
          tester.widget<TextField>(field).controller!.text == value,
          isTrue,
          reason: 'Registration field changed after focus moved: $label',
        );
      }

      await registrationField('Full name', 'Nora');
      await registrationField(
        'Phone with country code',
        const String.fromEnvironment('TEST_PHONE'),
      );
      await registrationField(
        'Email',
        const String.fromEnvironment('TEST_ADDRESS'),
      );
      Future<void> sendRegistration() async {
        final before = g.registrationStarts;
        await tap('Send code');
        // A simulator can consume a tap while the keyboard is dismissing.
        // P039 increments synchronously before any I/O. Never tap a second
        // time once a challenge could be in flight.
        if (g.registrationStarts == before &&
            find.text('Send code').tryEvaluate()) {
          await tester.pump(const Duration(milliseconds: 500));
          if (g.registrationStarts == before) await tap('Send code');
        }
        expect(
          g.registrationStarts,
          before + 1,
          reason: 'Registration did not start exactly once',
        );
      }

      await sendRegistration();
      // Only a transient 503 on the initial registration challenge permits
      // one retry via the visible action. It can arrive after a delivery, so
      // allow the full resend interval and read only the new code.
      // A settled frame is not an HTTP completion. On a slow simulator a
      // 503 can arrive after the initial tap and before the next screen.
      Future<void> waitForChallenge() async {
        for (
          var i = 0;
          i < 300 && !seen.contains('P039') && !g.registrationUnavailable;
          i++
        ) {
          await tester.pump(const Duration(milliseconds: 200));
        }
      }

      await waitForChallenge();
      if (g.registrationUnavailable) {
        final before = await http.post(inbox.resolve('/registration-retry'));
        expect(before.statusCode, 204);
        await tester.pump(const Duration(seconds: 65));
        g.registrationUnavailable = false;
        await sendRegistration();
        await waitForChallenge();
        expect(g.registrationUnavailable, isFalse);
      }
      expect(
        seen,
        contains('P039'),
        reason: 'No successful registration response',
      );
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
      await tap('Help centre');
      await tap("What's new");
      await tester.enterText(find.byType(TextField).first, 'Link Ownesto');
      await tester.pumpAndSettle();
      await tap('Link two Ownesto accounts');
      await tap('Open guide · Review sign-in details');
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
      final initialReads = restored.dashboardReads;
      expect(restored.compact, isFalse);
      await tap('Customise dashboard');
      await tap('Compact display');
      await tap('Save dashboard');
      for (var i = 0; i < 120 && restored.dashboardReads == initialReads; i++) {
        await tester.pump(const Duration(milliseconds: 250));
      }
      expect(seen, contains('P289'));
      expect(restored.compact, isTrue);
      await tester.pumpAndSettle();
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

      Future<void> top() async {
        await tester.pumpAndSettle();
        await waitFor(find.byType(Scrollable));
        tester
            .state<ScrollableState>(find.byType(Scrollable).first)
            .position
            .jumpTo(0);
        await tester.pumpAndSettle();
      }

      Future<void> fill(String name, String value) async {
        final input = find.byWidgetPredicate(
          (w) => w is TextField && w.decoration?.labelText == name,
        );
        await waitFor(input);
        await Scrollable.ensureVisible(tester.element(input), alignment: 0.5);
        await tester.pumpAndSettle();
        // A modal can detach the platform text input client. Deliver the edit
        // to the focused field through Flutter's TextInputClient callback.
        await tester.tap(input);
        await tester.pumpAndSettle();
        final editable = find.descendant(
          of: input,
          matching: find.byType(EditableText),
        );
        final state = tester.state<EditableTextState>(editable);
        expect(state.widget.focusNode.hasFocus, isTrue);
        state.updateEditingValue(
          TextEditingValue(
            text: value,
            selection: TextSelection.collapsed(offset: value.length),
          ),
        );
        await tester.pumpAndSettle();
        expect(
          state.widget.controller.text == value,
          isTrue,
          reason: 'The edit was not applied to $name',
        );
        FocusManager.instance.primaryFocus?.unfocus();
        await tester.pumpAndSettle();
      }

      Future<void> commit(String label, String operation) async {
        await tap(label, last: true);
        await read('Confirm', operation);
        await tester.pumpAndSettle();
        await top();
      }

      Future<void> practice([String? area]) async {
        await top();
        await tap('Your practice');
        if (area != null) await tap(area);
      }

      Future<void> longLet() async {
        await tap('Service code');
        await tap('Long let management', last: true);
        await tap('Property category');
        await tap('Residential', last: true);
      }

      await scroll('Open identity verification');
      await commit('Open identity verification', 'P263');
      await scroll('Identity');
      await read('Identity', 'P264');
      final picker = FilePickerPlatform.instance;
      try {
        FilePickerPlatform.instance = _Picker();
        await tap('Choose PDF or image');
        await tap('Upload');
        await waitFor(find.text('Evidence attached.'));
        expect(seen, contains('P265'));
      } finally {
        FilePickerPlatform.instance = picker;
      }
      await commit('Submit verification', 'P266');
      for (var i = 0; i < 20; i++) {
        await scroll('Identity');
        if (find.text('Verified').tryEvaluate()) break;
        await tap('Identity');
        await tester.pump(const Duration(seconds: 2));
        await tap('Check status');
        await top();
      }
      await waitFor(find.text('Verified'));
      await practice();
      await fill('Public name', 'Nora Management');
      await fill('Professional introduction', 'Long term homes in Lagos.');
      await fill('Languages, separated by commas', 'en');
      await commit('Save profile', 'P229');
      await practice('Service areas');
      await tap('Add area');
      await fill('Region code', 'NG-LA');
      await commit('Add area', 'P251');
      await practice('Service areas');
      await commit('Pause', 'P252');
      await practice('Service areas');
      await commit('Resume', 'P252');
      await practice('Service areas');
      await waitFor(find.text('Pause'));
      await tap('Your practice');
      await practice('Capacity');
      await tap('Set capacity');
      await fill('Region code', 'NG-LA');
      await fill('Maximum units', '20');
      await longLet();
      await commit('Set capacity', 'P043');
      await practice('Packages and pricing');
      await tap('Create package');
      await fill('Name', 'Lagos residential');
      await fill('Description', 'Management for long-term lets');
      await fill('Terms', 'Monthly service with quarterly visits.');
      await longLet();
      await commit('Create package', 'P156');
      Future<void> openPackage() async {
        await practice('Packages and pricing');
        await tap('Lagos residential');
      }

      await openPackage();
      const termsText =
          'Monthly service with quarterly visits and a signed report.';
      await tap('Revise draft terms');
      await fill('Details', termsText);
      await commit('Revise draft terms', 'P158');
      await openPackage();
      await waitFor(find.textContaining(termsText));
      await commit('Publish package', 'P159');
      await openPackage();
      await tap('New price book');
      await fill('Region code', 'NG-LA');
      await fill('Fee in selected currency', '50000');
      await commit('Save price', 'P172');
      await openPackage();
      await tap('NG-LA · NGN');
      await commit('Publish price', 'P175');
      await openPackage();
      await tap('NG-LA · NGN');
      await tap('Revise price');
      await fill('Fee in selected currency', '51000');
      await tap('Preview revision');
      await read('Confirm', 'P174');
      await waitFor(find.text('Save new price version'));
      await fill('Fee in selected currency', '');
      expect(find.text('Save new price version'), findsNothing);
      await fill('Fee in selected currency', '52000');
      expect(find.text('Save new price version'), findsNothing);
      await tap('Preview revision');
      await read('Confirm', 'P174');
      await waitFor(find.text('Save new price version'));
      await commit('Save new price version', 'P177');
      await openPackage();
      await tap('NG-LA · NGN');
      await waitFor(find.text('Version 2 · Draft'));
      await commit('Publish price', 'P175');
      await openPackage();
      await tap('NG-LA · NGN');
      await waitFor(find.text('Version 2 · Published'));
      await tap('Your practice');
      await practice();
      await tap(
        'I consent to listing this profile and published services in the public directory.',
      );
      await commit('Publish profile', 'P231');
      await practice();
      await read('Public profile', 'P065');
      await waitFor(find.text('Nora Management'));
      await waitFor(find.text('NG-LA · 20 units'));
      await waitFor(find.text('Lagos residential'));
      await tap('Check directory visibility');
      await fill('Region code', 'NG-LA');
      await read('Check region', 'P064');
      await waitFor(find.text('Your profile appears in NG-LA.'));
      expect(
        seen,
        containsAll([
          'P042',
          'P155',
          'P157',
          'P171',
          'P173',
          'P228',
          'P250',
          'P262',
          'P066',
          'P067',
        ]),
      );
      await Scrollable.ensureVisible(
        tester.element(find.text('Public profile').first),
        alignment: 0.18,
      );
      await tester.pumpAndSettle();
      expect((await http.post(inbox.resolve('/practice'))).statusCode, 200);
      await tap('Your practice');
      await scroll('Fees & earnings');
      await read('Fees & earnings', 'P070');
      await read('Earnings by currency', 'P068');
      await waitFor(find.text('No fee activity.'));
      await read('Fee statements', 'P069');
      await waitFor(find.text('No fees for this period.'));
      await read('Payout accounts', 'P162');
      await read('Payout requests', 'P164');
      await top();
      await tap('Personal settings');
      await fill('Display name', 'Nora Field Manager');
      await commit('Save settings', 'P143');
      await waitFor(find.text('Nora Field Manager'));
      await scroll('Security & privacy');
      await tap('Security & privacy');
      await read('Recognised devices', 'P062');
      await waitFor(find.text('This device'));
      await read('Recent security events', 'P249');
      await read('Delivery preferences', 'P169');
      const quiet = 'Quiet hours for email';
      await waitFor(find.text(quiet));
      await tap(quiet);
      await fill('From (24 hour HH:mm)', '21:15');
      await fill('Until (24 hour HH:mm)', '07:45');
      await commit('Save preferences', 'P170');
      await scroll('Security & privacy');
      await tap('Security & privacy');
      await read('Delivery preferences', 'P169');
      await waitFor(find.text('21:15'));
      expect(find.text('07:45'), findsOneWidget);
      await read('Privacy requests', 'P180');
      await read('Consent', 'P054');
      const analytics = ' · Product analytics';
      for (final action in ['Grant', 'Withdraw']) {
        await waitFor(find.text(action + analytics));
        await commit(action + analytics, 'P055');
        await scroll('Security & privacy');
        await tap('Security & privacy');
        await tap('Consent');
      }
      await waitFor(find.text('Grant$analytics'));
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
      await waitFor(find.text('Explore your portfolio'));
      expect(
        (await http.post(inbox.resolve('/advance-guide'))).statusCode,
        204,
      );
      await tap('Remind me later');
      await waitFor(find.text('Prepare for a visit'));
      expect(restored.guideConflicts, 1);
      await tap('Remind me later');
      for (
        var i = 0;
        i < 120 && find.text('Prepare for a visit').tryEvaluate();
        i++
      ) {
        await tester.pump(const Duration(milliseconds: 250));
      }
      expect(find.text('Prepare for a visit'), findsNothing);
      await read('Portfolio', 'P167');
      const property = String.fromEnvironment('TEST_PROPERTY');
      final propertyLabel = 'Owner · ${property.substring(28)}';
      await tap(propertyLabel);
      await waitFor(find.text('Manage this property'));
      restored.mismatchNextRefresh = true;
      await tap('Refresh authority');
      await waitFor(find.textContaining('Authority unconfirmed.'));
      expect(restored.mismatchNextRefresh, isFalse);
      expect(find.text('Manage this property'), findsNothing);
      await read('Refresh authority', 'P168');
      expect(restored.verifiedRefreshes, 1);
      await waitFor(find.text(propertyLabel));
      if (!find.text('Manage this property').tryEvaluate()) {
        await tap(propertyLabel);
      }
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
      await tap('Inbox');
      await scroll('Personal email history');
      await waitFor(find.text('Management authority changed'));
      expect(seen, contains('P146'));
      await tap('Management authority changed');
      await tap('Open portfolio');
      await waitFor(find.text('Portfolio'));
      Future<void> terms() async {
        await top();
        await tap('Offers and terms');
        await read('Owner mandates', 'P149');
        await read('Full management', 'P150');
        await waitFor(find.text(property));
      }

      await terms();
      await read('Property view', 'P153');
      await waitFor(find.text('Property view · Allowed now'));
      const share = 'Share an update with the owner';
      const update = 'Front entrance confirmed for the upcoming visit';
      await tap(share);
      await fill('Details', update);
      await commit(share, 'P152');
      await terms();
      await waitFor(find.text(update));
      expect(find.text(update), findsOneWidget);
      await top();
      await tap('Offers and terms');

      Future<void> keys() async {
        await top();
        await tap('Owner · ${property.substring(28)}');
        await tap('Access and incidents');
        await read('Keys', 'P120');
      }

      await keys();
      const receive = 'Record key received';
      for (final compromised in [false, true]) {
        final label = compromised ? 'Side gate key' : 'Balcony key';
        await tap(receive);
        await fill('Label', label);
        await tap('Kind');
        await tap('Physical key', last: true);
        await commit(receive, 'P121');
        await keys();
        await tap(label);
        final action = compromised ? 'Report compromise' : 'Record return';
        await tap(action);
        await fill(
          'Details',
          compromised
              ? 'Missing after site visit. Owner notified.'
              : 'Handed back to owner on site',
        );
        await commit(action, compromised ? 'P122' : 'P123');
        await keys();
        await waitFor(
          find.text(
            compromised
                ? 'Physical key · Compromised'
                : 'Physical key · Returned',
          ),
        );
      }
      Future<void> incidents() async {
        await top();
        await tap('Owner · ${property.substring(28)}');
        await tap('Access and incidents');
        await read('Insurance incidents', 'P117');
      }

      await read('Insurance incidents', 'P117');
      await tap('Choose incident date and time');
      await tap('OK');
      await tap('OK');
      const report = 'Report an incident';
      const damage = 'Water entered through the kitchen ceiling.';
      await tap(report);
      await fill('Description', damage);
      await tap('Incident type');
      await tap('Water damage', last: true);
      await commit(report, 'P118');
      await incidents();
      await tap('Water damage');
      await waitFor(find.text(damage));
      await waitFor(find.text('0 supporting files'));
      final incidentCamera = camera.ImagePickerPlatform.instance;
      final evidence = _Camera();
      try {
        camera.ImagePickerPlatform.instance = evidence;
        await tap('Take incident photo');
        await waitFor(find.text('Attach this incident photo?'));
        await tap('Cancel');
        expect(await evidence.output.exists(), isFalse);
        expect(seen, isNot(contains('P119')));
        await tap('Take incident photo');
        await read('Upload', 'P119');
      } finally {
        camera.ImagePickerPlatform.instance = incidentCamera;
      }
      expect(await evidence.output.exists(), isFalse);
      await incidents();
      await tap('Water damage');
      await waitFor(find.text('1 supporting file'));
      expect(find.text(damage), findsOneWidget);
      await top();
      await tap('Owner · ${property.substring(28)}');
      const topic = 'Courtyard visit notes';
      Future<void> conversations({bool detail = true}) async {
        await top();
        await tap('Owner · ${property.substring(28)}');
        await read('CF Meet conversations', 'P046');
        if (detail) await read(topic, 'P048');
      }

      await conversations(detail: false);
      await tap('Create conversation');
      await fill('Title', topic);
      await tap('Purpose');
      await tap('Inspection', last: true);
      await commit('Create conversation', 'P047');
      await conversations();
      expect(find.text('Join'), findsNothing);
      await tap('Add participant');
      await fill(
        'Account reference',
        const String.fromEnvironment('TEST_PARTY'),
      );
      await tap('Role');
      await tap('Owner', last: true);
      await commit('Add participant', 'P050');
      await conversations();
      await tap('Owner', last: true);
      await tap('Revoke participant');
      await fill('Details', 'The owner has left the inspection.');
      await commit('Revoke participant', 'P051');
      await conversations();
      await waitFor(find.text('Revoked'));
      await tap('Close and revoke everyone');
      await fill('Details', 'The inspection meeting has finished.');
      await commit('Close and revoke everyone', 'P049');
      await conversations();
      await waitFor(find.text('Closed'));
      expect(find.text('Revoked'), findsNWidgets(2));
      expect(find.text('Add participant'), findsNothing);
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
      final platform = camera.ImagePickerPlatform.instance;
      final fake = _Camera();
      try {
        camera.ImagePickerPlatform.instance = fake;
        await tap('Capture offline photo');
        await tap('Save for sync');
        await waitFor(find.text('Awaiting upload · 2 pending'));
      } finally {
        camera.ImagePickerPlatform.instance = platform;
      }
      expect(await fake.output.exists(), isFalse);
      final dir = Directory(
        '${(await getApplicationSupportDirectory()).path}/visit-evidence',
      );
      final stored = dir.listSync().whereType<File>().single;
      final data = await stored.readAsBytes();
      final source = await rootBundle.load('assets/mark.png');
      expect(data.length, source.lengthInBytes + 28);
      expect(
        data.take(8),
        isNot(orderedEquals([137, 80, 78, 71, 13, 10, 26, 10])),
      );
      await waitFor(find.text('Encrypted · awaiting upload'));
      expect(seen, isNot(contains('P147')));
      expect((await http.post(inbox.resolve('/field'))).statusCode, 200);
      restored.disconnected = false;
      final sync = find.byTooltip('Sync saved work');
      await Scrollable.ensureVisible(tester.element(sync), alignment: 0.5);
      await tester.pumpAndSettle();
      await tester.tap(sync);
      await waitFor(find.textContaining('Unable to confirm the result.'));
      await waitFor(find.text('Awaiting upload · 1 pending'));
      expect(restored.attachments, 1);
      expect(await stored.exists(), isFalse);
      final starts = restored.mediaStarts;
      await Scrollable.ensureVisible(tester.element(sync), alignment: 0.5);
      await tester.pumpAndSettle();
      await tester.tap(sync);
      await waitFor(find.text('Confirmed · 0 pending'));
      expect(restored.attachments, 2);
      expect(restored.mediaStarts, starts);
      expect(seen, contains('P147'));
      // A second signed session pauses this task while this phone is offline.
      await openVisit();
      await tap('Save for offline work');
      await waitFor(find.text('Saved on this device'));
      await tester.pageBack();
      await waitFor(find.text('Saved locally · 0 pending'));
      restored.disconnected = true;
      await tap(visit);
      await tap('Entrance gate');
      // A saved response already has a value. Its floating label is
      // outside the dropdown's hit region, so open the control itself.
      final outcome = find.ancestor(
        of: find.text('Outcome'),
        matching: find.byType(DropdownButtonFormField<String>),
      );
      await waitFor(outcome);
      await Scrollable.ensureVisible(tester.element(outcome), alignment: 0.5);
      await tester.pumpAndSettle();
      await tester.tap(outcome);
      await tester.pumpAndSettle();
      await tap('OBSERVATION', last: true);
      const note = 'The gate was locked during the second visit.';
      await fill('Notes', note);
      await tap('Save observation');
      await waitFor(find.text('Awaiting upload · 1 pending'));
      expect((await http.post(inbox.resolve('/pause-visit'))).statusCode, 204);
      restored.disconnected = false;
      await Scrollable.ensureVisible(tester.element(sync), alignment: 0.5);
      await tester.pumpAndSettle();
      await tester.tap(sync);
      const issue = 'Requires reconciliation · 1 pending';
      await waitFor(find.text(issue));
      await tap('Inbox');
      const stale = 'Inspection response · Version stale';
      await scroll(stale);
      expect(seen, contains('P235'));
      await tap(stale);
      await waitFor(find.text(note));
      await Scrollable.ensureVisible(
        tester.element(find.text(note)),
        alignment: 0.48,
      );
      await tester.pumpAndSettle();
      expect((await http.post(inbox.resolve('/issue'))).statusCode, 200);
      await tap('Review current task');
      await waitFor(find.text('Inspection · Blocked'));
      await tap('Unblock task');
      final readsBeforeResume = restored.conflictReads;
      await read('Confirm', 'P088');
      // The response can arrive while the task route is still on top.
      await waitFor(find.text('Inbox').hitTestable());
      expect(find.text('Task details'), findsNothing);
      await top();
      await scroll(stale);
      expect(restored.conflictReads, greaterThan(readsBeforeResume));
      await tap(stale);
      await waitFor(find.text(note));
      const discard = 'Discard local change';
      await tap(discard);
      await fill(
        'Details',
        'Checked the original observations. The visit has resumed.',
      );
      await commit(discard, 'P236');
      await tap('Work');
      await waitFor(find.text(issue));
      await tap(issue);
      await tap('Discard pending work');
      await tap('Discard');
      expect(find.text(issue), findsNothing);
      await openVisit();
      await tap('Start task');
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
