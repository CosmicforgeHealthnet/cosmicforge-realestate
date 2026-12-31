import 'dart:convert';
import 'dart:io';
import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';

const id = '0193bc5e-f780-7000-8000-000000000001',
    source = '0193bc5e-f780-7000-8000-000000000002',
    mapped = '0193bc5e-f780-7000-8000-000000000003',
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
final access = InboxAccess(personal, null);
final place = InboxProperty(source, 'Acacia Court', mapped);

final session = Session(
  accountId: record,
  id: record,
  accessToken: 'test-scoped',
  refreshToken: 'test-refresh',
  expiresAt: DateTime.utc(2035),
  workspaceId: id,
  membershipVersion: 1,
);
final site = ProjectSite(access, place);
final proposal = <String, dynamic>{
  'contractor_account_id': id,
  'inspector_account_id': source,
  'budget_minor': 980050,
  'currency': 'NGN',
  'scope': 'Roof repairs',
  'expires_at': '2035-09-10T08:30:00Z',
};
final pending = <String, dynamic>{
  ...proposal,
  'source_domain': 'individual-owner',
  'property_id': source,
  'id': record,
  'approval_id': mapped,
  'project_id': source,
  'contract_id': id,
  'state': 'PENDING',
  'digest': 'a' * 64,
  'version': 1,
};
final approved = <String, dynamic>{
  ...pending,
  'state': 'APPROVED',
  'digest': 'b' * 64,
  'version': 2,
};
final line = <String, dynamic>{
  'id': id,
  'type_id': source,
  'kind': 'MATERIAL',
  'quantity': '10',
  'unit': 'PIECE',
  'specification': 'Roof tiles',
  'ceiling_minor': 830050,
};
final bill = <String, dynamic>{
  'grant': approved,
  'boq_version': 3,
  'digest': 'c' * 64,
  'lines': [line],
};
void main() {
  test(
    'Project payment choices require funding, settlement and the exact unreleased beneficiary',
    () {
      final b = ProjectBilling(site, approved);
      final charge = {
        'mode': 'IN_APP',
        'phase': 'INSTALLMENT',
        'expires_at': '2035-09-10T08:30:00Z',
      };
      final r = {
        'intent_id': id,
        'collection_state': 'VERIFIED_SUCCESS',
        'settlement_state': 'SETTLED',
        'funding_confirmed': true,
        'remedy_review_required': false,
        'refunded_minor': 0,
        'reversed_minor': 0,
        'refund_pending_minor': 0,
      };
      final allocation = {
        'lines': [
          {
            'kind': 'BENEFICIARY',
            'component_ref': 'payee',
            'released_minor': 0,
          },
        ],
      };
      Set<PaymentStep> choices(InboxRow payment) =>
          b.choices({'charge': charge, 'payment': payment});
      expect(b.choices({'charge': charge}), {PaymentStep.checkout});
      expect(choices(r), {PaymentStep.allocate});
      expect(choices({...r, 'allocation': allocation}), {PaymentStep.release});
      for (final field in [
        'refunded_minor',
        'reversed_minor',
        'refund_pending_minor',
      ]) {
        expect(choices({...r, field: 1, 'allocation': allocation}), isEmpty);
      }
      expect(choices({...r, 'remedy_review_required': true}), isEmpty);
      expect(
        choices({
          ...r,
          'settlement_state': 'PENDING',
          'allocation': allocation,
        }),
        isEmpty,
      );
      expect(choices({...r, 'funding_confirmed': false}), isEmpty);
      expect(
        choices({
          ...r,
          'allocation': {
            'lines': [
              {
                'kind': 'BENEFICIARY',
                'component_ref': 'payee',
                'released_minor': 100,
              },
            ],
          },
        }),
        isEmpty,
      );
      expect(
        b.choices({
          'charge': {...charge, 'mode': 'EXTERNAL'},
        }),
        {PaymentStep.external},
      );
    },
  );
  test(
    'Payment preview requires separate consent and refuses stale approvals and unsafe links',
    () async {
      final b = ProjectBilling(site, approved);
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final payee = {
        'kind': 'TRADE',
        'line_id': id,
        'request_id': source,
        'reference_id': mapped,
        'payee_workspace_id': id,
        'payee_account_id': record,
        'category_key': 'PLUMBING',
        'amount_minor': 124500,
        'currency': 'NGN',
        'evidence_digest': 'e' * 64,
      };
      final p = {
        'charge_id': id,
        'payer_wallet_id': source,
        'policy_id': mapped,
        'policy_version': '4',
        'reference_id': mapped,
        'phase': 'INSTALLMENT',
        'mode': 'IN_APP',
        'amount_minor': 12400,
        'tax_minor': 400,
        'fee_minor': 500,
        'requires_custody': true,
        'expires_at': DateTime.now()
            .toUtc()
            .add(const Duration(hours: 2))
            .toIso8601String(),
      };
      final c = {
        ...p,
        'source_domain': approved['source_domain'],
        'project_id': approved['project_id'],
        'contract_id': approved['contract_id'],
        'grant_id': record,
        'property_id': source,
        'sponsor_id': id,
        'approved_payer_account_id': id,
        'approval_id': '00000000-0000-0000-0000-000000000000',
        'payable': payee,
        'schedule_digest': 'b' * 64,
        'digest': '',
      };
      final authorized = {...c, 'approval_id': id, 'digest': 'f' * 64};
      final paths = <String>[];
      server.listen((req) async {
        final suffix = req.uri.path.split('/payments').last;
        paths.add(suffix);
        req.response.headers.contentType = ContentType.json;
        req.response.headers.set('X-Canonical-Property-ID', mapped);
        dynamic data = {'charge': authorized, 'state': 'AUTHORIZED'};
        if (suffix == '/payables') {
          data = {
            'items': [payee],
          };
        }
        if (req.method == 'POST') {
          expect(req.headers.value('Idempotency-Key'), isNotNull);
          final input = jsonDecode(await utf8.decoder.bind(req).join());
          if (suffix == '/preview') {
            expect(input['amount_minor'], 12400);
            data = {'charge': c, 'approval_digest': 'c' * 64};
          }
          if (suffix == '/authorize') {
            expect(input['approval_digest'], 'c' * 64);
            data = authorized;
          }
          if (suffix.endsWith('/checkout')) {
            data = {
              'intent_id': record,
              'wallet_id': source,
              'state': 'PENDING',
              'amount_minor': 12400,
              'currency': 'NGN',
              'checkout_url': 'http://unsafe.example.test/pay',
            };
          }
        }
        req.response.write(jsonEncode({'data': data}));
        await req.response.close();
      });
      await client.projectBilling(session, b, PaymentStep.payables);
      final preview = await client.projectBilling(
        session,
        b,
        PaymentStep.preview,
        proposal: p,
        intent: record,
      );
      expect(paths, ['/payables', '/preview']);
      await expectLater(
        client.projectBilling(
          session,
          b,
          PaymentStep.authorize,
          proposal: {...p, 'tax_minor': 600},
          prior: preview,
          intent: source,
        ),
        throwsA(Problem.conflict),
      );
      final status = await client.projectBilling(
        session,
        b,
        PaymentStep.authorize,
        proposal: p,
        prior: preview,
        intent: source,
      );
      expect(paths.last, '/authorize');
      await expectLater(
        client.projectBilling(
          session,
          b,
          PaymentStep.checkout,
          prior: status,
          chargeId: id,
          intent: mapped,
        ),
        throwsA(Problem.contract),
      );
      expect(paths, [
        '/payables',
        '/preview',
        '/authorize',
        '/$id',
        '/$id/checkout',
      ]);
    },
  );

  test(
    'Site receipts require matching totals and cannot grant photo access after acceptance',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final line = {
        'request_id': id,
        'line_id': mapped,
        'booking_id': source,
        'amount_minor': 12400,
        'evidence_digest': 'b' * 64,
      };
      final outcome = {
        'currency': 'NGN',
        'grant_id': record,
        'contract_id': id,
        'supply_total_minor': 12400,
        'lines': [line],
      };
      final handover = {
        'id': source,
        'summary': 'Repaired roof',
        'finding': 'Dry interior',
        'state': 'APPROVED',
        'version': 2,
        'inspector_account_id': id,
        'contractor_account_id': record,
        'outcome': outcome,
        'digest': 'a' * 64,
      };
      final receipt = {'handover': handover};
      final accepted = {
        ...receipt,
        'acceptance_id': source,
        'accepted_at': '2026-03-03T11:00:00Z',
      };
      expect(
        () => site.validateReceipt({
          'handover': {
            ...handover,
            'outcome': {...outcome, 'supply_total_minor': 12399},
          },
        }, record),
        throwsA(Problem.contract),
      );
      expect(
        () => site.validateReceipt(receipt, id),
        throwsA(Problem.contract),
      );
      var count = 0;
      server.listen((req) async {
        count++;
        req.response.headers.contentType = ContentType.json;
        req.response.headers.set('X-Canonical-Property-ID', mapped);
        final path = req.uri.path;
        dynamic data = receipt;
        if (req.method == 'POST') {
          final body = jsonDecode(await utf8.decoder.bind(req).join());
          expect(req.headers.value('Idempotency-Key'), isNotNull);
          if (path.endsWith('/aftercare')) {
            expect(body['digest'], handover['digest']);
            expect(body['acceptance_id'], source);
            data = {
              'project_authorization_id': record,
              'property_id': source,
              'work': body,
              'cleaning_state': 'OPEN',
              'schedule_state': 'ACTIVE',
              'interval_days': 30,
              'next_due_on': '2026-04-04',
            };
          } else if (path.endsWith('/defects')) {
            expect(body['handover_digest'], handover['digest']);
            expect(body['acceptance_id'], source);
            data = {
              'scope': {
                'grant_id': record,
                'handover_digest': handover['digest'],
                'acceptance_id': source,
              },
              'items': [
                {'version': 1, 'report': body, 'state': 'REPORTED'},
              ],
            };
          } else {
            expect(body['digest'], handover['digest']);
            expect(body['version'], 2);
            data = accepted;
          }
        }
        req.response.write(jsonEncode({'data': data}));
        await req.response.close();
      });
      final first = await client.siteHandover(
        session,
        site,
        record,
        SiteAction.receipt,
      );
      await expectLater(
        client.siteHandover(
          session,
          site,
          record,
          SiteAction.report,
          receipt: first,
          intent: mapped,
          values: {'issue': 'Leaks'},
        ),
        throwsA(Problem.conflict),
      );
      final saved = await client.siteHandover(
        session,
        site,
        record,
        SiteAction.accept,
        receipt: first,
        intent: id,
        values: {'reason': 'Checked roof'},
      );
      await expectLater(
        client.sitePhoto(
          session,
          site,
          record,
          saved,
          line,
          'BEFORE',
          0,
          CancelToken(),
        ),
        throwsA(Problem.denied),
      );
      await expectLater(
        client.siteHandover(
          session,
          site,
          record,
          SiteAction.accept,
          receipt: saved,
          intent: record,
        ),
        throwsA(Problem.conflict),
      );
      final result = await client.siteHandover(
        session,
        site,
        record,
        SiteAction.report,
        receipt: saved,
        intent: mapped,
        values: {'issue': 'Loose tile'},
      );
      expect(result['items'].single['report']['issue'], 'Loose tile');
      await expectLater(
        client.siteHandover(
          session,
          site,
          record,
          SiteAction.link,
          receipt: saved,
          intent: source,
          values: {'cleaning_id': source, 'schedule_id': source},
        ),
        throwsA(Problem.invalid),
      );
      final care = await client.siteHandover(
        session,
        site,
        record,
        SiteAction.link,
        receipt: saved,
        intent: source,
        values: {'cleaning_id': source, 'schedule_id': record},
      );
      expect(care['interval_days'], 30);
      expect(count, 4);
    },
  );

  test(
    'Project schedules enforce distinct lines, grant revision and total ceiling',
    () {
      site.schedule(bill, approved);
      expect(
        () => site.schedule({
          ...bill,
          'lines': [
            {...line, 'ceiling_minor': 980051},
          ],
        }, approved),
        throwsA(Problem.contract),
      );
      expect(
        () => site.schedule({
          ...bill,
          'lines': [line, line],
        }, approved),
        throwsA(Problem.contract),
      );
      expect(
        () => site.schedule({
          ...bill,
          'grant': {...approved, 'digest': 'd' * 64},
        }, approved),
        throwsA(Problem.conflict),
      );
      expect(
        () => site.grant({...pending, 'property_id': mapped}),
        throwsA(Problem.contract),
      );
      expect(
        () => site.grant({...pending, 'source_domain': 'business-operations'}),
        throwsA(Problem.contract),
      );
    },
  );
  test(
    'Company needs both finance and project authority with no property denial',
    () {
      const w = Workspace(
        id: id,
        title: 'Estate',
        kind: WorkspaceKind.business,
        status: 'ACTIVE',
        role: 'STAFF',
        verification: 'VERIFIED',
        membershipVersion: 1,
      );
      ProjectSite fixture({bool deny = false, bool decision = false}) {
        final m = MemberAuthority(id, mapped, {
          'account_id': record,
          'role_name': 'Team',
          'status': 'ACTIVE',
          'grants': [
            for (final code in [
              'finance:read',
              'finance:write',
              if (decision) 'finance:approve',
              'projects:read',
              'projects:write',
            ])
              {
                'scope_kind': code.startsWith('finance')
                    ? 'COMPANY'
                    : 'PROPERTY',
                'scope_id': code.startsWith('finance') ? mapped : source,
                'capability': code,
                'inherit': false,
                'deny': deny && code == 'projects:write',
                'require_mfa': true,
                'effective_at': '2024-01-01T00:00:00Z',
              },
          ],
        });
        return ProjectSite(InboxAccess(w, m), place);
      }

      expect(fixture().read, isTrue);
      expect(fixture().can(ProjectAction.propose), isTrue);
      expect(fixture().can(ProjectAction.approve), isFalse);
      expect(fixture(decision: true).can(ProjectAction.accept), isTrue);
      expect(
        fixture(decision: true, deny: true).can(ProjectAction.revoke),
        isFalse,
      );
    },
  );
  test(
    'Proposal, grant and schedule approval never start checkout or reuse a stale version',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final paths = <String>[];
      var wrong = false;
      server.listen((req) async {
        const base =
            '/api/v1/property-operations/personal/project-authorizations';
        final suffix = req.uri.path.substring(base.length);
        paths.add(suffix);
        req.response.headers.contentType = ContentType.json;
        req.response.headers.set(
          'X-Canonical-Property-ID',
          wrong ? source : mapped,
        );
        InboxRow data = pending;
        if (req.method == 'POST') {
          expect(req.headers.value('Idempotency-Key'), isNotNull);
          final body = jsonDecode(await utf8.decoder.bind(req).join());
          if (suffix.isEmpty) {
            expect(body['property_id'], mapped);
            expect(body['budget_minor'], 980050);
            req.response.statusCode = 201;
          } else if (suffix == '/$record/approve') {
            expect(body['digest'], pending['digest']);
            expect(body['version'], 1);
            data = approved;
          } else {
            expect(suffix, '/$record/schedule');
            expect(body['digest'], bill['digest']);
            expect(body['version'], 3);
            data = bill;
          }
        } else if (suffix.endsWith('/schedule')) {
          data = bill;
        }
        req.response.write(jsonEncode({'data': data}));
        await req.response.close();
      });
      await expectLater(
        client.project(
          session,
          site,
          ProjectAction.propose,
          intent: 'bad',
          proposal: {...proposal, 'inspector_account_id': id},
        ),
        throwsA(Problem.invalid),
      );
      final a = await client.project(
        session,
        site,
        ProjectAction.propose,
        intent: 'new',
        proposal: proposal,
      );
      final b = await client.project(
        session,
        site,
        ProjectAction.approve,
        intent: 'approve',
        reference: record,
        grant: a,
        reason: 'Project checked',
      );
      final c = await client.project(
        session,
        site,
        ProjectAction.schedule,
        reference: record,
        grant: b,
      );
      await client.project(
        session,
        site,
        ProjectAction.accept,
        reference: record,
        grant: b,
        schedule: c,
        intent: 'accept',
        reason: 'Schedule checked',
      );
      await expectLater(
        client.project(
          session,
          site,
          ProjectAction.approve,
          reference: record,
          grant: b,
          intent: 'again',
          reason: 'Already approved',
        ),
        throwsA(Problem.conflict),
      );
      wrong = true;
      await expectLater(
        client.project(session, site, ProjectAction.read, reference: record),
        throwsA(Problem.contract),
      );
      expect(paths, [
        '',
        '/$record/approve',
        '/$record/schedule',
        '/$record/schedule',
        '/$record',
      ]);
    },
  );
}
