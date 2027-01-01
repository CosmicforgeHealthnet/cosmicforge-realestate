import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';

void main() {
  testWidgets('Payment observations stay distinct from deposit releases', (
    tester,
  ) async {
    Future<void> read(Map<String, dynamic> r) =>
        tester.pumpWidget(MaterialApp(home: Scaffold(body: SourceReceipt(r))));
    await read({
      'kind': 'DEPOSIT',
      'payment_readback': null,
      'currency': 'NGN',
      'settled_minor': 0,
    });
    expect(find.text('No payment update yet'), findsOneWidget);
    expect(find.text('Funded'), findsOneWidget);
    expect(find.text('Released'), findsNothing);
    await read({
      'kind': 'RENT',
      'payment_readback': 'CONFIRMED_PAID',
      'currency': 'NGN',
      'settled_minor': 5025,
    });
    expect(find.text('Confirmed paid'), findsOneWidget);
    expect(find.textContaining('50.25'), findsOneWidget);
    await read({
      'kind': 'DEPOSIT',
      'payment_readback': 'HELD',
      'currency': 'NGN',
      'settled_minor': 5025,
      'released_minor': 1010,
    });
    expect(find.text('Released'), findsOneWidget);
    expect(find.textContaining('10.10'), findsOneWidget);
    expect(find.text('Paid'), findsNothing);
  });

  testWidgets(
    'Land terms distinguish omitted from false and show development deadlines',
    (tester) async {
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: EstateTerms({
                'version_no': 2,
                'terms': {
                  'lease_type': 'GROUND_LEASE',
                  'restoration_required': true,
                  'sublease_allowed': false,
                  'environmental_restrictions': 'Retain the palms',
                  'access_rights': 'North road only',
                  'permitted_uses': ['Farming', 'Storage'],
                  'development_obligations': [
                    {
                      'description': 'Install perimeter drainage',
                      'deadline_months': 12,
                    },
                  ],
                  'evidence_media_ids': ['private-id'],
                },
              }),
            ),
          ),
        ),
      );
      for (final s in [
        'North road only',
        'Farming, Storage',
        'Ground lease',
        'Retain the palms',
        'Yes',
        'No',
        'Install perimeter drainage',
        'Within 12 months',
      ]) {
        expect(find.text(s), findsOneWidget);
      }
      expect(find.textContaining('private-id'), findsNothing);
      expect(find.text('Maximum lease in years'), findsNothing);
      expect(tester.takeException(), isNull);
    },
  );
  testWidgets('Commercial terms show shared liability and due dates', (
    tester,
  ) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(
          body: SingleChildScrollView(
            child: EstateTerms({
              'version_no': 1,
              'terms': {
                'fit_out_allowed': false,
                'service_charge_by': 'SHARED',
                'insurance_by': 'TENANT',
                'repairs_by': 'OWNER',
                'obligations': [
                  {
                    'description': 'Review extinguisher service',
                    'responsible': 'OWNER',
                    'first_due': '2027-06-01',
                    'recurrence_months': 6,
                  },
                ],
              },
            }),
          ),
        ),
      ),
    );
    for (final s in [
      'Tenant',
      'Shared',
      'Owner',
      'No',
      'Review extinguisher service',
      'Owner · First due 2027-06-01 · Every 6 months',
    ]) {
      expect(find.text(s), findsOneWidget);
    }
    expect(tester.takeException(), isNull);
  });
}
