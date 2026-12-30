import 'dart:convert';
import 'dart:io';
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
