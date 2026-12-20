import 'package:flutter/services.dart';

/// The shared Owner theme uses the unqualified family names. Register aliases
/// for the already bundled dependency assets without copying the font files.
Future<void> loadTypefaces() async {
  for (final entry in const {
    'Inter': 'Inter.ttf',
    'Roboto': 'Roboto-Regular.ttf',
  }.entries) {
    final loader = FontLoader(entry.key)
      ..addFont(
        rootBundle.load(
          'packages/cosmicforge_owner/assets/fonts/${entry.value}',
        ),
      );
    await loader.load();
  }
}
