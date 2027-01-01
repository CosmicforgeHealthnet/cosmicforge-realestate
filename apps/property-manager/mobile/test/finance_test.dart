import 'package:flutter_test/flutter_test.dart';
import 'package:flutter/material.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  test(
    'Payout confirmation requires matching immutable terms and a current readback',
    () {
      final terms = <String, dynamic>{
        'id': 'request',
        'version': 1,
        'state': 'PENDING_APPROVAL',
        'amount_minor': 12000,
        'obligation_id': 'fee',
        'line_id': 'allocation',
        'beneficiary_id': 'wallet',
        'currency': 'NGN',
      };
      bool check(Map<String, dynamic> change, {bool more = false}) =>
          matchesPayout(
            P165Result(terms),
            P164Result({
              'has_more': more,
              'items': [
                {...terms, ...change},
              ],
            }),
            fee: 'fee',
            beneficiary: 'wallet',
            line: 'allocation',
            amount: 12000,
            currency: 'NGN',
          );
      expect(check({}), isTrue);
      expect(check({'version': 2, 'state': 'APPROVED'}), isTrue);
      expect(check({}, more: true), isFalse);
      for (final field in terms.keys) {
        expect(
          check({field: terms[field] is int ? 0 : 'other'}),
          isFalse,
          reason: field,
        );
      }
    },
  );

  test(
    'uncertain, mismatched and reversed payouts keep their original reference',
    () {
      String note(String state, [String? reason]) => payoutUpdate(
        P164ResultItemsItem({
          'id': 'audit-ref',
          'state': state,
          'reason_code': reason,
        }),
      );
      for (final state in [
        'PENDING_READBACK',
        'REVERSED',
        'FAILED',
        'REJECTED',
        'PROCESSING',
        'INITIATED',
        'APPROVED',
        'PENDING_APPROVAL',
      ]) {
        expect(note(state), contains('audit-ref'));
        expect(note(state), isNot(contains('Payment confirmed')));
      }
      expect(
        note('PENDING_READBACK', 'PAYMENT_CONTEXT_MISMATCH'),
        contains('Do not submit again'),
      );
      expect(note('REVERSED'), contains('Payment reversed'));
      expect(note('PAID'), contains('Payment confirmed'));
    },
  );
  test(
    'signed fee calculations preserve quantities and scale every minor amount',
    () {
      for (final suffix in ['', ' minor units']) {
        expect(
          priceFormula('500 + 2 × 100 = 700 NGN$suffix', 'NGN'),
          'NGN 5.00 + 2 × NGN 1.00 = NGN 7.00',
        );
      }
      expect(
        priceFormula(
          '50 bp × rent, minimum 100, cap 200 NGN minor units',
          'NGN',
        ),
        '50 bp × rent, minimum NGN 1.00, cap NGN 2.00',
      );
      expect(priceFormula('1 × 100 = 100 USD', 'NGN'), 'Currency mismatch');
      expect(priceFormula('2 × 5 = 10 JPY', 'JPY'), '2 × JPY 5 = JPY 10');
    },
  );
  test('single day statements do not cross UTC date or month boundaries', () {
    final end = DateTime(2028, 2, 29);
    expect(statementDates(DateTimeRange(start: end, end: end)), {
      'from': '2028-02-29T00:00:00.000Z',
      'to': '2028-02-29T23:59:59.000Z',
    });
  });
  test('formats minor units without floating point loss', () {
    expect(minorAmount(1001, 'USD'), 'USD 10.01');
    expect(minorAmount(-1, 'KWD'), 'KWD -0.001');
    expect(minorAmount(1245, 'JPY'), 'JPY 1,245');
    expect(minorAmount(9007199254740993, 'NGN'), 'NGN 90,071,992,547,409.93');
  });
  test('never offers unconfirmed, paid or already reserved funds', () {
    final data = <String, dynamic>{
      'line_id': 'abc',
      'line_state': 'RELEASED',
      'net_minor': 1080,
      'reserved_minor': 200,
      'paid_minor': 100,
      'released_minor': 1000,
    };
    int? inspect(Json changes) =>
        payoutAvailable(P072ResultObligationCollection({...data, ...changes}));
    expect(inspect({}), 800);
    for (final key in data.keys) {
      expect(inspect({key: null}), isNull);
    }
    expect(inspect({'line_state': 'PAID_OUT'}), 0);
    expect(inspect({'line_state': 'DISPUTED'}), isNull);
    expect(inspect({'paid_minor': 250}), isNull);
    expect(inspect({'net_minor': 900}), isNull);
  });
}
