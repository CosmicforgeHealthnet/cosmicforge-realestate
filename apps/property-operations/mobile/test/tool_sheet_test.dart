import 'package:cosmicforge_property_operations/src/tools.dart';
import 'package:cosmicforge_property_operations/src/tool_sheet.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  testWidgets(
    'filters stale pins against current capabilities and persists pins by workspace',
    (tester) async {
      SharedPreferences.setMockInitialValues({
        'staff.tools.pins': <String>['team', 'stays'],
        'owner.tools.pins': <String>['reports'],
      });
      final store = await SharedPreferences.getInstance();
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: ToolSheet(
              prefix: 'staff',
              store: store,
              enabled: const [
                WorkspaceTool.portfolio,
                WorkspaceTool.professionals,
                WorkspaceTool.settings,
              ],
            ),
          ),
        ),
      );
      expect(find.text('Team and access'), findsNothing);
      expect(find.text('Short lets'), findsNothing);
      await tester.enterText(find.byType(TextField), 'valuation');
      await tester.pump();
      expect(find.text('Portfolio'), findsNothing);
      expect(find.text('Professionals'), findsOneWidget);
      await tester.tap(find.byTooltip('Pin Professionals'));
      await tester.pumpAndSettle();
      expect(find.byTooltip('Unpin Professionals'), findsOneWidget);
      expect(
        store.getStringList('staff.tools.pins'),
        contains('professionals'),
      );
      expect(store.getStringList('owner.tools.pins'), ['reports']);
      await tester.enterText(find.byType(TextField), 'employee');
      await tester.pump();
      expect(find.text('No tools match. Try another word.'), findsOneWidget);
    },
  );
}
