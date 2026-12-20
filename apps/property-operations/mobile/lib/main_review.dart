/// Separate design-review entry. Never loaded by the network client.
library;

import 'dart:convert';

import 'package:cosmicforge_owner/app/owner_app.dart';
import 'package:cosmicforge_owner/core/mock/mock_owner_repository.dart';
import 'package:cosmicforge_owner/features/dashboard/dashboard_controller.dart';
import 'package:cosmicforge_owner/features/workspace/module_screen.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'src/typefaces.dart';

Future<void> main() async {
  if (!kDebugMode) {
    throw UnsupportedError(
      'Review the fictional Owner flows in debug mode only.',
    );
  }
  WidgetsFlutterBinding.ensureInitialized();
  await loadTypefaces();
  runApp(await OwnerReview.load());
}

class OwnerReview extends StatelessWidget {
  const OwnerReview._(this.fixtures);
  final Map<String, String> fixtures;

  static Future<OwnerReview> load() async {
    final files = <String, String>{};
    for (final name in [
      'modules',
      'workflows',
      'dashboard',
      'workspace-seed',
    ]) {
      files[name] = await rootBundle.loadString(
        'packages/cosmicforge_owner/assets/$name.json',
      );
    }
    return OwnerReview._(files);
  }

  @override
  Widget build(BuildContext context) {
    Future<String> read(String name) async => fixtures[name]!;
    return ProviderScope(
      overrides: [
        modulesProvider.overrideWith(
          (ref) async => (jsonDecode(await read('modules')) as List)
              .cast<Map<String, dynamic>>(),
        ),
        ownerRepositoryProvider.overrideWithValue(
          MockOwnerRepository(
            load: () => read('dashboard'),
            loadDefinition: () => read('workflows'),
            loadUniverse: () => read('workspace-seed'),
          ),
        ),
      ],
      child: const Directionality(
        textDirection: TextDirection.ltr,
        child: Banner(
          message: 'DEMO',
          location: BannerLocation.topEnd,
          child: OwnerApp(),
        ),
      ),
    );
  }
}
