import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const id = '0193bc5e-f780-7000-8000-000000000001',
      mandate = '0193bc5e-f780-7000-8000-000000000002',
      charge = '0193bc5e-f780-7000-8000-000000000003';
  final item = <String, dynamic>{
    'id': charge,
    'version': 1,
    'invoice_id': id,
    'mandate_id': mandate,
    'digest': 'a' * 64,
    'sequence': 1,
    'amount_minor': 5000000,
    'currency': 'NGN',
    'due_on': '2026-03-15T00:00:00Z',
    'component': 'MILESTONE',
    'state': 'PROPOSED',
    'label': 'Full amount',
    'net_minor': 0,
    'released_minor': 0,
    'reserved_minor': 0,
    'paid_out_minor': 0,
    'refunded_minor': 0,
  };
  final raw = <String, dynamic>{
    'id': id,
    'version': 2,
    'mandate_id': mandate,
    'digest': 'b' * 64,
    'number': 'TEST-040',
    'currency': 'NGN',
    'state': 'ISSUED',
    'total_minor': 5000000,
    'fee_minor': 5000000,
    'expense_minor': 0,
    'tax_minor': 250000,
    'credited_minor': 0,
    'issued_at': '2026-03-01T10:00:00Z',
    'lines': [
      {
        'description': 'Full valuation',
        'component': 'MILESTONE',
        'amount_minor': 5000000,
        'tax_minor': 250000,
      },
    ],
    'instalments': [
      {'amount_minor': 5000000, 'label': 'Full amount', 'due_on': '2026-03-15'},
    ],
    'charges': [item],
    'external_payments': [],
    'credit_notes': [],
    'refunds': [],
  };
  final i = IssuedInvoice(raw, mandate, detail: true);
  test(
    'Independent approval must match organisation, charge, digest, amount and currency',
    () {
      final c = i.charges.single;
      final operation = {
        'professional_charge_id': c.id,
        'digest': c.digest,
        'decision': 'APPROVE_PROFESSIONAL_CHARGE',
      };
      final context = {
        'operation': operation,
        'amount_minor': c.amount,
        'currency': 'NGN',
        'reason': 'Valuation due',
      };
      final snapshot = {
        'approval': {
          'id': id,
          'requester_id': mandate,
          'level': 1,
          'state': 'APPROVED',
          'deadline': '2035-09-10T00:00:00Z',
          'policy': {
            'action': 'COMMERCIAL_EXPENSE_APPROVAL',
            'levels': [
              {'count': 1},
            ],
          },
          'scope': {'kind': 'COMPANY', 'id': mandate},
        },
        'version': 2,
        'context': context,
      };
      expect(
        ChargeApproval(snapshot, c, mandate, detail: true).state,
        'APPROVED',
      );
      expect(
        () => ChargeApproval(snapshot, c, id, detail: true),
        throwsA(Problem.contract),
      );
      for (final edit in [
        {
          'operation': {...operation, 'digest': 'f' * 64},
        },
        {
          'operation': {...operation, 'professional_charge_id': id},
        },
        {'currency': 'USD'},
        {'amount_minor': 1},
      ]) {
        expect(
          () => ChargeApproval(
            {
              ...snapshot,
              'context': {...context, ...edit},
            },
            c,
            mandate,
            detail: true,
          ),
          throwsA(Problem.conflict),
        );
      }
    },
  );
  test(
    'Invoice validates totals and binds every charge and refund to its parent',
    () {
      expect(i.total, 5000000);
      for (final mutation in <Map<String, dynamic>>[
        {'total_minor': 5250000},
        {'mandate_id': id},
        {
          'charges': [
            {...item, 'currency': 'USD'},
          ],
        },
        {
          'charges': [
            {...item, 'invoice_id': charge},
          ],
        },
        {
          'charges': [
            {...item, 'digest': 'invalid'},
          ],
        },
        {
          'refunds': [
            {
              'id': charge,
              'charge_id': mandate,
              'currency': 'NGN',
              'state': 'PENDING',
              'amount_minor': 1,
              'checked_at': '2026-03-02T10:00:00Z',
            },
          ],
        },
      ]) {
        expect(
          () => IssuedInvoice({...raw, ...mutation}, mandate, detail: true),
          throwsA(Problem.contract),
        );
      }
    },
  );
  test(
    'Uncertain collections only expose status and dispute, and a disputed item cannot be approved',
    () {
      final c = i.charges.single;
      expect(c.allows(BillingChoice.approve), isTrue);
      expect(
        c.same(InvoiceCharge({...item, 'amount_minor': 5500000}, i)),
        isFalse,
      );
      expect(c.same(InvoiceCharge({...item, 'digest': 'c' * 64}, i)), isFalse);
      final blocked = InvoiceCharge({
        ...item,
        'disputed_at': '2026-03-02T10:00:00Z',
      }, i);
      expect(blocked.allows(BillingChoice.approve), isFalse);
      expect(blocked.allows(BillingChoice.confirm), isFalse);
      expect(blocked.allows(BillingChoice.withdraw), isTrue);
      for (final state in ['UNKNOWN', 'COLLECTING']) {
        final x = InvoiceCharge({...item, 'state': state}, i);
        expect(BillingChoice.values.where((a) => !a.external && x.allows(a)), [
          BillingChoice.dispute,
          BillingChoice.sync,
        ]);
      }
    },
  );
}
