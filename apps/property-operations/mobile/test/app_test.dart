import 'package:cosmicforge_owner/app/owner_app.dart';
import 'package:cosmicforge_owner/core/router/owner_router.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:cosmicforge_property_operations/main_review.dart';
import 'package:cosmicforge_property_operations/src/app.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/typefaces.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/fake_api.dart';
import 'support/staff_api.dart';

void size(WidgetTester tester) {
  tester.view.physicalSize = const Size(390, 844);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
}

Future<void> choose(WidgetTester tester, Finder item) async {
  await tester.ensureVisible(item);
  await tester.pumpAndSettle();
  await tester.tap(item);
  await tester.pumpAndSettle();
}

Future<void> login(WidgetTester tester, FakeApi api) async {
  size(tester);
  await tester.pumpWidget(PropertyApp(api: api));
  expect(
    tester.widget<FilledButton>(find.byType(FilledButton)).onPressed,
    isNull,
  );
  await choose(tester, find.byType(DropdownButtonFormField<Origin>));
  await choose(tester, find.text('Individual Owner').last);
  await tester.enterText(find.byType(TextField).first, 'test@example.invalid');
  await tester.enterText(find.byType(TextField).last, 'synthetic');
  await choose(tester, find.text('Continue'));
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUpAll(() async {
    await loadTypefaces();
    await (FontLoader(
      'MaterialIcons',
    )..addFont(rootBundle.load('fonts/MaterialIcons-Regular.otf'))).load();
  });
  testWidgets(
    'Individual properties, switching to Business, dedicated role screen and logout',
    (tester) async {
      await login(tester, FakeApi());
      expect(find.text('Choose a workspace'), findsOneWidget);
      await choose(tester, find.text('Personal portfolio'));
      expect(find.text('My portfolio'), findsOneWidget);
      expect(find.text('Organisation'), findsNothing);
      await choose(tester, find.text('Properties'));
      await choose(tester, find.text(home));
      expect(find.text('Property record'), findsOneWidget);
      await choose(tester, find.text('View property details'));
      expect(find.text('Sample unit'), findsOneWidget);
      expect(find.text('Category and type'), findsOneWidget);
      expect(find.text('Property verification'), findsNothing);
      await choose(tester, find.byTooltip('Switch workspace'));
      expect(find.text('Sample unit'), findsNothing);
      expect(find.text(home), findsNothing);
      await choose(tester, find.text('Office portfolio'));
      expect(find.text('Business operations'), findsOneWidget);
      await choose(tester, find.text('Organisation'));
      expect(find.text('STAFF'), findsOneWidget);
      await choose(tester, find.byTooltip('Sign out'));
      expect(find.text('Sign in'), findsOneWidget);
      expect(find.text('Office portfolio'), findsNothing);
    },
  );
  testWidgets(
    'authentication challenge must complete before enrollment options appear',
    (tester) async {
      await login(tester, FakeApi()..challenge = true);
      expect(find.text('Choose a workspace'), findsNothing);
      await tester.enterText(find.byType(TextField), '000001');
      await choose(tester, find.text('Verify'));
      await choose(tester, find.text('Accept an invitation'));
      expect(find.text('Submit request'), findsNothing);
      expect(
        find.textContaining('No request has been submitted.'),
        findsOneWidget,
      );
      await choose(tester, find.text('Back to workspaces'));
      expect(find.text('Choose a workspace'), findsOneWidget);
    },
  );
  testWidgets(
    'offline read error exposes retry and resume requires new selection',
    (tester) async {
      final api = FakeApi();
      await login(tester, api);
      await choose(tester, find.text('Office portfolio'));
      api.readFailure = Problem.network;
      await choose(tester, find.text('Properties'));
      expect(find.text(Problem.network.message), findsOneWidget);
      await choose(tester, find.text('Refresh properties'));
      expect(find.text(office), findsOneWidget);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
      await tester.pumpAndSettle();
      expect(find.text(office), findsNothing);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
      api.listed = [workspace(personal)];
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pumpAndSettle();
      expect(find.text('Choose a workspace'), findsOneWidget);
      expect(find.text('Office portfolio'), findsNothing);
    },
  );
  testWidgets(
    'debug review loads the original fictional Owner dashboard and workflows',
    (tester) async {
      size(tester);
      final review = await tester.runAsync(OwnerReview.load);
      await tester.pumpWidget(review!);
      await tester.pumpAndSettle();
      expect(find.byType(PropertyApp), findsNothing);
      expect(find.text('Welcome back, Alex.'), findsOneWidget);
      await choose(tester, find.text('Properties').last);
      expect(find.text('Properties, units, land & assets'), findsOneWidget);
      final demo = find.byKey(const Key('record-demo-property-01'));
      await tester.scrollUntilVisible(
        demo,
        300,
        scrollable: find
            .byWidgetPredicate(
              (w) => w is Scrollable && w.axisDirection == AxisDirection.down,
            )
            .last,
      );
      await choose(tester, demo);
      expect(find.text('Sapphire Court · Demo'), findsWidgets);
      await choose(tester, find.byTooltip('Back'));
      final state = ProviderScope.containerOf(
        tester.element(find.byType(OwnerApp)),
        listen: false,
      );
      expect(
        state.read(routerProvider).routeInformationProvider.value.uri.path,
        '/workspace/properties',
      );
      await choose(tester, find.text('More').last);
      await tester.enterText(find.byType(TextField), 'Insurance');
      await tester.pumpAndSettle();
      expect(find.text('Insurance & protection'), findsOneWidget);
    },
  );

  testWidgets(
    'secondary login consent is unchecked and never grants implicit access',
    (tester) async {
      final api = FakeApi();
      await login(tester, api);
      await choose(tester, find.text('Link my other sign-in'));
      expect(find.text('Verify your other sign-in'), findsOneWidget);
      expect(find.byType(DropdownButtonFormField<Origin>), findsNothing);
      await tester.enterText(
        find.byType(TextField).first,
        'other@example.invalid',
      );
      await tester.enterText(find.byType(TextField).last, 'synthetic');
      await choose(tester, find.text('Continue'));
      await choose(tester, find.text('Example organisation'));
      expect(find.text('Link these sign-ins?'), findsOneWidget);
      expect(
        tester.widget<FilledButton>(find.byType(FilledButton)).onPressed,
        isNull,
      );
      expect(api.links, 0);
      await choose(tester, find.byType(Checkbox));
      api.listed = [];
      await choose(tester, find.text('Confirm link'));
      expect(find.text('No active workspaces'), findsOneWidget);
      expect(api.links, 1);
      expect(api.exchanges, 1);
    },
  );

  testWidgets(
    'cancelling property import sends nothing and clears the typed ID',
    (tester) async {
      final api = FakeApi();
      await login(tester, api);
      await choose(tester, find.text('Personal portfolio'));
      await choose(tester, find.text('Properties'));
      await choose(tester, find.text('Import an existing property'));
      await tester.enterText(find.byType(TextField).first, office);
      await tester.pumpAndSettle();
      await choose(tester, find.text('Cancel'));
      expect(api.propertyImports, 0);
      expect(find.text(office), findsNothing);
      await choose(tester, find.text('Import an existing property'));
      expect(find.text(office), findsNothing);
    },
  );
  testWidgets(
    'invitation entry clears credentials and requires a new Business sign-in',
    (tester) async {
      size(tester);
      final api = StaffApi();
      await tester.pumpWidget(PropertyApp(api: api));
      await choose(tester, find.text('Accept an invitation'));
      await tester.enterText(find.byType(TextField).first, invitationCode);
      await tester.enterText(find.byType(TextField).at(1), 'Staff');
      await tester.enterText(find.byType(TextField).last, 'synthetic');
      await tester.pumpAndSettle();
      expect(
        tester.widget<FilledButton>(find.byType(FilledButton)).onPressed,
        isNull,
      );
      await choose(tester, find.byType(Checkbox));
      await choose(tester, find.text('Accept staff invitation'));
      expect(api.accepted, 1);
      expect(api.exchanges, 0);
      expect(find.text('Invitation accepted'), findsOneWidget);
      expect(find.byType(TextField), findsNothing);
      await choose(tester, find.text('Back to sign in'));
      expect(find.text('Choose a workspace'), findsNothing);
    },
  );
  testWidgets(
    'Business membership picker accepts an existing invitation without password replacement',
    (tester) async {
      size(tester);
      final api = StaffApi();
      await tester.pumpWidget(PropertyApp(api: api));
      await choose(tester, find.byType(DropdownButtonFormField<Origin>));
      await choose(tester, find.text(Origin.business.label).last);
      await tester.enterText(
        find.byType(TextField).first,
        'staff@fixture.invalid',
      );
      await tester.enterText(find.byType(TextField).last, 'synthetic');
      await choose(tester, find.text('Continue'));
      expect(find.text('Set up two-step sign-in'), findsOneWidget);
      await choose(tester, find.text('Accept an invitation'));
      expect(find.byType(TextField), findsOneWidget);
      await tester.enterText(find.byType(TextField), invitationCode);
      await choose(tester, find.byType(Checkbox));
      await choose(tester, find.text('Accept staff invitation'));
      expect(api.existingLogin, isTrue);
      expect(api.exchanges, 0);
      expect(find.text('Invitation accepted'), findsOneWidget);
    },
  );
  testWidgets(
    'first authenticator enrollment clears setup and recovery material before returning to login',
    (tester) async {
      size(tester);
      final api = StaffApi();
      await tester.pumpWidget(PropertyApp(api: api));
      await choose(tester, find.byType(DropdownButtonFormField<Origin>));
      await choose(tester, find.text(Origin.business.label).last);
      await tester.enterText(
        find.byType(TextField).first,
        'staff@fixture.invalid',
      );
      await tester.enterText(find.byType(TextField).last, 'synthetic');
      await choose(tester, find.text('Continue'));
      await choose(tester, find.text('Set up two-step sign-in'));
      await tester.enterText(find.byType(TextField), 'sample-password');
      await choose(tester, find.text('Get setup key'));
      expect(find.text('SYNTHETIC'), findsOneWidget);
      expect(find.text('sample-password'), findsNothing);
      await tester.enterText(find.byType(TextField), '000001');
      await choose(tester, find.text('Confirm code'));
      expect(find.text('SYNTHETIC'), findsNothing);
      expect(find.text('unused'), findsOneWidget);
      expect(
        tester.widget<FilledButton>(find.byType(FilledButton)).onPressed,
        isNull,
      );
      await choose(tester, find.byType(Checkbox));
      await choose(tester, find.text('Sign in again'));
      expect(find.text('unused'), findsNothing);
      expect(api.exchanges, 0);
      expect(find.text('Sign in'), findsOneWidget);
    },
  );
}
