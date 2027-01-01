import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/media.dart';
import 'package:property_manager/generated.dart';
import 'package:property_manager/gateway.dart';

void main() {
  test('Evidence readback must name the exact engagement, item and file', () {
    final expected = {
      'id': 'item',
      'mandate_id': 'case',
      'media_id': 'file',
      'state': 'PROVIDED',
      'sha256': 'a' * 64,
      'size_bytes': 1234,
    };
    bool valid(Json data) => confirmedEvidence(
      P197Result(data),
      'item',
      'case',
      'file',
      'a' * 64,
      1234,
    );
    expect(valid(expected), isTrue);
    for (final key in expected.keys) {
      expect(
        valid({...expected, key: key == 'size_bytes' ? 123 : 'other'}),
        isFalse,
      );
    }
  });
  test(
    'quote instructions retain the selected local day and enforce deliverable limits',
    () {
      const offer = P287Result({
        'id': 'p',
        'service': 'SURVEY',
        'published_version': 1,
        'accepting': true,
        'jurisdictions': ['NG'],
      });
      Json send(String items) => quoteInput(
        offer,
        offer,
        'Ada Ellis',
        'NG',
        'NGN',
        'Condition survey',
        'Inspect water damage',
        outputs: items,
        confidential: true,
        deadline: DateTime(2027, 3, 7),
      ).data;
      final r = send('  Survey  \n\nEstimate\r\n');
      expect(r['deliverables'], ['Survey', 'Estimate']);
      expect(r['deadline'], '2027-03-07');
      expect(r['confidential'], true);
      expect(() => send('A' * 201), throwsA(isA<GatewayError>()));
      expect(() => send('A\n' * 31), throwsA(isA<GatewayError>()));
      expect(send('A' * 200)['deliverables'], hasLength(1));
    },
  );
  testWidgets(
    'quote review separates expenses, cancellation and missed visit terms',
    (t) async {
      await t.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: ProfessionalQuoteTerms(
                P221ResultQuotesItem({
                  'expense_cap_minor': 12500,
                  'currency': 'NGN',
                  'no_show_fee_minor': 1000,
                  'lines': [
                    {'description': 'Title research', 'amount_minor': 10500},
                  ],
                  'deliverables': ['Certified extract'],
                  'exclusions': 'No site visit',
                  'cancellation_terms': 'One day notice',
                }),
              ),
            ),
          ),
        ),
      );
      expect(find.text('Certified extract'), findsOneWidget);
      expect(find.text('No site visit'), findsNothing);
      await t.tap(find.text('Scope, expenses and cancellation'));
      await t.pumpAndSettle();
      expect(find.textContaining('One day notice'), findsOneWidget);
      expect(find.textContaining('Missed appointment fee'), findsOneWidget);
      expect(find.textContaining('10.00'), findsOneWidget);
      expect(t.takeException(), isNull);
    },
  );

  test('a professional quote omits authority and needs a current offering', () {
    final data = <String, dynamic>{
      'id': 't',
      'service': 'SURVEY',
      'jurisdictions': ['NG-LA'],
      'accepting': true,
      'published_version': 1,
      'authority_reference': 'foreign',
    };
    P220Body ask(Json changes) => quoteInput(
      P287Result(data),
      P287Result({...data, ...changes}),
      'Ada Ellis',
      'NG-LA',
      'NGN',
      'Condition survey',
      'Inspect water damage',
    );
    expect(
      ask({}).data.keys,
      unorderedEquals([
        'offering_id',
        'service',
        'requester_name',
        'jurisdiction',
        'currency',
        'purpose',
        'scope',
      ]),
    );
    for (final c in [
      {'published_version': 2},
      {'service': 'OTHER'},
      {'accepting': false},
      {'id': 'z'},
      {
        'jurisdictions': ['NG-AB'],
      },
    ]) {
      expect(() => ask(c), throwsA(isA<GatewayError>()));
    }
  });
  test('only current intact signed reports can be acknowledged', () {
    final facts = {
      'current': true,
      'signatures_valid': true,
      'manifest_intact': true,
      'content_intact': true,
    };
    bool accepts(Json facts) => verifiedCopy(
      P215Result({
        'manifest_digest': 'd',
        'state': 'SIGNED',
        'integrity': facts,
      }),
    );
    expect(accepts(facts), isTrue);
    for (final key in facts.keys) {
      expect(accepts({...facts, key: false}), isFalse);
    }
  });
}
