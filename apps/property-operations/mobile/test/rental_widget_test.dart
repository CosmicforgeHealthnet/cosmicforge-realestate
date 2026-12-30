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
  final RentalApplication application;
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
      'rental review requires explicit confirmation in ${theme.name}',
      (tester) async {
        tester.view.physicalSize = const Size(390, 844);
        tester.view.devicePixelRatio = 1;
        addTearDown(tester.view.resetPhysicalSize);
        addTearDown(tester.view.resetDevicePixelRatio);
        const id = '0193bc5e-f780-7000-8000-000000000001';
        final item = RentalApplication({
          'id': id,
          'listing_id': '0193bc5e-f780-7000-8000-000000000002',
          'property_id': '0193bc5e-f780-7000-8000-000000000003',
          'customer_ref_id': id,
          'created_at': '2026-12-01T10:00:00Z',
          'status': 'UNDER_REVIEW',
          'version': 2,
          'allowed_next_statuses': [
            'APPROVED',
            'CONDITIONAL',
            'DECLINED',
            'INFO_REQUESTED',
          ],
          'term_months': 12,
          'occupants': 2,
          'has_pets': false,
          'desired_move_in': '2030-01-01',
          'participants': [
            {
              'id': id,
              'display_name': 'Tomi Adebayo',
              'role': 'PRIMARY',
              'identity_verification_linked': true,
            },
          ],
          'screening_policy': {
            'version_no': 1,
            'criteria': [
              {'type': 'MAX_OCCUPANTS', 'int_value': 3},
            ],
          },
          'screening_results': [],
          'decisions': [],
          'evidence': [],
          'offers': [],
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
                  tool: OwnerTool.applications,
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
        expect(find.text('Start review'), findsNothing);
        final folder = Platform.environment['OWNESTO_FLUTTER_EVIDENCE'];
        if (folder != null) {
          await tester.runAsync(() async {
            final boundary =
                frame.currentContext!.findRenderObject()!
                    as RenderRepaintBoundary;
            final image = await boundary.toImage(pixelRatio: 2);
            final data = await image.toByteData(format: ui.ImageByteFormat.png);
            await File(
              '$folder/flutter-rental-${theme.name}.png',
            ).writeAsBytes(data!.buffer.asUint8List());
            image.dispose();
          });
        }
        await tester.ensureVisible(find.text('Your decision'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('Your decision'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('Approved').last);
        await tester.pumpAndSettle();
        final button = find.widgetWithText(FilledButton, 'Record decision');
        await tester.ensureVisible(button);
        await tester.pumpAndSettle();
        expect(tester.widget<FilledButton>(button).onPressed, isNull);
        await tester.tap(find.byType(CheckboxListTile));
        await tester.pumpAndSettle();
        expect(tester.widget<FilledButton>(button).onPressed, isNotNull);
        expect(fake.count, 2);
        expect(tester.takeException(), isNull);
      },
    );
  }
}
