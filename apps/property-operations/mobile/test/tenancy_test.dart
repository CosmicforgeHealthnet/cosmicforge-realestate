import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const id = '0193bc5e-f780-7000-8000-000000000001',
      other = '0193bc5e-f780-7000-8000-000000000002',
      property = '0193bc5e-f780-7000-8000-000000000003';
  final session = Session(
    accountId: other,
    id: id,
    accessToken: 'fixture-canonical',
    refreshToken: 'fixture-refresh',
    expiresAt: DateTime.now().add(const Duration(minutes: 10)),
  );
  const raw = {
    'id': id,
    'property_id': property,
    'agreement_id': other,
    'tenant_display_name': 'Test tenant',
    'frequency': 'MONTHLY',
    'currency': 'NGN',
    'status': 'ACTIVE',
    'start_date': '2026-02-01',
    'end_date': '2027-01-31',
    'rent_minor': 24000000,
    'recurring_fees_minor': 0,
  };
  final lease = OwnerTenancy(raw);
  const due = {
    'id': other,
    'tenancy_id': id,
    'kind': 'RENT',
    'currency': 'NGN',
    'status': 'OVERDUE',
    'amount_minor': 24000000,
    'paid_minor': 100,
    'refunded_minor': 0,
    'due_date': '2026-02-02',
    'period_start': '2026-02-01',
    'period_end': '2026-02-28',
  };
  test(
    'Fee assessment revalidates the agreement, exact cap and policy before one explicit write',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      var bps = 500, version = 1, writes = 0;
      var automatic = false;
      final intent = api.newIntent();
      server.listen((r) async {
        final res = r.response;
        res.headers.contentType = ContentType.json;
        final body = await utf8.decoder.bind(r).join();
        Object data;
        if (r.uri.path.endsWith('/auth/origin-access')) {
          data = {'origin': 'OWNER', 'access_token': 'fixture-owner'};
        } else {
          expect(r.headers.value('Authorization'), 'Bearer fixture-owner');
          data = switch (r.uri.path) {
            '/api/v1/owner/tenancies/$id' => raw,
            '/api/v1/owner/rent-obligations/$other' => due,
            '/api/v1/owner/properties/$property/legal-policy' => {
              'country': 'NG',
              'region': null,
              'approved': true,
              'version_no': version,
              'rules': {
                'deposit_response_days': 7,
                'deposit_release_days_max': 90,
                'automatic_late_fees': automatic,
                'deposit_silence_acceptance': false,
                'max_late_fee_bps': bps,
              },
            },
            '/api/v1/owner/agreements/$other' => {
              'id': other,
              'tenancy_id': id,
              'property_id': property,
              'agreement_kind': 'RESIDENTIAL_LEASE',
              'version': 2,
              'status': 'EFFECTIVE',
              'participants': [],
              'signatures': [],
              'current_version': {
                'version_no': 1,
                'terms': {
                  'start_date': '2026-02-01',
                  'term_months': 12,
                  'due_day': 1,
                  'currency': 'NGN',
                  'rent_minor': 24000000,
                  'rent_collection': 'PLATFORM',
                  'frequency': 'MONTHLY',
                  'deposit_handling': 'NONE',
                  'late_fee_minor': 1200000,
                },
              },
            },
            '/api/v1/owner/rent-obligations/$other/late-fee' => {
              ...due,
              'id': property,
              'kind': 'LATE_FEE',
              'amount_minor': 1200000,
              'status': 'SCHEDULED',
              'paid_minor': 0,
            },
            _ => throw StateError('Unexpected path'),
          };
          if (r.method == 'POST') {
            expect(r.uri.path.endsWith('/late-fee'), isTrue);
            expect(jsonDecode(body), isEmpty);
            expect(r.headers.value('Idempotency-Key'), intent);
            writes++;
          }
        }
        res.write(jsonEncode({'data': data}));
        await res.close();
      });
      final entry = RentLedger(due, lease, RentDue(due, id));
      Future<RentFeeReview> read() => api.feeReview(session, lease, entry);
      final preview = await read();
      expect(preview.cap, 1200000);
      expect(preview.blocked, isNull);
      bps = 499;
      expect((await read()).blocked, isNotNull);
      bps = 500;
      automatic = true;
      expect((await read()).blocked, isNotNull);
      automatic = false;
      version++;
      await expectLater(
        api.assessFee(session, preview, intent),
        throwsA(isA<Problem>()),
      );
      expect(writes, 0);
      expect(
        (await api.assessFee(session, await read(), intent)).amount,
        1200000,
      );
      expect(writes, 1);
    },
  );
  test(
    'Ledger cannot waive partly paid rent or cross tenancy and currency boundaries',
    () {
      final item = RentDue(due, id);
      expect(RentLedger(due, lease, item).choices, ['DISPUTE']);
      expect(RentLedger({...due, 'status': 'DISPUTED'}, lease, item).choices, [
        'REINSTATE',
      ]);
      expect(
        RentLedger({...due, 'paid_minor': 0}, lease, item).choices,
        contains('WAIVE'),
      );
      for (final change in [
        {'tenancy_id': other},
        {'id': id},
        {'currency': 'USD'},
      ]) {
        expect(
          () => RentLedger({...due, ...change}, lease, item),
          throwsA(isA<Problem>()),
        );
      }
    },
  );
  test('Inspections cannot cross phases or tenancies', () {
    const checklist = {
      'phase': 'MOVE_IN',
      'status': 'OPEN',
      'items': [],
      'tenancy_id': id,
    };
    expect(InspectionRecord(checklist, id, false).items, isEmpty);
    expect(
      () => InspectionRecord(checklist, id, true),
      throwsA(isA<Problem>()),
    );
    expect(
      () => InspectionRecord(checklist, other, false),
      throwsA(isA<Problem>()),
    );
  });
  test(
    'Personal bearer, explicit intent and server readback for a partial return',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      final intent = api.newIntent();
      var writes = 0, reads = 0;
      const item = {
        'id': other,
        'label': 'Garden',
        'quantity': 3,
        'item_type': 'KEY',
        'issued_at': '2026-02-01T10:00:00Z',
      };
      server.listen((r) async {
        final res = r.response;
        res.headers.contentType = ContentType.json;
        final body = await utf8.decoder.bind(r).join();
        Object data;
        if (r.uri.path.endsWith('/auth/origin-access')) {
          data = {'origin': 'OWNER', 'access_token': 'fixture-owner'};
        } else {
          expect(r.headers.value('Authorization'), 'Bearer fixture-owner');
          if (r.method == 'POST') {
            expect(
              r.uri.path,
              '/api/v1/owner/tenancies/$id/keys/$other/return',
            );
            expect(r.headers.value('Idempotency-Key'), intent);
            expect(jsonDecode(body), {'returned_quantity': 2});
            writes++;
            data = {
              ...item,
              'returned_at': '2026-04-04T10:00:00Z',
              'returned_quantity': 2,
              if (writes > 1) 'id': property,
            };
          } else if (r.uri.path.endsWith('/keys')) {
            data = [item];
          } else {
            expect(r.uri.path, '/api/v1/owner/tenancies/$id');
            reads++;
            data = raw;
          }
        }
        res.write(jsonEncode({'data': data}));
        await res.close();
      });
      final keys =
          await api.tenancySection(session, lease, LeasePanel.access)
              as List<AccessRecord>;
      expect(keys.single.count, 3);
      Future<OwnerTenancy> send(String target) => api.updateTenancy(
        session,
        lease,
        LeaseTask.returnItem,
        {'returned_quantity': 2},
        intent,
        target: target,
      );
      await expectLater(send('../other'), throwsA(isA<Problem>()));
      expect((await send(other)).id, id);
      await expectLater(send(other), throwsA(isA<Problem>()));
      expect(writes, 2);
      expect(reads, 1);
    },
  );
  test(
    'Deposit deductions require evidence and stay inside the held balance',
    () {
      final holder = OwnerTenancy({
        ...raw,
        'deposit_handling': 'PLATFORM',
        'status': 'MOVE_OUT_PENDING',
      });
      const receipt = {
        'id': other,
        'amount_minor': 90000,
        'currency': 'NGN',
        'status': 'HELD',
        'funded_minor': 90000,
        'disputed_minor': 0,
        'released_minor': 0,
        'deduction_total_minor': 0,
        'release_due_days': 14,
      };
      final deposit = HeldDeposit(receipt, holder);
      expect(deposit.canConcede, isFalse);
      expect(deposit.proposal([]), {'deductions': []});
      expect(
        () => DepositLine('DAMAGE', 'Window', 1200, []),
        throwsA(isA<Problem>()),
      );
      final line = DepositLine('DAMAGE', 'Window', 50000, [id]);
      expect(
        deposit.proposal([line])['deductions'].single['amount_minor'],
        50000,
      );
      expect(() => deposit.proposal([line, line]), throwsA(isA<Problem>()));
      expect(
        () => HeldDeposit({...receipt, 'currency': 'USD'}, holder),
        throwsA(isA<Problem>()),
      );
      expect(() => HeldDeposit(receipt, lease), throwsA(isA<Problem>()));
      final disputed = HeldDeposit({
        ...receipt,
        'status': 'DISPUTED',
        'disputed_minor': 50000,
      }, holder);
      expect(disputed.canConcede, isTrue);
      expect(() => disputed.proposal([line]), throwsA(isA<Problem>()));
      expect(
        HeldDeposit({
          ...receipt,
          'status': 'DISPUTED',
          'resolution_owner_minor': 0,
        }, holder).canConcede,
        isFalse,
      );
    },
  );
  test(
    'Tenant notices and provider delivery cannot be issued or attested by the owner',
    () {
      const n = {
        'id': other,
        'tenancy_id': id,
        'issued_by': 'TENANT',
        'notice_type': 'GENERAL',
        'status': 'DELIVERED',
        'summary': 'Test',
        'delivery_channel': 'PLATFORM',
      };
      final received = TenancyNotice(n, id);
      expect(received.permits(LeaseTask.acknowledge), isTrue);
      expect(received.permits(LeaseTask.delivery), isFalse);
      expect(() => TenancyNotice(n, other), throwsA(isA<Problem>()));
      final owner = {...n, 'issued_by': 'OWNER', 'status': 'ISSUED'};
      expect(TenancyNotice(owner, id).permits(LeaseTask.delivery), isFalse);
      expect(
        TenancyNotice({
          ...owner,
          'delivery_channel': 'POST',
        }, id).permits(LeaseTask.delivery),
        isTrue,
      );
      expect(
        TenancyNotice({
          ...owner,
          'status': 'DELIVERY_FAILED',
        }, id).permits(LeaseTask.issueNotice),
        isTrue,
      );
      expect(
        TenancyNotice({
          ...owner,
          'status': 'DRAFT',
        }, id).permits(LeaseTask.acknowledge),
        isFalse,
      );
      const template = {
        'id': other,
        'title': 'General notice',
        'version_no': 1,
        'country': 'NG',
        'notice_type': 'GENERAL',
        'status': 'ACTIVE',
        'min_notice_days': 1,
      };
      expect(NoticeTemplate(template, 'NG', 'GENERAL').days, 1);
      expect(
        () => NoticeTemplate(template, 'GH', 'GENERAL'),
        throwsA(isA<Problem>()),
      );
      expect(
        () => NoticeTemplate(template, 'NG', 'TERMINATION'),
        throwsA(isA<Problem>()),
      );
    },
  );
}
