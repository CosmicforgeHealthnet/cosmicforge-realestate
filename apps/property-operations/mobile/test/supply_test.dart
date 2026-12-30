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
}
