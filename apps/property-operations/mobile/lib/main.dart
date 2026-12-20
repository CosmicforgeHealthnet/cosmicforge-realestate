import 'package:flutter/material.dart';
import 'src/app.dart';
import 'src/gateway.dart';

import 'src/typefaces.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await loadTypefaces();
  runApp(
    PropertyApp(api: Gateway(const String.fromEnvironment('PO_GATEWAY_URL'))),
  );
}
