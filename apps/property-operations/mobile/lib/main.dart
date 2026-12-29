import 'package:flutter/material.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'src/gateway.dart';
import 'src/ownesto_app.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  final preferences = await SharedPreferences.getInstance();
  runApp(
    OwnestoApp(
      preferences: preferences,
      gateway: Gateway(const String.fromEnvironment('PO_GATEWAY_URL')),
    ),
  );
}
