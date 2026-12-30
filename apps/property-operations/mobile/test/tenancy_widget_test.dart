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
  final OwnerTenancy application;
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
    if (count == 3) {
      return HeldDeposit({
            'id': '0193bc5e-f780-7000-8000-000000000005',
            'amount_minor': 40000000,
            'currency': 'NGN',
            'status': 'HELD',
            'funded_minor': 40000000,
            'disputed_minor': 0,
            'deduction_total_minor': 0,
            'released_minor': 0,
            'release_due_days': 14,
          }, application)
          as T;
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
      'tenancy deposit funding does not enable settlement before inspection in ${theme.name}',
      (tester) async {
        tester.view.physicalSize = const Size(390, 844);
        tester.view.devicePixelRatio = 1;
        addTearDown(tester.view.resetPhysicalSize);
        addTearDown(tester.view.resetDevicePixelRatio);
        const id = '0193bc5e-f780-7000-8000-000000000001';
        final item = OwnerTenancy({
          'id': id,
          'property_id': '0193bc5e-f780-7000-8000-000000000003',
          'agreement_id': '0193bc5e-f780-7000-8000-000000000004',
          'tenant_display_name': 'Imani Bello',
          'status': 'ACTIVE',
          'start_date': '2026-02-01',
          'end_date': '2027-01-31',
          'frequency': 'MONTHLY',
          'currency': 'NGN',
          'rent_minor': 24000000,
          'recurring_fees_minor': 0,
          'rent_collection': 'PLATFORM',
          'deposit_handling': 'PLATFORM',
          'outstanding': {'outstanding_minor': 4000000, 'open_obligations': 1},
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
                  tool: OwnerTool.leases,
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
        await tester.tap(find.text('Imani Bello'));
        await tester.pumpAndSettle();
        expect(fake.count, 2);
        await tester.ensureVisible(find.text('Deposit'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('Deposit'));
        await tester.pumpAndSettle();
        expect(fake.count, 3);
        await tester.ensureVisible(find.text('Handover & term'));
        await tester.pumpAndSettle();

        final folder = Platform.environment['OWNESTO_FLUTTER_EVIDENCE'];
        if (folder != null) {
          await tester.runAsync(() async {
            final boundary =
                frame.currentContext!.findRenderObject()!
                    as RenderRepaintBoundary;
            final image = await boundary.toImage(pixelRatio: 2);
            final data = await image.toByteData(format: ui.ImageByteFormat.png);
            await File(
              '$folder/flutter-tenancy-${theme.name}.png',
            ).writeAsBytes(data!.buffer.asUint8List());
            image.dispose();
          });
        }
        expect(find.text('Funding confirmed'), findsOneWidget);
        expect(find.text('Propose settlement'), findsNothing);
        expect(find.text('NGN 400,000.00'), findsNWidgets(2));
        expect(tester.takeException(), isNull);
      },
    );
  }
}
