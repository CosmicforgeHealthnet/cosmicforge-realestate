import 'dart:io';
import 'dart:ui' as ui;

import 'package:cosmicforge_property_operations/src/ownesto_theme.dart';
import 'package:cosmicforge_property_operations/src/passwordless_entry.dart';
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  final output = Platform.environment['OWNESTO_FLUTTER_EVIDENCE'];

  testWidgets('Capture the Flutter welcome in light and dark', (tester) async {
    await tester.runAsync(() async {
      final fonts = FontLoader('Ownesto DM Sans');
      fonts.addFont(
        rootBundle.load('assets/brand/Fonts/dm-sans/DMSans_400Regular.ttf'),
      );
      fonts.addFont(
        rootBundle.load('assets/brand/Fonts/dm-sans/DMSans_700Bold.ttf'),
      );
      await fonts.load();
    });
    tester.view.physicalSize = const Size(390, 844);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    for (final brightness in Brightness.values) {
      final imageKey = GlobalKey();
      await tester.pumpWidget(
        RepaintBoundary(
          key: imageKey,
          child: MaterialApp(
            debugShowCheckedModeBanner: false,
            theme: ownestoTheme(brightness),
            home: Scaffold(
              appBar: AppBar(title: const OwnestoLogo()),
              body: PasswordlessEntry(
                request: (_, _) async =>
                    throw StateError('Review capture has no gateway'),
                onAuthenticated: (_) async {},
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.runAsync(() async {
        final logo = brightness == Brightness.dark ? 'Reverse' : 'Primary';
        await precacheImage(
          AssetImage('assets/brand/Logos/$logo.png'),
          tester.element(find.byType(Scaffold)),
        );
      });
      await tester.pumpAndSettle();
      expect(find.text('Sign in to Ownesto'), findsOneWidget);
      await tester.runAsync(() async {
        final boundary =
            imageKey.currentContext!.findRenderObject()!
                as RenderRepaintBoundary;
        final image = await boundary.toImage();
        try {
          final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
          await Directory(output!).create(recursive: true);
          await File(
            '$output/flutter-${brightness.name}-welcome.png',
          ).writeAsBytes(bytes!.buffer.asUint8List());
        } finally {
          image.dispose();
        }
      });
    }
  }, skip: output == null);
}
