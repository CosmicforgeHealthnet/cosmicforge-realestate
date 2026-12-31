import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  final agreement = <String, dynamic>{
    'id': 'agreement',
    'source': 'OWNER',
    'digest': 'version-one',
    'version_number': 1,
    'state': 'PENDING_SIGNATURES',
    'starts_on': '2027-01-01',
    'ends_on': '2028-01-01',
    'terms': <String, dynamic>{
      'schema': 'pm-management-agreement-v1',
      'parties': {
        'source': 'OWNER',
        'manager': {'owner_id': 'actor'},
      },
      'service': {'name': 'Care plan', 'description': 'Routine care'},
      'scope': {'items': []},
      'term': {'renewal': 'BY_CONSENT'},
      'permissions': {},
      'obligations': {},
      'termination': {'notice_days': 30},
      'price': <String, dynamic>{
        'interval': 'MONTHLY',
        'currency': 'NGN',
        'gross_minor': 10000,
        'tax_minor': 750,
        'total_minor': 10750,
      },
    },
  };
  test(
    'signing requires the current version and no earlier manager consent',
    () {
      expect(readyToSign(agreement), isTrue);
      expect(
        readyToSign({
          ...agreement,
          'acceptances': [
            {'party': 'MANAGER'},
          ],
        }),
        isFalse,
      );
      expect(readyToSign({...agreement, 'digest': ''}), isFalse);
      expect(
        readyToSign({
          ...agreement,
          'terms': {'schema': 'unknown'},
        }),
        isFalse,
      );
      final now = DateTime.utc(2027);
      final current = {
        ...agreement,
        'state': 'ACTIVE',
        'current_version_id': 'first',
        'open_amendment_id': 'change',
      };
      final change = {
        ...agreement,
        'id': 'change',
        'agreement_id': 'agreement',
        'base_version_id': 'first',
        'state': 'QUOTED',
        'expires_at': '2027-02-01T00:00:00Z',
      };
      expect(readyToSign(change, current: current, clock: now), isTrue);
      expect(
        readyToSign(
          change,
          current: {...current, 'current_version_id': 'second'},
          clock: now,
        ),
        isFalse,
      );
      expect(
        readyToSign(change, current: current, clock: DateTime.utc(2027, 2)),
        isFalse,
      );
    },
  );
  test('changed quote scope or tax blocks appointment acceptance', () {
    final quote = <String, dynamic>{
      'id': 'q',
      'state': 'ACCEPTED',
      'profile_id': 'profile',
      'billing_start': '2027-01-01',
      'expires_at': '2027-01-04T00:00:00Z',
      'unit_count': 1,
      'property_count': 1,
      'formula': 'fixed',
      'lines': [
        {
          'description': 'Monthly',
          'quantity': 1,
          'amount_minor': 100,
          'unit_amount_minor': 100,
        },
      ],
      'source': 'OWNER',
      'source_party_id': 'p',
      'manager_owner_id': 'm',
      'manager_owner_type': 'ACCOUNT',
      'scope_digest': 'h',
      'package_version_id': 'v',
      'price_book_version_id': 'b',
      'total_minor': 101,
      'currency': 'NGN',
      'term_months': 12,
      'tax_minor': 1,
      'gross_minor': 100,
      'estimated': false,
      'interval': 'MONTHLY',
    };
    final split = {...quote, 'quote_id': 'q'};
    expect(sameAppointmentQuote(quote, quote, split), isTrue);
    expect(
      sameAppointmentQuote(quote, quote, {
        ...split,
        'lines': [
          {'amount_minor': 100, 'unit_amount_minor': 100, 'quantity': 2},
        ],
      }),
      isFalse,
    );
    final request = {
      ...quote,
      'quote_id': 'q',
      'state': 'REQUESTED',
      'expires_at': '2027-01-08T00:00:00Z',
    };
    final now = DateTime.utc(2027, 1, 6);
    expect(appointmentOpen(request, quote, clock: now), isTrue);
    expect(
      appointmentOpen(request, quote, clock: DateTime.utc(2027, 1, 8)),
      isFalse,
    );
    expect(
      appointmentOpen(
        {...request, 'source_party_id': 'another'},
        quote,
        clock: now,
      ),
      isFalse,
    );
    expect(
      appointmentOpen(request, {...quote, 'state': 'EXPIRED'}, clock: now),
      isFalse,
    );
    expect(
      sameAppointmentQuote(quote, {...quote, 'scope_digest': 'changed'}, split),
      isFalse,
    );
    expect(
      sameAppointmentQuote(quote, quote, {...split, 'tax_minor': 0}),
      isFalse,
    );
  });
  testWidgets(
    'personal agreement excludes another firm and requires digest-bound confirmation',
    (tester) async {
      Json? recorded;
      final sdk = ManagerClient((ref, {body, query, path, key}) async {
        if (ref == 'P002') {
          expect(query!['limit'], 20);
          expect(query['manager_owner_id'], 'actor');
          final older = query['cursor'] == 'next';
          return {
            'next_cursor': older ? null : 'next',
            'items': [
              if (older) {...agreement, 'source': 'BUSINESS'} else agreement,
              {...agreement, 'firm_id': 'other'},
            ],
          };
        }
        if (ref == 'P004') {
          recorded = body;
        }
        if (ref == 'P006' || ref == 'P011') return {'items': []};
        return agreement;
      });
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: ContractsPanel(sdk, 'actor', null, () {}),
            ),
          ),
        ),
      );
      Future<void> tap(Finder finder) async {
        await tester.ensureVisible(finder);
        await tester.pumpAndSettle();
        await tester.tap(finder);
        await tester.pumpAndSettle();
      }

      await tap(find.text('Appointments and agreements'));
      await tap(find.text('Agreements'));
      await tap(find.text('Older agreements'));
      expect(find.textContaining('Business ·'), findsOneWidget);
      expect(find.textContaining('Owner ·'), findsNothing);
      await tap(find.text('Newer agreements'));
      await tap(find.textContaining('Owner ·'));
      expect(find.text('Care plan'), findsOneWidget);
      expect(find.text('Sign agreement'), findsNothing);
      await tap(find.byType(Checkbox));
      await tap(find.text('Sign agreement'));
      expect(recorded, isNull);
      await tap(find.text('Confirm'));
      expect(recorded, {'digest': 'version-one'});
    },
  );
}
