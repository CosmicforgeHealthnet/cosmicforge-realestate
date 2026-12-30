import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/gateway.dart';

void main() {
  testWidgets(
    'screening shows policy thresholds and both sources of assessment',
    (t) async {
      await t.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: ScreeningHistory({
              'occupants': 2,
              'screening_policy': {
                'version_no': 2,
                'criteria': [
                  {'type': 'MIN_INCOME_MULTIPLE', 'int_value': 25000},
                  {'type': 'MAX_OCCUPANTS', 'int_value': 3},
                ],
              },
              'screening_results': [
                {
                  'criterion': 'MAX_OCCUPANTS',
                  'outcome': 'MET',
                  'source': 'AUTOMATED_FLAG',
                },
                {
                  'criterion': 'MAX_OCCUPANTS',
                  'outcome': 'MET',
                  'source': 'OWNER_ASSESSED',
                },
              ],
            }),
          ),
        ),
      );
      expect(find.text('2.5 × monthly rent'), findsOneWidget);
      expect(find.text('Met · Automated flag'), findsOneWidget);
      expect(find.text('Met · Owner assessed'), findsOneWidget);
    },
  );
  test('decisions follow the source, state and available transitions', () {
    final owner = {
      'id': 'one',
      'allowed_next_statuses': [
        'APPROVED',
        'DECLINED',
        'CONDITIONAL',
        'APPEAL',
      ],
    };
    expect(applicationDecisions(owner, true), [
      'APPROVED',
      'CONDITIONAL',
      'DECLINED',
    ]);
    expect(applicationDecisions({'state': 'SUBMITTED'}, false), ['REJECT']);
    expect(applicationDecisions({'state': 'SCREENING'}, false), [
      'APPROVE',
      'REJECT',
    ]);
    expect(applicationDecisions({'state': 'REJECTED'}, false), isEmpty);
    expect(
      () => applicationDecision(owner, true, 'REJECTED', {}),
      throwsA(isA<GatewayError>()),
    );
    expect(
      () => applicationDecision(owner, true, 'DECLINED', {}),
      throwsA(isA<GatewayError>()),
    );
    expect(
      applicationDecision(owner, true, 'DECLINED', {
        'reason': 'OCCUPANCY_LIMIT',
        'explanation': 'Exceeds policy maximum',
      })['reason_codes'],
      ['OCCUPANCY_LIMIT'],
    );
    expect(
      applicationDecision(owner, true, 'CONDITIONAL', {
        'condition': 'Confirm start date',
      })['conditions'],
      ['Confirm start date'],
    );
  });
}
