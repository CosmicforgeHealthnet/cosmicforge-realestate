import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  final progress = <String, dynamic>{
    'version': 1,
    'revision': 12,
    'status': 'ACTIVE',
    'position': 'registration',
    'completed': ['firm'],
    'skipped': ['registration'],
    'modules': ['firm'],
    'hints': true,
  };
  test(
    'verified steps replace skip markers and replay preserves version control',
    () {
      final state = guideChange(
        P269Result(progress),
        'registration',
        'profile',
        'ACTIVE',
        verified: true,
      );
      expect(state['skipped'], isEmpty);
      expect(state['completed'], ['firm', 'registration']);
      expect(state['modules'], ['firm', 'registration']);
      final reset = guideChange(
        P269Result(state),
        'profile',
        'welcome',
        'ACTIVE',
        reset: true,
      );
      expect(reset['revision'], 12);
      expect(reset['completed'], isEmpty);
    },
  );
  test('guide respects membership and role capabilities', () {
    final scope = FirmScope(
      'f',
      const P098ResultItemsItem({
        'capabilities': ['inspection.perform', 'report.submit'],
      }),
    );
    final steps = guideLessons('STAFF', scope).map((s) => s.key);
    expect(steps, containsAll(['registration', 'inspection', 'report']));
    for (final denied in [
      'pricing',
      'kyb',
      'firm',
      'payout',
      'earnings',
      'team',
    ]) {
      expect(steps, isNot(contains(denied)));
    }
    expect(
      guideLessons('COMPANY_REPRESENTATIVE', null).map((s) => s.key),
      contains('firm'),
    );
  });
  testWidgets('registration cannot be checked off before verified readback', (
    tester,
  ) async {
    Lesson? target;
    bool verified = false;
    final writes = <Json>[];
    final sdk = ManagerClient((ref, {body, query, path, key}) async {
      if (ref == 'P269') return progress;
      if (ref == 'P142') {
        return {
          'id': 'user',
          'status': 'ACTIVE',
          if (verified) 'email_verified_at': '2027-01-01T00:00:00Z',
        };
      }
      expect(ref, 'P270');
      writes.add(body!);
      return {...body, 'revision': 13};
    });
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SingleChildScrollView(
            child: GuideCard(
              sdk,
              const P142Result({
                'id': 'user',
                'account_type': 'INDEPENDENT_MANAGER',
              }),
              null,
              4,
              true,
              (_) {},
              (_) {},
              locate: (s) => target = s,
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('Show me where'));
    expect(target?.key, 'registration');
    expect(writes, isEmpty);
    await tester.tap(find.text('Check progress'));
    await tester.pumpAndSettle();
    expect(writes, isEmpty);
    verified = true;
    await tester.tap(find.text('Check progress'));
    await tester.pumpAndSettle();
    expect(writes.single['completed'], contains('registration'));
    expect(writes.single['revision'], 12);
    expect(writes.single['skipped'], isEmpty);
  });
}
