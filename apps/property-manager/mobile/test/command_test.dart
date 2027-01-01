import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/gateway.dart';
import 'package:property_manager/generated.dart';

void main() {
  test(
    'Service feedback requires the confirmed booking and a separate completed visit',
    () {
      P139Result order(String state) => P139Result({
        'source_command': {
          'id': 'cmd',
          'action': 'SUPPLY_SERVICE',
          'state': 'COMMITTED',
          'digest': 'source',
        },
        'dispatch_state': 'ACCEPTED',
        'provider': {'id': 'request', 'command_id': 'cmd', 'state': state},
      });
      final accepted = order('ACCEPTED');
      final details = {
        'command_id': 'cmd',
        'request_id': 'request',
        'source_digest': 'source',
        'visit_state': 'COMPLETED',
        'can_review': true,
        'report_digest': 'e' * 64,
      };
      expect(canReadVisitFeedback(order('OPEN')), isFalse);
      expect(canReadVisitFeedback(order('QUOTED')), isFalse);
      expect(canReadVisitFeedback(accepted), isTrue);
      expect(canReviewVisit(accepted, P140Result(details)), isTrue);
      for (final edit in [
        {'command_id': 'other'},
        {'request_id': 'other'},
        {'source_digest': 'wrong'},
        {'visit_state': 'SUBMITTED'},
        {'can_review': false},
        {'report_digest': 'invalid'},
      ]) {
        expect(
          canReviewVisit(accepted, P140Result({...details, ...edit})),
          isFalse,
        );
      }
    },
  );
  testWidgets('review recent repair evidence without implying payment', (
    tester,
  ) async {
    final repair = <String, dynamic>{
      'status': 'COMPLETION_REVIEW',
      'job': {
        'status': 'COMPLETION_SUBMITTED',
        'payment_collection': 'PLATFORM',
        'amount_minor': 1500000,
        'currency': 'NGN',
        'rework_count': 1,
        'events': [
          {
            'event_type': 'COMPLETION_SUBMITTED',
            'source': 'ARTISAN_SERVICE',
            'occurred_at': '2026-03-15T10:00:00Z',
            'note': 'Replaced joint',
            'evidence_media_ids': ['private-id'],
          },
        ],
      },
    };
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SingleChildScrollView(child: RepairUpdates(repair)),
        ),
      ),
    );
    expect(find.text('Payment has not been confirmed.'), findsOneWidget);
    expect(find.textContaining('Replaced joint'), findsOneWidget);
    expect(find.textContaining('Evidence files · 1'), findsOneWidget);
    expect(find.textContaining('private-id'), findsNothing);
    expect(find.text('Workmanship warranty'), findsNothing);
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: RepairUpdates({
            ...repair,
            'status': 'COMPLETED',
            'warranty': {
              'status': 'ACTIVE',
              'starts_on': '2026-03-15',
              'ends_on': '2026-06-13',
            },
          }),
        ),
      ),
    );
    expect(find.text('Workmanship warranty'), findsOneWidget);
    expect(find.textContaining('2026-06-13'), findsOneWidget);
  });

  testWidgets(
    'review owner pricing, mandatory fees and term before submission',
    (tester) async {
      final data = <String, dynamic>{
        'details': {'min_term_months': 12},
        'pricing': {
          'pricing_version_id': 'current',
          'base_amount_minor': 360000000,
          'currency': 'NGN',
          'base_period': 'YEAR',
          'fees': [
            {
              'calculation': 'FIXED',
              'label': 'Service',
              'mandatory': true,
              'amount_minor': 6200,
              'frequency': 'PER_CYCLE',
            },
          ],
        },
      };
      expect(listingPriceId(data), 'current');
      expect(
        listingPriceId({
          'pricing': {'currency': 'NGN'},
        }),
        isNull,
      );
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(body: ListView(children: [ListingSummary(data)])),
        ),
      );
      expect(find.text('NGN 3,600,000.00'), findsOneWidget);
      expect(find.text('NGN 62.00'), findsOneWidget);
      expect(find.textContaining('Service · Required'), findsOneWidget);
      expect(find.text('12 months'), findsOneWidget);
    },
  );
  test('owner listing drafts bind only the terms for the selected offer', () {
    final details = ownerDraftDetails({
      'transaction_type': 'RENT_LONG_TERM',
      'min_term_months': '12',
      'furnishing': 'SEMI_FURNISHED',
      'title_document_type': 'unused',
      'highlights': ' Balcony  \n Study ',
    });
    expect(details, {
      'min_term_months': 12,
      'furnishing': 'SEMI_FURNISHED',
      'highlights': ['Balcony', 'Study'],
    });
    for (final offer in ['LAND_LEASE', 'COMMERCIAL_LEASE']) {
      expect(
        ownerDraftDetails({
          'transaction_type': offer,
          'min_term_months': '60',
          'permitted_use': 'Retail',
        }),
        {'min_term_months': 60, 'permitted_use': 'Retail'},
      );
    }
    expect(
      ownerDraftDetails({
        'transaction_type': 'SALE',
        'title_document_type': 'Certificate of occupancy',
      }),
      {'title_document_type': 'CERTIFICATE_OF_OCCUPANCY'},
    );
    final stay = {
      'transaction_type': 'SHORT_LET',
      'min_nights': '2',
      'max_guests': '3',
      'check_in_time': '15:00',
      'check_out_time': '11:30',
    };
    expect(ownerDraftDetails(stay)['max_guests'], 3);
    for (final invalid in [
      {'check_in_time': '25:00'},
      {'min_nights': '0'},
      {'max_guests': '150'},
    ]) {
      expect(
        () => ownerDraftDetails({...stay, ...invalid}),
        throwsA(isA<GatewayError>()),
      );
    }
  });
  test(
    'a sale recommendation preserves the source versions and expires with the offer',
    () {
      const r = {
        'record': 'OFFER',
        'status': 'SUBMITTED',
        'sale_id': 'sale',
        'id': 'buyer proposal',
        'currency': 'NGN',
        'amount_minor': 120099,
        'version': 4,
        'offer_version': 2,
        'expires_at': '2027-01-02T00:00:00Z',
      };
      final terms = offerAdvice(
        r,
        'COUNTER',
        '1250.46',
        DateTime.utc(2027, 1, 1),
      );
      expect(terms['amount_minor'], 125046);
      expect(terms['offered_minor'], 120099);
      expect(terms['intent'], 'RECOMMENDATION');
      expect(terms['offer_version'], 2);
      expect(terms['version'], 4);
      expect(
        () => offerAdvice(r, 'ACCEPT', null, DateTime.utc(2027, 1, 2)),
        throwsA(isA<GatewayError>()),
      );
      expect(saleNext['DUE_DILIGENCE'], 'CONTRACTING');
      expect(saleNext['COMPLETED'], isNull);
    },
  );

  test('only an exact committed key receipt enables a physical transfer', () {
    const item = P120ResultItemsItem({
      'id': 'key',
      'version': 2,
      'property_id': 'prop',
      'mandate_id': 'm',
      'mandate_source': 'OWNER',
      'custodian_id': 'staff',
      'state': 'IN_CUSTODY',
    });
    const c = {
      'actor_account_id': 'staff',
      'action': 'ACCESS_KEY_TRANSFER',
      'approval_request_id': 'approved',
      'source_assignment_id': 'assignment',
      'property_id': 'prop',
      'mandate_id': 'm',
      'mandate_source': 'OWNER',
      'payload': {'key_id': 'key', 'version': 2, 'to': 'recipient'},
      'result': {
        'state': 'APPROVED_BY_OWNER',
        'key_id': 'key',
        'to': 'recipient',
      },
      'state': 'COMMITTED',
    };
    bool allowed(Json patch) => transferConfirmed(
      P058ResultItemsItem({...c, ...patch}),
      item,
      'assignment',
      'recipient',
      'staff',
    );
    expect(allowed({}), isTrue);
    for (final patch in <Json>[
      {'state': 'UNKNOWN_PENDING_READBACK'},
      {'approval_request_id': null},
      {'actor_account_id': 'other'},
      {'property_id': 'other'},
      {
        'payload': {'key_id': 'key', 'version': 1, 'to': 'recipient'},
      },
      {
        'result': {
          'state': 'APPROVED_BY_OWNER',
          'key_id': 'key',
          'to': 'other',
        },
      },
    ]) {
      expect(allowed(patch), isFalse);
    }
  });

  test(
    'temporary access can only refer to an eligible record during its window',
    () {
      const visit = P290ResultItemsItem({
        'id': 'visit',
        'kind': 'viewing_request',
        'starts_at': '2099-01-01T10:00:00Z',
        'ends_at': '2099-01-01T11:00:00Z',
      });
      final start = DateTime.utc(2099, 1, 1, 9, 30),
          end = DateTime.utc(2099, 1, 1, 11, 30);
      expect(accessWindow(visit, 'lobby', start, end)['relation_id'], 'visit');
      expect(
        () => accessWindow(
          visit,
          'lobby',
          start,
          end.add(const Duration(seconds: 1)),
        ),
        throwsA(isA<GatewayError>()),
      );
      expect(
        () => accessWindow(
          const P290ResultItemsItem({'kind': 'manager_assignment'}),
          'lobby',
          start,
          end,
        ),
        throwsA(isA<GatewayError>()),
      );
      expect(
        revokeReasons(const P290ResultItemsItem({'state': 'REQUESTED'})),
        isNot(contains('CREDENTIAL_COMPROMISED')),
      );
      expect(
        revokeReasons(const P290ResultItemsItem({'state': 'ISSUED'})),
        contains('CREDENTIAL_COMPROMISED'),
      );
    },
  );
  test(
    'claim keeps the local incident date and checks amount against the policy',
    () {
      const policy = P290ResultItemsItem({
        'id': 'policy',
        'currency': 'NGN',
        'version': 4,
        'coverage_minor': 43005,
        'starts_on': '2024-01-02',
        'ends_on': '2024-01-18',
      });
      Json terms(int day, String amount) => incidentTerms(
        policy,
        DateTime(2024, 1, day, 0, 15),
        amount,
        'Roof leak',
        'DAMAGE',
      );
      expect(terms(2, '430.05')['incident_date'], '2024-01-02');
      expect(terms(18, '430.05')['claimed_minor'], 43005);
      expect(() => terms(19, '1'), throwsA(isA<GatewayError>()));
      expect(() => terms(3, '430.06'), throwsA(isA<GatewayError>()));
    },
  );

  test("rooms preserve slot and versions, occupied rooms cannot be freed", () {
    const q = {
      'record': 'ASSIGNMENT_OPTION',
      'reservation_id': 'r',
      'reservation_version': 2,
      'room_id': 'a',
      'reservation_room_id': 'line',
      'slot': 2,
      'room_status_version': 5,
      'state': 'INSPECTED',
    };
    expect(roomAssignment(q, 'r', 2), {
      'reservation_id': 'r',
      'reservation_version': 2,
      'room_id': 'a',
      'reservation_room_id': 'line',
      'slot': 2,
      'room_status_version': 5,
    });
    expect(roomAssignment(q, 'other', 2), isNull);
    expect(roomAssignment(q, 'r', 3), isNull);
    expect(roomAssignment({...q, 'state': 'OCCUPIED'}, 'r', 2), isNull);
    expect(roomTransitions('BLOCKED'), isEmpty);
    expect(roomTransitions('OCCUPIED'), ['BLOCKED', 'OUT_OF_ORDER']);
  });
  test("billed charges use the approved budget version and category", () {
    final budget = {
      'id': 'budget',
      'version': 2,
      'currency': 'NGN',
      'status': 'APPROVED',
      'period_start': '2027-01-01',
      'period_end': '2027-12-31',
      'categories': [
        {'category': 'SECURITY'},
      ],
    };
    final values = {
      'category': 'SECURITY',
      'amount': '112.34',
      'incurred_on': '2027-02-01',
      'description': 'Invoice',
    };
    expect(billedItem(budget, values), {
      'budget_id': 'budget',
      'budget_version': 2,
      'currency': 'NGN',
      'category': 'SECURITY',
      'item_type': 'BILLED',
      'description': 'Invoice',
      'amount_minor': 11234,
      'incurred_on': '2027-02-01',
    });
    for (final change in [
      {'incurred_on': '2028-01-01'},
      {'category': 'OTHER'},
      {'amount': '0'},
    ]) {
      expect(
        () => billedItem(budget, {...values, ...change}),
        throwsA(isA<GatewayError>()),
      );
    }
    expect(
      () => billedItem({...budget, 'status': 'CLOSED'}, values),
      throwsA(isA<GatewayError>()),
    );
  });
  test(
    "listing edits preserve unedited details and rate approval binds dates",
    () {
      expect(
        listingCopy({
          'title': 'River apartment',
          'description': 'Two bedrooms',
        }).containsKey('details'),
        isFalse,
      );
      expect(
        () => listingCopy({'title': 'flat'}),
        throwsA(isA<GatewayError>()),
      );
      final v = {
        'start_date': '2099-01-03',
        'end_date': '2099-01-03',
        'minimum_nights': '2',
        'amount': '1234.56',
      };
      expect(nightlyPrice('a', 'NGN', v), {
        'listing_id': 'a',
        'amount_minor': 123456,
        'currency': 'NGN',
        'min_nights': 2,
        'start_date': '2099-01-03',
        'end_date': '2099-01-03',
      });
      for (final delta in [
        {'minimum_nights': '366'},
        {'amount': '0'},
        {'end_date': '2099-01-02'},
        {'start_date': ''},
      ]) {
        expect(
          () => nightlyPrice('a', 'NGN', {...v, ...delta}),
          throwsA(isA<GatewayError>()),
        );
      }
    },
  );
  test("repair terms require a current owner platform quote", () {
    final q = {
      'id': 'q1',
      'amount_minor': 1500000,
      'currency': 'NGN',
      'source': 'ARTISAN_SERVICE',
      'provider_ref': 'p1',
      'status': 'SUBMITTED',
      'expired': false,
    };
    Json? review(
      Json delta, {
      bool owner = true,
      String status = 'APPROVAL_PENDING',
    }) => repairTerms(
      P128ResultQuotesItem({...q, ...delta}),
      owner: owner,
      status: status,
    );
    expect(review({}), {
      'quote_id': 'q1',
      'amount_minor': 1500000,
      'currency': 'NGN',
      'payment_collection': 'PLATFORM',
    });
    expect(review({}, owner: false), isNull);
    expect(review({}, status: 'APPROVED'), isNull);
    for (final delta in <Json>[
      {'expired': true},
      {'provider_ref': null},
      {'source': 'OWNER_RECORDED'},
      {'amount_minor': null},
      {'currency': 'unknown'},
      {'status': 'WITHDRAWN'},
    ]) {
      expect(review(delta), isNull);
    }
  });
  test('viewings use UTC and require an end for owner reschedules', () {
    final v = {
      'scheduled_for': '2099-01-02T10:00:00+01:00',
      'capacity': '2',
      'prospect_reference': 'ref-01',
      'kind': 'VIRTUAL',
    };
    final owner = viewingWindow(v, owner: true);
    expect(owner['starts_at'], '2099-01-02T09:00:00.000Z');
    expect(owner['capacity'], 2);
    expect(owner.containsKey('prospect_reference'), isFalse);
    expect(viewingWindow(v, owner: true, reschedule: true), {
      'starts_at': owner['starts_at'],
      'ends_at': '2099-01-02T10:00:00.000Z',
    });
    expect(viewingWindow(v, owner: false)['prospect_reference'], 'ref-01');
    expect(
      () => viewingWindow({...v, 'capacity': '0'}, owner: true),
      throwsA(isA<GatewayError>()),
    );
  });

  const x = P167ResultItemsItem({
    'mandate_id': 'abc',
    'mandate_source': 'OWNER',
    'property_id': 'apt',
  });
  const id = '01900000-0000-7000-a000-000000000001';
  test(
    'Authority refresh must name the same active appointment and source',
    () {
      const reply = {
        'mandate_source': 'OWNER',
        'mandate_id': 'abc',
        'verified': true,
        'source_state': 'ACTIVE',
      };
      expect(matchesRefresh(x, const P168Result(reply)), isTrue);
      expect(
        matchesRefresh(x, P168Result({...reply, 'source_state': 'EXPIRING'})),
        isTrue,
      );
      for (final wrong in [
        {'mandate_id': 'another'},
        {'mandate_source': 'BUSINESS'},
        {'verified': false},
        {'source_state': 'REVOKED'},
      ]) {
        expect(matchesRefresh(x, P168Result({...reply, ...wrong})), isFalse);
      }
    },
  );
  const act = 'MAINTENANCE_CREATE';
  const receipt = {
    'id': id,
    'actor_account_id': 'staff',
    'command_key': 'original',
    'action': act,
    'mandate_source': 'OWNER',
    'mandate_id': 'abc',
    'property_id': 'apt',
    'state': 'UNKNOWN_PENDING_READBACK',
  };
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));
  Future<CommandJournal> journal(MockClient client) async {
    final g = Gateway(transport: client);
    await g.remember({
      'access_token': 'fixture',
      'access_token_expires_at': DateTime.now()
          .toUtc()
          .add(const Duration(hours: 1))
          .toIso8601String(),
      'refresh_token': 'fixture2',
    });
    return CommandJournal(g, 'staff', x);
  }

  http.Response send(Json data) =>
      http.Response(jsonEncode({'data': data}), 200);
  testWidgets('rent-only scope opens the source without tenancy commands', (
    tester,
  ) async {
    final log = await journal(
      MockClient((request) async {
        expect(request.method, 'GET');
        if (request.url.path.endsWith('/delegated-actions')) {
          return send({
            'items': [],
            'record_views': ['rent-obligations', 'deposit-obligations'],
          });
        }
        if (request.url.path.endsWith('/rent-obligations')) {
          return send({
            ...x.data,
            'items': [
              {
                'id': id,
                'title': 'January rent',
                'status': 'DUE',
                'kind': 'RENT',
                'currency': 'NGN',
                'amount_minor': 5065,
                'settled_minor': 0,
                'payment_readback': null,
              },
            ],
          });
        }
        return send({'items': []});
      }),
    );
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SingleChildScrollView(child: PropertyWork(log.g, log.user, x)),
        ),
      ),
    );
    for (final name in ['Manage this property', 'Rent', 'January rent']) {
      final f = find.text(name);
      await tester.ensureVisible(f);
      await tester.tap(f);
      await tester.pumpAndSettle();
    }
    expect(find.text('No payment update yet'), findsOneWidget);
    expect(find.text('Deposits'), findsOneWidget);
    expect(find.text('Tenancies'), findsNothing);
    expect(find.text('Repairs'), findsNothing);
  });
  testWidgets('record cursor is scoped to the current property and tab', (
    tester,
  ) async {
    final seen = <String?>[];
    final client = MockClient((request) async {
      final q = request.url.queryParameters;
      if (request.url.path.endsWith('/delegated-actions')) {
        return send({
          'items': [
            {
              'action': 'MAINTENANCE_CREATE',
              'category': 'MAINTENANCE',
              'approval': 'NONE',
              'mfa': false,
            },
          ],
        });
      }
      if (request.url.path.endsWith('/maintenance')) {
        expect(q['mandate_id'], 'abc');
        expect(q['mandate_source'], 'OWNER');
        expect(q['limit'], '25');
        seen.add(q['cursor']);
        return send({
          'mandate_id': 'abc',
          'mandate_source': 'OWNER',
          'property_id': 'apt',
          'items': [],
          'page': {
            'has_more': q['cursor'] == null,
            'next_cursor': q['cursor'] == null ? 'next_25' : null,
          },
        });
      }
      return send({'items': []});
    });
    final log = await journal(client);
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SingleChildScrollView(child: PropertyWork(log.g, log.user, x)),
        ),
      ),
    );
    Future<void> tap(String name) async {
      final control = find.text(name);
      await tester.ensureVisible(control);
      await tester.tap(control);
      await tester.pumpAndSettle();
    }

    await tap('Manage this property');
    await tap('Repairs');
    await tap('Next page');
    expect(find.text('Page 2'), findsOneWidget);
    await tap('Previous page');
    await tap('Next page');
    await tap('Repairs');
    await tap('Repairs');
    expect(seen, [null, 'next_25', null, 'next_25', null]);
  });
  testWidgets(
    'hotel service binds each folio to its room and prevents duplicate guest updates',
    (tester) async {
      const assignment = P167ResultItemsItem({
        'mandate_id': 'abc',
        'mandate_source': 'BUSINESS',
        'property_id': 'apt',
      });
      final log = await journal(
        MockClient((request) async {
          if (request.url.path.endsWith('/delegated-actions')) {
            return send({
              'items': [
                for (final a in [
                  'HOTEL_GUEST_REQUEST',
                  'HOTEL_FOLIO_RECOMMEND',
                  'HOTEL_NIGHT_AUDIT_ACTION',
                ])
                  {
                    'action': a,
                    'category': 'HOTEL',
                    'approval': 'NONE',
                    'mfa': false,
                  },
              ],
            });
          }
          final rows = switch (request.url.path.split('/').last) {
            'reservations' => [
              {
                'id': 'one',
                'state': 'CHECKED_IN',
                'version': 2,
                'active_stays': [
                  {'room': 'Suite 3', 'stay_id': 'three'},
                  {'room': 'Suite 4', 'stay_id': 'four'},
                ],
                'open_folios': [
                  {'id': 'f', 'stay_id': 'four', 'currency': 'NGN'},
                ],
              },
            ],
            'guest-requests' => [
              for (final state in ['OPEN', 'RESOLVED'])
                {
                  'id': state,
                  'state': state,
                  'kind': 'SERVICE',
                  'request': 'Extra towels',
                  'reservation_id': 'one',
                  'version': 2,
                },
            ],
            'night-audits' => [
              for (final current in [true, false])
                {
                  'id': current.toString(),
                  'state': 'READY',
                  'business_date': '2026-02-01',
                  'snapshot_digest': 'audit',
                  'can_request_close': current,
                },
            ],
            _ => [],
          };
          return send({...assignment.data, 'items': rows});
        }),
      );
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: PropertyWork(log.g, log.user, assignment),
            ),
          ),
        ),
      );
      Future<void> tap(String name, {int index = 0}) async {
        final control = find.text(name).at(index);
        await tester.ensureVisible(control);
        await tester.tap(control);
        await tester.pumpAndSettle();
      }

      await tap('Manage this property');
      await tap('Reservations');
      await tap('Reservations', index: 1);
      expect(find.text('Guest request · Suite 3'), findsOneWidget);
      expect(
        find.text('Recommend a folio correction · Suite 4'),
        findsOneWidget,
      );
      expect(find.text('Recommend a folio correction · Suite 3'), findsNothing);
      await tap('Guest requests');
      await tap('SERVICE');
      await tap('SERVICE', index: 1);
      expect(find.text('Update guest request'), findsOneWidget);
      await tap('Night audits');
      await tap('Night audits', index: 1);
      await tap('Night audits', index: 2);
      expect(find.text('Request approval to close 2026-02-01'), findsOneWidget);
    },
  );
  test(
    'lost command response recovers the original key across restarts without a second write',
    () async {
      var writes = 0;
      final client = MockClient((request) async {
        if (request.method == 'POST') {
          writes++;
          expect(request.headers['Idempotency-Key'], 'original');
          return http.Response('', 503);
        }
        if (request.url.path.endsWith(id)) {
          return send({...receipt, 'state': 'COMMITTED'});
        }
        expect(request.url.queryParameters['command_key'], 'original');
        return send({
          'items': [receipt],
        });
      });
      final first = await journal(client);
      await expectLater(
        first.perform(act, {'title': 'leak'}, 'original'),
        throwsA(isA<GatewayError>()),
      );
      final again = await journal(client);
      final r = await again.perform(act, {'title': 'leak'}, 'different');
      expect(r.state, 'COMMITTED');
      expect(writes, 1);
      expect(await again.g.storage.read(key: again.slot(act)), isNull);
    },
  );
  test(
    'unconfirmed and foreign receipts never clear the pending key',
    () async {
      final j = await journal(MockClient((request) async => send(receipt)));
      final r = await j.perform(act, {}, 'original');
      expect(commandFinal(r.state), false);
      for (final change in [
        {'actor_account_id': 'other'},
        {'mandate_source': 'BUSINESS'},
        {'property_id': 'outside'},
        {'command_key': 'changed'},
      ]) {
        await expectLater(
          j.verified(
            {...receipt, ...change, 'state': 'COMMITTED'},
            act,
            'original',
          ),
          throwsA(isA<GatewayError>()),
        );
      }
      expect(await j.g.storage.read(key: j.slot(act)), 'original');
      expect(CommandJournal(j.g, 'other', x).slot(act), isNot(j.slot(act)));
    },
  );

  test(
    'supply writes bind approval, source and the original key on each operation',
    () async {
      const paths = {
        'SUPPLY_PURCHASE': 'purchase-requests',
        'SUPPLY_RENTAL': 'rental-requests',
        'SUPPLY_SERVICE': 'service-bookings',
        'SUPPLY_RETURN': 'returns',
      };
      for (final pair in paths.entries) {
        var sent = 0;
        final j = await journal(
          MockClient((request) async {
            sent++;
            expect(request.url.path, endsWith('/mandates/$id/${pair.value}'));
            expect(jsonDecode(request.body), {
              'mandate_source': 'OWNER',
              'approval_request_id': 'approved',
              'payload': {'test': 1},
            });
            expect(request.headers['Idempotency-Key'], 'original');
            return send({
              ...receipt,
              'mandate_id': id,
              'action': pair.key,
              'state': 'COMMITTED',
            });
          }),
        );
        final log = CommandJournal(
          j.g,
          'staff',
          P167ResultItemsItem({...x.data, 'mandate_id': id}),
        );
        await expectLater(
          log.perform(pair.key, {}, 'missing'),
          throwsA(isA<GatewayError>()),
        );
        final r = await log.perform(
          pair.key,
          {'test': 1},
          'original',
          approval: 'approved',
        );
        expect(r.state, 'COMMITTED');
        expect(sent, 1);
      }
    },
  );
  test(
    'approved purchase checks exact amount, source version and deadline',
    () {
      final now = DateTime.utc(2027);
      final m = P167ResultItemsItem({
        ...x.data,
        'source_version': 3,
        'supply_version': 8,
      });
      final p = <String, dynamic>{
        'listing_version': 3,
        'listing_id': 'part',
        'source_version': 8,
        'deadline': '2027-01-02T00:00:00Z',
        'currency': 'NGN',
        'amount_minor': purchaseTotal(85450, 2, 0, 5423),
      };
      expect(p['amount_minor'], 176323);
      final a = <String, dynamic>{
        'state': 'APPROVED',
        'digest': 'digest',
        'action': 'SUPPLY_PURCHASE',
        'mandate_id': 'abc',
        'mandate_source': 'OWNER',
        'currency': 'NGN',
        'amount_minor': 176323,
        'payload': p,
      };
      expect(approvedTerms(P020Result(a), m, now), isTrue);
      for (final change in [
        {'amount_minor': 176324},
        {'currency': 'EUR'},
        {'source_version': 9},
        {'source_version': 3},
        {'deadline': '2027-01-01T00:00:00Z'},
      ]) {
        expect(
          approvedTerms(
            P020Result({
              ...a,
              'payload': {...p, ...change},
            }),
            m,
            now,
          ),
          isFalse,
        );
      }
      expect(
        () => purchaseTotal(9000000000000000, 2, 0, 0),
        throwsA(isA<GatewayError>()),
      );
    },
  );
}
