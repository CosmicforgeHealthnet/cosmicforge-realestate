import 'dart:convert';
import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/supply.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';

const id = '0193bc5e-f780-7000-8000-000000000001',
    prop = '0193bc5e-f780-7000-8000-000000000002',
    other = '0193bc5e-f780-7000-8000-000000000003',
    record = '0193bc5e-f780-7000-8000-000000000004';
const personal = Workspace(
  id: id,
  title: 'My home',
  kind: WorkspaceKind.individual,
  status: 'ACTIVE',
  role: 'OWNER',
  verification: 'VERIFIED',
  membershipVersion: 1,
);
final site = SupplySite(
  InboxAccess(personal, null),
  InboxProperty(prop, 'Acacia Court', other),
);
final account = Session(
  accountId: record,
  id: record,
  accessToken: 'test-account',
  refreshToken: 'test-refresh',
  expiresAt: DateTime.utc(2035),
);
final terms = <String, dynamic>{
  'listing_id': other,
  'listing_version': 2,
  'amount_minor': 1700000,
  'currency': 'NGN',
  'deadline': '2035-09-10T08:30:00Z',
  'unit': 'BAG',
  'quantity': '2',
  'variant_id': id,
};
final request = <String, dynamic>{'action': 'SUPPLY_PURCHASE', 'terms': terms};
final pending = <String, dynamic>{
  ...request,
  'property_id': prop,
  'id': record,
  'state': 'PENDING',
  'digest': 'a' * 64,
  'direct': true,
  'version': 1,
  'terms': {...terms, 'source_version': 4},
};
final provider = <String, dynamic>{
  'source_digest': 'a' * 64,
  'state': 'DISPATCHED',
  'command_id': record,
  'id': id,
  'version': 4,
  'deliveries': [
    {
      'id': id,
      'reference': 'LG-224',
      'quantity': '2',
      'digest': 'c' * 64,
      'dispatched_at': '2026-03-01T10:00:00Z',
    },
  ],
};
final delivered = <String, dynamic>{
  ...pending,
  'state': 'DISPATCHED',
  'provider': provider,
  'version': 3,
};
void main() {
  final instant = DateTime.now().toUtc();
  String date(int days) => instant.add(Duration(days: days)).toIso8601String();
  final line = <String, dynamic>{
    'type_id': other,
    'specification': 'Cement for the lobby',
    'quantity': '2.5',
    'unit': 'TONNE',
    'allowed_brands': <String>[],
    'allowed_grades': <String>[],
    'due_at': date(6),
  };
  final input = <String, dynamic>{
    'invite': [record],
    'deadline': date(3),
    'region': 'NG-LA',
    'lines': [line],
    'budget_minor': 2050075,
  };
  final grant = <String, dynamic>{
    ...input,
    'owner_account_id': record,
    'budget_id': null,
    'organisation_id': null,
    'budget_line_no': 0,
    'property_id': prop,
    'id': id,
    'source_version': 4,
    'digest': 'b' * 64,
    'lines': [
      {...line, 'id': prop},
    ],
  };
  final bidRef = <String, dynamic>{
    'line_id': prop,
    'request_id': id,
    'request_version': 2,
    'bid_id': other,
    'bid_version': 1,
    'offer_digest': 'e' * 64,
  };
  final bid = <String, dynamic>{
    'product_id': other,
    'product_version': 2,
    'variant_id': id,
    'seller_id': record,
    'quantity': '2.5',
    'unit': 'TONNE',
    'unit_minor': 600000,
    'tax_per_unit_minor': 45100,
    'shipping_per_unit_minor': 25000,
    'lead_days': 1,
    'brand': 'Lagos',
    'grade': 'A',
    'terms': 'Gate delivery',
    'warranty': 'Replace damage',
    'due_at': date(6),
    'expires_at': date(2),
    'rfq': bidRef,
  };
  final supplier = <String, dynamic>{
    'request_id': id,
    'source_digest': grant['digest'],
    'version': 2,
    'committed_minor': 0,
    'state': 'OPEN',
    'offers': [bid],
  };
  final published = <String, dynamic>{
    'grant': grant,
    'version': 3,
    'state': 'PUBLISHED',
    'observed_at': date(0),
    'supplier': supplier,
  };
  test('Validate invitations, fractional units, deadlines and bid ties', () {
    validateQuoteInput(input, false, instant);
    expect(
      () => validateQuoteInput(
        {
          ...input,
          'invite': [record, record],
        },
        false,
        instant,
      ),
      throwsA(Problem.invalid),
    );
    expect(
      () => validateQuoteInput({...input, 'deadline': date(7)}, false, instant),
      throwsA(Problem.invalid),
    );
    expect(
      () => validateQuoteInput(
        {
          ...input,
          'lines': [
            {...line, 'unit': 'BAG'},
          ],
        },
        false,
        instant,
      ),
      throwsA(Problem.invalid),
    );
    checkQuote(published, site);
    expect(
      () => checkQuote({
        ...published,
        'grant': {...grant, 'property_id': other},
      }, site),
      throwsA(Problem.contract),
    );
    expect(
      () => checkQuote({
        ...published,
        'supplier': {...supplier, 'version': 3},
      }, site),
      throwsA(Problem.contract),
    );
    expect(
      () => checkQuote({
        ...published,
        'supplier': {
          ...supplier,
          'offers': [bid, bid],
        },
      }, site),
      throwsA(Problem.contract),
    );
    expect(quotePrice(bid), (total: 1675250, tax: 112750));
    expect(quotePrice({...bid, 'quantity': '2.500001'}), isNull);
    expect(quoteReady(published, bid, instant), isTrue);
    expect(
      quoteReady(published, bid, instant.add(const Duration(minutes: 11))),
      isFalse,
    );
    expect(
      quoteReady(
        {
          ...published,
          'supplier': {...supplier, 'committed_minor': 500000},
        },
        bid,
        instant,
      ),
      isFalse,
    );
  });
  test(
    'Recheck authority and current offer before creating a separately authorised purchase',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final writes = <String>[];
      var source = 4;
      final q = <String, dynamic>{
        'grant': grant,
        'version': 1,
        'state': 'PROPOSED',
      };
      server.listen((r) async {
        final path = r.uri.path;
        dynamic data = q;
        r.response.headers.contentType = ContentType.json;
        if (path.endsWith('/origin-access')) {
          data = {'origin': 'OWNER', 'access_token': 'fixture'};
        } else if (path.endsWith('/ownership')) {
          data = {
            'property_id': prop,
            'primary': {
              'version': source,
              'is_primary': true,
              'status': 'VERIFIED',
            },
          };
        } else if (r.method == 'POST') {
          final body = jsonDecode(await utf8.decoder.bind(r).join());
          expect(r.headers.value('idempotency-key'), isNotNull);
          writes.add(path.split('/').last);
          if (path.endsWith('/rfqs')) {
            expect(body['source_version'], 4);
            expect(body['property_id'], prop);
          } else if (path.endsWith('/authorize')) {
            expect(body['digest'], grant['digest']);
            expect(body['version'], 1);
            q['state'] = 'APPROVED';
            q['version'] = 2;
          } else if (path.endsWith('/reconcile')) {
            expect(body['version'], 2);
            q.addAll(published);
          } else {
            expect(body['terms']['amount_minor'], 1675250);
            expect(body['terms']['goods_tax_minor'], 112750);
            expect(body['terms']['rfq'], bidRef);
            data = {...pending, 'terms': body['terms']};
          }
        }
        r.response.write(jsonEncode({'data': data}));
        await r.response.close();
      });
      final proposed = await client.quotePropose(account, site, input, id);
      final approved = await client.quoteRead(
        account,
        site,
        id,
        before: proposed,
        key: other,
        action: QuoteCommand.approve,
      );
      await expectLater(
        client.quoteRead(
          account,
          site,
          id,
          before: proposed,
          key: prop,
          action: QuoteCommand.approve,
        ),
        throwsA(Problem.conflict),
      );
      final latest = await client.quoteRead(
        account,
        site,
        id,
        before: approved,
        key: record,
        action: QuoteCommand.sync,
      );
      Future<InboxRow> selectBid(InboxRow ref) => client.quoteRead(
        account,
        site,
        id,
        before: latest,
        key: client.newIntent(),
        action: QuoteCommand.select,
        selected: ref,
      );
      await expectLater(
        selectBid({...bidRef, 'bid_version': 2}),
        throwsA(Problem.conflict),
      );
      source = 5;
      await expectLater(selectBid(bidRef), throwsA(Problem.conflict));
      source = 4;
      expect((await selectBid(bidRef))['state'], 'PENDING');
      expect(writes, ['rfqs', 'authorize', 'reconcile', 'orders']);
    },
  );

  test(
    'Only the current delivery can be accepted or disputed. Pending decisions cannot repeat.',
    () {
      site.validate(delivered);
      expect(supplyChoices(delivered), {
        'ACCEPT': 'c' * 64,
        'DISPUTE': 'c' * 64,
      });
      expect(
        supplyChoices({
          ...delivered,
          'pending': {'action': 'ACCEPT'},
        }),
        isEmpty,
      );
      expect(
        () => site.validate({...delivered, 'property_id': other}),
        throwsA(Problem.contract),
      );
      expect(
        () => site.validate({
          ...delivered,
          'provider': {...provider, 'command_id': other},
        }),
        throwsA(Problem.contract),
      );
      expect(
        () => site.validate({
          ...delivered,
          'provider': {...provider, 'source_digest': 'b' * 64},
        }),
        throwsA(Problem.contract),
      );
    },
  );
  test('Expired quotes and unconfirmed hire funding cannot be accepted', () {
    final quote = {
      'valid_until': '2020-03-05T13:30:00Z',
      'total_minor': 1200000,
      'digest': 'd' * 64,
    };
    final item = {
      ...pending,
      'state': 'QUOTED',
      'provider': {'state': 'QUOTED', 'quote': quote},
    };
    expect(supplyChoices(item), isEmpty);
    quote['valid_until'] = '2035-03-05T13:30:00Z';
    expect(supplyChoices(item), {'ACCEPT_QUOTE': 'd' * 64});
    quote['total_minor'] = 2000000;
    expect(supplyChoices(item), isEmpty);
    final hire = {
      ...pending,
      'action': 'SUPPLY_RENTAL',
      'state': 'PAYMENT_PENDING',
      'payment_approval_id': record,
      'payment_digest': 'f' * 64,
      'terms': {...terms, 'starts_at': '2035-09-12T08:30:00Z'},
      'provider': {
        'state': 'PAYMENT_PENDING',
        'invoice': {
          'rental': {'rent_minor': 1200000},
          'digest': 'f' * 64,
          'fee_minor': 20000,
        },
      },
    };
    expect(supplyChoices(hire), isEmpty);
    final receipt = {
      'funding_confirmed': true,
      'amount_minor': 1700000,
      'state': 'VERIFIED_SUCCESS',
      'refunded_minor': 0,
      'reversed_minor': 0,
      'allocation': {'seller_minor': 1180000, 'released_minor': 0},
    };
    expect(supplyChoices({...hire, 'payment': receipt}), {
      'CONFIRM_RENTAL': 'f' * 64,
    });
    expect(
      supplyChoices({
        ...hire,
        'payment': {...receipt, 'review_required': true},
      }),
      isEmpty,
    );
  });
  test(
    'Owner requests are scoped to fresh primary ownership and approval never submits to the supplier',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final writes = <String>[];
      final current = {...pending};
      server.listen((req) async {
        final path = req.uri.path;
        req.response.headers.contentType = ContentType.json;
        Object data = current;
        if (path.endsWith('/origin-access')) {
          expect(req.headers.value('Authorization'), 'Bearer test-account');
          data = {'origin': 'OWNER', 'access_token': 'fixture'};
        } else {
          expect(req.headers.value('Authorization'), 'Bearer fixture');
          if (path.endsWith('/ownership')) {
            expect(path, '/api/v1/owner/properties/$prop/ownership');
            data = {
              'property_id': prop,
              'primary': {
                'is_primary': true,
                'status': 'VERIFIED',
                'version': 4,
              },
            };
          } else if (req.method == 'POST') {
            final body = jsonDecode(await utf8.decoder.bind(req).join());
            writes.add(path);
            expect(req.headers.value('Idempotency-Key'), isNotNull);
            if (path.endsWith('/authorize')) {
              expect(body['digest'], current['digest']);
              expect(body['version'], 1);
              current['version'] = 2;
              current['state'] = 'AUTHORIZED';
            } else {
              expect(body['terms']['source_version'], 4);
              expect(body['property_id'], prop);
              req.response.statusCode = 201;
            }
          } else if (path.endsWith('/orders')) {
            expect(req.uri.queryParameters['property_id'], prop);
            data = [current];
          }
        }
        req.response.write(jsonEncode({'data': data}));
        await req.response.close();
      });
      await expectLater(
        client.supplyPage(account, site, SupplyList.wholesale),
        throwsA(Problem.denied),
      );
      final created = await client.supplyCreate(account, site, request, id);
      final rows = await client.supplyPage(account, site, SupplyList.orders);
      expect(rows.items.single['id'], created['id']);
      final command = {'action': 'AUTHORIZE', 'digest': created['digest']};
      final approved = await client.supplyOrder(
        account,
        site,
        record,
        before: created,
        command: command,
        intent: other,
      );
      expect(approved['state'], 'AUTHORIZED');
      await expectLater(
        client.supplyOrder(
          account,
          site,
          record,
          before: created,
          command: command,
          intent: prop,
        ),
        throwsA(Problem.conflict),
      );
      expect(writes, [
        '/api/v1/owner/supply/orders',
        '/api/v1/owner/supply/orders/$record/authorize',
      ]);
    },
  );
  test(
    'Company supply isolates property, budget, approvals and wholesale catalogue',
    () async {
      const company = Workspace(
        id: id,
        title: 'Iroko Estates',
        kind: WorkspaceKind.business,
        status: 'ACTIVE',
        role: 'STAFF',
        verification: 'VERIFIED',
        membershipVersion: 1,
      );
      final member = MemberAuthority(id, other, {
        'account_id': record,
        'status': 'ACTIVE',
        'role_name': 'Maintenance',
        'grants': [
          for (final capability in [
            'maintenance:read',
            'maintenance:write',
            'finance:read',
            'finance:write',
            'property:read',
          ])
            {
              'scope_kind': 'COMPANY',
              'scope_id': other,
              'capability': capability,
              'inherit': true,
              'deny': false,
              'require_mfa': true,
              'effective_at': '2020-03-01T10:00:00Z',
            },
        ],
      });
      final access = SupplySite(InboxAccess(company, member), site.place);
      expect(access.create, isTrue);
      expect(access.approve, isFalse);
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      var wrong = true;
      var writes = 0;
      server.listen((req) async {
        final path = req.uri.path;
        req.response.headers.contentType = ContentType.json;
        Object data = {};
        if (path.endsWith('/origin-access')) {
          final body = jsonDecode(await utf8.decoder.bind(req).join());
          expect(body['organisation_id'], other);
          data = {
            'origin': 'BUSINESS',
            'organisation_id': other,
            'access_token': 'company',
          };
        } else {
          expect(req.headers.value('Authorization'), 'Bearer company');
          if (path.endsWith('/catalogue')) {
            expect(req.uri.queryParameters['kind'], 'wholesale');
            data = {'items': []};
          } else if (path.endsWith('/properties/$prop')) {
            data = {
              'id': prop,
              'organisation_id': wrong ? record : other,
              'kind': 'PROPERTY',
              'state': 'ACTIVE',
              'version': 4,
              'currency': 'NGN',
            };
          } else if (path.endsWith('/purchase-requests')) {
            final body = jsonDecode(await utf8.decoder.bind(req).join());
            expect(body['budget_id'], record);
            expect(body['budget_line_no'], 3);
            expect(body['terms']['source_version'], 4);
            writes++;
            data = {...pending, 'budget_id': record};
            req.response.statusCode = 201;
          } else if (path.endsWith('/orders/$record')) {
            data = pending;
          } else {
            fail('Unexpected company action');
          }
        }
        req.response.write(jsonEncode({'data': data}));
        await req.response.close();
      });
      final draft = {...request, 'budget_id': record, 'budget_line_no': 3};
      expect(
        (await client.supplyPage(account, access, SupplyList.wholesale)).items,
        isEmpty,
      );
      await expectLater(
        client.supplyCreate(account, access, draft, id),
        throwsA(Problem.denied),
      );
      expect(writes, 0);
      wrong = false;
      final result = await client.supplyCreate(account, access, draft, id);
      await expectLater(
        client.supplyOrder(
          account,
          access,
          record,
          command: {'action': 'AUTHORIZE', 'digest': result['digest']},
          before: result,
          intent: other,
        ),
        throwsA(Problem.denied),
      );
      expect(writes, 1);
    },
  );
  test(
    'Delegated orders share status only. Replacement managers receive no payment authority.',
    () {
      expect(supplyChoices(delivered).containsKey('GRANT'), isFalse);
      final managed = {...delivered, 'direct': false};
      expect(supplyChoices(managed)['GRANT'], delivered['digest']);
      final shared = {
        ...managed,
        'handover': {
          'manager_id': other,
          'assignment_id': record,
          'permission_version': 1,
          'expires_at': '2035-09-10T10:00:00Z',
        },
      };
      site.validate(shared);
      expect(supplyChoices(shared).containsKey('GRANT'), isFalse);
      expect(supplyChoices(shared)['REVOKE'], delivered['digest']);
      expect(
        () => site.validate({...shared, 'direct': true}),
        throwsA(Problem.contract),
      );
    },
  );
  test(
    'Entry, work and feedback remain bound to the exact supplier booking and current report',
    () async {
      final visit = SupplierVisit(site, {
        ...pending,
        'state': 'ACCEPTED',
        'action': 'SUPPLY_SERVICE',
        'provider': {...provider, 'state': 'ACCEPTED', 'booking_id': record},
      });
      final data = <String, dynamic>{
        'booking_id': record,
        'request_id': id,
        'source_digest': pending['digest'],
        'command_id': record,
        'version': 4,
        'state': 'SUBMITTED',
        'before_count': 1,
        'after_count': 1,
        'starts_at': '2026-03-01T10:00:00Z',
        'ends_at': '2026-03-01T11:00:00Z',
        'report_digest': 'd' * 64,
      };
      expect(visit.allowed(data, VisitTask.accept), isTrue);
      expect(visit.allowed(data, VisitTask.entry), isFalse);
      expect(visit.allowed(data, VisitTask.review), isFalse);
      expect(
        visit.allowed({...data, 'state': 'COMPLETED'}, VisitTask.review),
        isTrue,
      );
      expect(
        () => visit.check({...data, 'booking_id': other}),
        throwsA(Problem.contract),
      );
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final writes = <String>[];
      server.listen((req) async {
        final path = req.uri.path;
        req.response.headers.contentType = ContentType.json;
        Object result = data;
        if (path.endsWith('/origin-access')) {
          result = {'origin': 'OWNER', 'access_token': 'fixture'};
        } else if (req.method == 'POST') {
          final body = jsonDecode(await utf8.decoder.bind(req).join());
          expect(req.headers.value('Idempotency-Key'), isNotNull);
          expect(body['report_digest'], data['report_digest']);
          writes.add(path);
          if (path.endsWith('/feedback')) {
            expect(body['kind'], 'COMPLAINT');
            result = {
              ...data,
              'items': [
                {
                  'kind': 'COMPLAINT',
                  'id': id,
                  'state': 'PENDING',
                  'created_at': '2026-03-02T10:00:00Z',
                },
              ],
            };
          } else {
            expect(body['version'], 4);
            expect(body['action'], 'ACCEPT');
            result = {'id': record, 'version': 5, 'state': 'COMPLETED'};
          }
        }
        req.response.write(jsonEncode({'data': result}));
        await req.response.close();
      });
      final before = await client.supplierVisit(account, visit);
      await expectLater(
        client.supplierVisit(
          account,
          visit,
          before: {...before, 'report_digest': 'b' * 64},
          task: VisitTask.accept,
          body: {'detail': 'Complete'},
          intent: id,
        ),
        throwsA(Problem.conflict),
      );
      await expectLater(
        client.supplierVisit(
          account,
          visit,
          before: before,
          phase: 'AFTER',
          index: 1,
          intent: other,
        ),
        throwsA(Problem.invalid),
      );
      expect(writes, isEmpty);
      final receipt = await client.supplierVisit(
        account,
        visit,
        before: before,
        task: VisitTask.accept,
        body: {'detail': 'Checked report'},
        intent: id,
      );
      expect(receipt['state'], 'COMPLETED');
      final feedback = await client.supplierVisit(
        account,
        visit,
        before: before,
        task: VisitTask.complaint,
        body: {'detail': 'Missing warranty', 'reason': 'WARRANTY'},
        intent: other,
      );
      expect(feedback['items'].single['state'], 'PENDING');
      expect(writes, [
        '/api/v1/owner/supply/orders/$record/visit',
        '/api/v1/owner/supply/orders/$record/visit/feedback',
      ]);
    },
  );
  test(
    'Expense approvals bind the company, requester, current policy and exact offer',
    () async {
      const company = Workspace(
        id: id,
        title: 'Iroko Estates',
        kind: WorkspaceKind.business,
        status: 'ACTIVE',
        role: 'STAFF',
        verification: 'VERIFIED',
        membershipVersion: 1,
      );
      final member = MemberAuthority(id, other, {
        'account_id': record,
        'status': 'ACTIVE',
        'role_name': 'Buyer',
        'grants': [
          for (final code in [
            'maintenance:read',
            'maintenance:write',
            'finance:read',
            'finance:approve',
            'approvals:create',
          ])
            {
              'scope_kind': 'COMPANY',
              'scope_id': other,
              'capability': code,
              'inherit': true,
              'deny': false,
              'require_mfa': true,
              'effective_at': '2020-03-01T10:00:00Z',
            },
        ],
      });
      final access = SupplySite(InboxAccess(company, member), site.place);
      expect(access.canRequestExpense, isTrue);
      final clientSession = Session(
        accountId: record,
        id: prop,
        accessToken: 'company-grant',
        refreshToken: 'test-refresh',
        expiresAt: DateTime.utc(2035),
        workspaceId: id,
      );
      final exposure = SupplyExpense.order(pending);
      final quote = SupplyExpense.order({
        ...pending,
        'state': 'QUOTED',
        'provider': {
          'quote': {
            'digest': 'b' * 64,
            'total_minor': 1200000,
            'valid_until': date(4),
          },
        },
      });
      expect(quote.amount, 1200000);
      expect(quote.decision, 'ACCEPT_QUOTE');
      expect(
        SupplyExpense.request({
          'state': 'PROPOSED',
          'version': 1,
          'grant': grant,
        }).decision,
        'PUBLISH',
      );
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final steps = <String>[];
      var revision = 3;
      server.listen((r) async {
        final path = r.uri.pathSegments.last;
        expect(r.headers.value('Authorization'), 'Bearer company-grant');
        steps.add(path);
        final body = jsonDecode(await utf8.decoder.bind(r).join());
        expect(body['amount_minor'], 1700000);
        expect(body['currency'], 'NGN');
        expect(body['operation'], {
          'supply_order_id': record,
          'version': 1,
          'digest': 'a' * 64,
          'decision': 'AUTHORIZE',
        });
        final detail = {
          'scope': {'organisation_id': other, 'kind': 'COMPANY', 'id': other},
          'policy': {
            'organisation_id': other,
            'id': record,
            'version': revision,
            'separation_of_duties': true,
            'distinct_across_levels': true,
            'action': 'COMMERCIAL_EXPENSE_APPROVAL',
            'risk': 'HIGH',
            'levels': [
              {
                'count': 2,
                'capability': 'finance:approve',
                'require_mfa': true,
              },
            ],
          },
        };
        r.response.headers.contentType = ContentType.json;
        r.response.write(
          jsonEncode({
            'data': {
              'operation_digest': 'c' * 64,
              if (path == 'evaluate') ...{
                'required': true,
                ...detail,
              } else
                'approval': {
                  ...detail,
                  'requester_id': record,
                  'state': 'PENDING',
                  'id': id,
                },
            },
          }),
        );
        await r.response.close();
      });
      final first = await client.expense(
        clientSession,
        access,
        exposure,
        'Lobby purchase',
        client.newIntent(),
      );
      revision++;
      await expectLater(
        client.expense(
          clientSession,
          access,
          exposure,
          'Lobby purchase',
          client.newIntent(),
          preview: first,
        ),
        throwsA(Problem.conflict),
      );
      final current = await client.expense(
        clientSession,
        access,
        exposure,
        'Lobby purchase',
        client.newIntent(),
      );
      final receipt = await client.expense(
        clientSession,
        access,
        exposure,
        'Lobby purchase',
        client.newIntent(),
        preview: current,
      );
      expect(receipt.request, id);
      expect(receipt.state, 'PENDING');
      expect(steps, [
        'evaluate',
        'evaluate',
        'evaluate',
        'evaluate',
        'approvals',
      ]);
    },
  );
}
