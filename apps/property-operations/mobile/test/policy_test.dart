import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  String id(int n) =>
      '0193bc5e-f780-7000-8000-${n.toString().padLeft(12, "0")}';
  final org = id(1), workspace = id(2);
  final session = Session(
    accountId: id(3),
    workspaceId: workspace,
    id: id(4),
    accessToken: 'scoped-account',
    refreshToken: 'test-refresh',
    expiresAt: DateTime.utc(2035),
  );
  MemberAuthority authority({bool readOnly = false, bool deny = false}) =>
      MemberAuthority(workspace, org, {
        'account_id': id(3),
        'status': 'ACTIVE',
        'role_name': 'Representative',
        'grants': [
          for (final code in [
            'policies:read',
            if (!readOnly) 'policies:write',
            if (deny) 'blocked',
          ])
            {
              'scope_kind': 'COMPANY',
              'scope_id': org,
              'capability': code == 'blocked' ? 'policies:write' : code,
              'deny': code == 'blocked',
              'effective_at': '2024-10-10T09:30:00Z',
              'inherit': true,
              'require_mfa': true,
            },
        ],
      });
  final member = authority();
  final data = <String, dynamic>{
    'scope_kind': 'COMPANY',
    'scope_id': org,
    'action': 'COMMERCIAL_EXPENSE_APPROVAL',
    'risk': 'HIGH',
    'currency': 'NGN',
    'threshold_minor': 1450000,
    'levels': [
      {'capability': 'finance:approve', 'require_mfa': true, 'count': 1},
    ],
  };
  InboxRow row(int version) => {
    'policy_key': id(5),
    'policy': {
      ...data,
      'organisation_id': org,
      'id': id(10 + version),
      'version': version,
      'active': true,
      'separation_of_duties': true,
      'distinct_across_levels': true,
      'effective_at': '2026-03-20T05:00:00Z',
      'scope': {'organisation_id': org, 'kind': 'COMPANY', 'id': org},
    },
  };
  test('Scope, deny, MFA and independent expense permission checks', () async {
    final api = Gateway('http://127.0.0.1:3107');
    addTearDown(api.close);
    expect(authority(deny: true).writePolicy('COMPANY', org), isFalse);
    expect(member.writePolicy('BRANCH', id(8)), isTrue);
    final wrong = row(1);
    wrong['policy']['organisation_id'] = id(33);
    expect(() => ApprovalPolicy(wrong, member), throwsA(Problem.contract));
    await expectLater(
      api.savePolicy(session, authority(readOnly: true), data, id(20)),
      throwsA(Problem.denied),
    );
    for (final level in [
      {'capability': 'finance:approve', 'require_mfa': false, 'count': 1},
      {'capability': 'finance:read', 'require_mfa': true, 'count': 1},
    ]) {
      await expectLater(
        api.savePolicy(session, member, {
          ...data,
          'levels': [level],
        }, id(21)),
        throwsA(Problem.invalid),
      );
    }
  });
  test(
    'Authenticated policy version creation, amendment, status readback and stale toggle refusal',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(api.close);
      addTearDown(() => server.close(force: true));
      final writes = <String>[];
      final versions = <InboxRow>[];
      server.listen((r) async {
        expect(r.headers.value('Authorization'), 'Bearer scoped-account');
        expect(
          r.uri.path,
          startsWith('/api/v1/property-operations/business/approval-policies'),
        );
        final id = r.uri.pathSegments;
        dynamic result;
        if (r.method == 'GET') {
          if (id.last == 'approval-policies') {
            expect(r.uri.queryParameters['limit'], '25');
            result = {'items': versions, 'offset': 0, 'limit': 25};
          } else {
            result = versions.firstWhere((v) => v['policy']['id'] == id.last);
          }
        } else {
          expect(r.headers.value('Idempotency-Key'), isNotNull);
          writes.add(r.method);
          final input = jsonDecode(await utf8.decoder.bind(r).join());
          if (id.last == 'activation') {
            final p = versions.last['policy'];
            expect(input['version'], p['version']);
            p['active'] = input['active'];
            result = {'policy_id': p['id'], 'active': p['active']};
          } else {
            if (r.method == 'PATCH') expect(input['version'], 1);
            expect(input['threshold_minor'], 1450000);
            result = row(versions.length + 1);
            versions.add(result);
          }
        }
        r.response.headers.contentType = ContentType.json;
        r.response.write(jsonEncode({'data': result}));
        await r.response.close();
      });
      expect(await api.policies(session, member, 0), isEmpty);
      final one = await api.savePolicy(session, member, data, api.newIntent());
      final two = await api.savePolicy(
        session,
        member,
        data,
        api.newIntent(),
        previous: one,
      );
      expect(two.version, 2);
      expect(two.key, one.key);
      final off = await api.changePolicy(session, member, two, api.newIntent());
      expect(off.active, isFalse);
      await expectLater(
        api.changePolicy(session, member, two, api.newIntent()),
        throwsA(Problem.conflict),
      );
      expect(writes, ['POST', 'PATCH', 'POST']);
    },
  );
}
