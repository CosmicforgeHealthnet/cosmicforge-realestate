import 'dart:convert';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/gateway.dart';
import 'package:property_manager/generated.dart';

void main() {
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
      final m = P167ResultItemsItem({...x.data, 'source_version': 8});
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
