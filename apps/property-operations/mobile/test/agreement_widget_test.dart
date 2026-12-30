import 'dart:io';
import 'dart:ui' as ui;
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:cosmicforge_property_operations/src/ownesto_theme.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/owner_operations.dart';

class _ReviewSession extends Fake implements SessionController {
  _ReviewSession(this.application);
  final LeaseAgreement application;
  int count = 0;
  @override
  Workspace? get current => null;
  @override
  Future<void> waitUntilIdle() async {}
  @override
  Future<T?> workspaceRequest<T>(Future<T> Function(Session) action) async {
    count++;
    if (count == 1) {
      return (rows: <OperationRecord>[application], next: null as String?) as T;
    }
    return application as T;
  }
}

void main() {
  setUpAll(() async {
    await (FontLoader(
      'MaterialIcons',
    )..addFont(rootBundle.load('fonts/MaterialIcons-Regular.otf'))).load();
    await (FontLoader('Ownesto DM Sans')
          ..addFont(
            rootBundle.load('assets/brand/Fonts/dm-sans/DMSans_400Regular.ttf'),
          )
          ..addFont(
            rootBundle.load('assets/brand/Fonts/dm-sans/DMSans_700Bold.ttf'),
          ))
        .load();
    await (FontLoader('Ownesto Fraunces')..addFont(
          rootBundle.load('assets/brand/Fonts/fraunces/Fraunces_700Bold.ttf'),
        ))
        .load();
  });
  for (final theme in Brightness.values) {
    testWidgets(
      'agreement activation requires tenant confirmation in ${theme.name}',
      (tester) async {
        tester.view.physicalSize = const Size(390, 844);
        tester.view.devicePixelRatio = 1;
        addTearDown(tester.view.resetPhysicalSize);
        addTearDown(tester.view.resetDevicePixelRatio);
        const id = '0193bc5e-f780-7000-8000-000000000001';
        final item = LeaseAgreement({
          'id': id,
          'property_id': '0193bc5e-f780-7000-8000-000000000003',
          'agreement_kind': 'RESIDENTIAL_LEASE',
          'signing_method': 'OFFLINE',
          'status': 'SIGNING',
          'version': 4,
          'current_version': {
            'version_no': 2,
            'terms': {
              'start_date': '2027-01-01',
              'term_months': 12,
              'due_day': 1,
              'frequency': 'MONTHLY',
              'currency': 'NGN',
              'rent_minor': 24000000,
              'rent_collection': 'PLATFORM',
              'deposit_handling': 'OFF_PLATFORM',
              'deposit_minor': 60000000,
            },
          },
          'participants': [
            {
              'id': id,
              'role': 'OWNER',
              'party_domain': 'individual-owner',
              'display_name': 'Ada Okeke',
              'sign_required': true,
            },
            {
              'id': '0193bc5e-f780-7000-8000-000000000002',
              'role': 'TENANT',
              'party_domain': 'marketplace',
              'display_name': 'Tomi Adebayo',
              'sign_required': true,
            },
          ],
          'signatures': [
            {'participant_id': id, 'status': 'SIGNED'},
            {
              'participant_id': '0193bc5e-f780-7000-8000-000000000002',
              'status': 'AWAITING_CONFIRMATION',
            },
          ],
        });
        final fake = _ReviewSession(item);
        final gateway = Gateway('http://127.0.0.1:38091');
        addTearDown(gateway.close);
        final frame = GlobalKey();
        await tester.pumpWidget(
          RepaintBoundary(
            key: frame,
            child: MaterialApp(
              debugShowCheckedModeBanner: false,
              theme: ownestoTheme(theme),
              home: Scaffold(
                appBar: AppBar(title: const OwnestoLogo()),
                body: OwnerOperations(
                  tool: OwnerTool.agreements,
                  api: gateway,
                  session: fake,
                  picking: (_) {},
                ),
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();
        await tester.runAsync(() async {
          final ctx = tester.element(find.byType(OwnestoLogo));
          final path = theme == Brightness.dark ? 'Reverse' : 'Primary';
          await precacheImage(AssetImage('assets/brand/Logos/$path.png'), ctx);
        });
        await tester.pumpAndSettle();
        await tester.tap(find.text('Tomi Adebayo'));
        await tester.pumpAndSettle();
        expect(fake.count, 2);
        final folder = Platform.environment['OWNESTO_FLUTTER_EVIDENCE'];
        if (folder != null) {
          await tester.runAsync(() async {
            final boundary =
                frame.currentContext!.findRenderObject()!
                    as RenderRepaintBoundary;
            final image = await boundary.toImage(pixelRatio: 2);
            final data = await image.toByteData(format: ui.ImageByteFormat.png);
            await File(
              '$folder/flutter-lease-${theme.name}.png',
            ).writeAsBytes(data!.buffer.asUint8List());
            image.dispose();
          });
        }
        expect(item.permits(AgreementAction.activate), isFalse);
        expect(find.textContaining('Waiting for this signer'), findsOneWidget);
        expect(find.text('Activate agreement'), findsNothing);
        expect(find.text('NGN 240,000.00'), findsOneWidget);
        expect(tester.takeException(), isNull);
      },
    );
  }
  test(
    'lease currency precision rejects excess fractions and lossy values',
    () {
      expect(leaseMinor('1.10', 'NGN'), 110);
      expect(leaseMinor('0.009', 'NGN'), isNull);
      expect(leaseMinor('1.009', 'KWD'), 1009);
      expect(leaseMinor('1.0', 'JPY'), isNull);
      expect(leaseMinor('9007199254740992', 'JPY'), isNull);
    },
  );
}
