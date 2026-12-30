import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const org = '0193bc5e-f780-7000-8000-000000000001';
  const workspaceId = '0193bc5e-f780-7000-8000-000000000002';
  const other = '0193bc5e-f780-7000-8000-000000000003';
  final account = Session(
    accountId: other,
    id: workspaceId,
    accessToken: 'fixture-canonical',
    refreshToken: 'fixture-refresh',
    expiresAt: DateTime.now().add(const Duration(minutes: 10)),
  );
  Workspace workspace(String role) => Workspace(
    id: workspaceId,
    title: 'Fixture',
    kind: WorkspaceKind.business,
    status: 'ACTIVE',
    role: role,
    verification: 'VERIFIED',
    membershipVersion: 1,
  );
  test(
    'company profile rejects mismatched grants and scoped company records',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      var grants = 0, profiles = 0;
      server.listen((r) async {
        final res = r.response;
        res.headers.contentType = ContentType.json;
        if (r.uri.path.endsWith('/auth/origin-access')) {
          grants++;
          expect(jsonDecode(await utf8.decoder.bind(r).join()), {
            'origin': 'BUSINESS',
            'organisation_id': org,
          });
          res.write(
            jsonEncode({
              'data': {
                'origin': 'BUSINESS',
                'organisation_id': grants == 1 ? other : org,
                'access_token': 'fixture-company',
              },
            }),
          );
        } else {
          expect(r.uri.path, '/api/v1/business/organisation');
          expect(r.headers.value('Authorization'), 'Bearer fixture-company');
          profiles++;
          res.write(
            jsonEncode({
              'data': {'organisation_id': other},
            }),
          );
        }
        await res.close();
      });
      await expectLater(
        api.companyProfile(account, org),
        throwsA(Problem.denied),
      );
      expect(profiles, 0);
      await expectLater(
        api.companyProfile(account, org),
        throwsA(Problem.denied),
      );
      expect(profiles, 1);
    },
  );
  test(
    'restricted staff and a revoked membership cannot list invitations',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      var calls = 0;
      server.listen((r) async {
        calls++;
        expect(r.uri.path, '/api/v1/property-operations/workspaces/origins');
        r.response.headers.contentType = ContentType.json;
        r.response.write(
          jsonEncode({
            'data': {'items': []},
          }),
        );
        await r.response.close();
      });
      await expectLater(
        api.team(
          account,
          TeamContext.active(workspace('STAFF')),
          TeamSection.invitations,
          0,
        ),
        throwsA(Problem.denied),
      );
      expect(calls, 0);
      await expectLater(
        api.team(
          account,
          TeamContext.active(workspace('REPRESENTATIVE')),
          TeamSection.invitations,
          0,
        ),
        throwsA(Problem.denied),
      );
      expect(calls, 1);
    },
  );
}
