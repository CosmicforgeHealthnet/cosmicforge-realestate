import 'package:flutter/material.dart';

import 'brand_palette.dart';

ThemeData ownestoTheme(Brightness brightness) {
  final tokens = brightness == Brightness.dark ? ownestoDark : ownestoLight;
  Color color(String name) => Color(tokens[name]!);
  final scheme = ColorScheme(
    brightness: brightness,
    primary: color('action'),
    onPrimary: color('onAction'),
    secondary: color('accent'),
    onSecondary: color('onAction'),
    error: color('danger'),
    onError: color('surface'),
    errorContainer: color('raised'),
    onErrorContainer: color('danger'),
    surface: color('surface'),
    onSurface: color('text'),
    surfaceContainerHighest: color('raised'),
    onSurfaceVariant: color('muted'),
    outline: color('border'),
  );
  final base = ThemeData(
    colorScheme: scheme,
    fontFamily: 'Ownesto DM Sans',
    useMaterial3: true,
    scaffoldBackgroundColor: color('canvas'),
    appBarTheme: AppBarTheme(backgroundColor: color('canvas')),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(minimumSize: const Size(48, 48)),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(minimumSize: const Size(48, 48)),
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: color('surface'),
      border: OutlineInputBorder(borderRadius: BorderRadius.circular(10)),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(10),
        borderSide: BorderSide(color: color('focus'), width: 2),
      ),
    ),
    cardTheme: CardThemeData(
      color: color('surface'),
      elevation: 0,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
    ),
  );
  return base.copyWith(
    textTheme: base.textTheme.copyWith(
      displaySmall: base.textTheme.displaySmall?.copyWith(
        fontFamily: 'Ownesto Fraunces',
        fontWeight: FontWeight.w700,
      ),
      headlineMedium: base.textTheme.headlineMedium?.copyWith(
        fontFamily: 'Ownesto Fraunces',
        fontWeight: FontWeight.w700,
      ),
    ),
  );
}

class OwnestoLogo extends StatelessWidget {
  const OwnestoLogo({super.key});

  @override
  Widget build(BuildContext context) {
    final artwork = Theme.of(context).brightness == Brightness.dark
        ? 'Reverse'
        : 'Primary';
    return Image.asset(
      'assets/brand/Logos/$artwork.png',
      width: 140,
      height: 34,
      fit: BoxFit.contain,
      semanticLabel: 'Ownesto',
    );
  }
}
