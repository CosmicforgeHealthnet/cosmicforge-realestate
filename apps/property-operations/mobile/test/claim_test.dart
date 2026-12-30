import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const home = '0193bc5e-f780-7000-8000-000000000001',
      company = '0193bc5e-f780-7000-8000-000000000002',
      id = '0193bc5e-f780-7000-8000-000000000003',
      consent = '0193bc5e-f780-7000-8000-000000000008';
  Workspace space(String role) => Workspace(
    id: role == 'OWNER' ? home : company,
    title: 'Test',
    kind: role == 'OWNER' ? WorkspaceKind.individual : WorkspaceKind.business,
    status: 'ACTIVE',
    role: role,
    verification: 'VERIFIED',
    membershipVersion: 1,
  );
  final owner = space('OWNER'),
      director = space('REPRESENTATIVE'),
      staff = space('STAFF');
  const item = {
    'title': 'Palm Court',
    'buyer_kind': 'PERSON',
    'buyer_name': 'Imani',
    'share_bps': 5000,
    'place': 'Lekki',
    'facts': {
      'payment': 'PENDING',
      'possession': 'PENDING',
      'registration': 'PENDING',
    },
    'title_state': 'PENDING',
  };
  const candidate = {
    ...item,
    'candidate_ref': id,
    'expected_version': 2,
    'consent_ref': consent,
    'closed_at': '2026-03-04T11:00:00Z',
  };
  const record = {
    ...item,
    'id': id,
    'version': 3,
    'updated_at': '2026-03-04T11:00:00Z',
    'workspace_id': home,
    'origin': 'OWNER',
    'state': 'REQUESTED',
    'next_actions': ['confirm', 'correct', 'withdraw'],
  };
  test(
    'Claims require a matching workspace, registration and actual next action',
    () {
      final mine = ClaimRow(record, ClaimView.mine);
      expect(mine.visible(owner), isTrue);
      expect(mine.visible(director), isFalse);
      expect(mine.actions, contains(ClaimAction.confirm));
      expect(mine.actions, isNot(contains(ClaimAction.contest)));
      final purchase = ClaimRow({
        ...candidate,
        'buyer_kind': 'COMPANY',
        'registration_number': 'RC-330',
      }, ClaimView.shared);
      expect(purchase.visible(owner), isFalse);
      expect(purchase.visible(staff, number: 'RC330'), isFalse);
      expect(purchase.visible(director, number: 'RC333'), isFalse);
      expect(purchase.visible(director, number: 'rc 330'), isTrue);
      expect(
        ClaimRow({
          ...record,
          'workspace_id': company,
        }, ClaimView.mine).visible(owner),
        isFalse,
      );
    },
  );
  test(
    'Start uses account bearer and checks purchase consent and version again before writing',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      final session = Session(
        accountId: company,
        id: id,
        accessToken: 'fixture-canonical',
        refreshToken: 'fixture-refresh',
        expiresAt: DateTime.now().add(const Duration(minutes: 10)),
      );
      final intent = api.newIntent();
      var writes = 0, stale = false;
      server.listen((r) async {
        final res = r.response;
        res.headers.contentType = ContentType.json;
        final body = await utf8.decoder.bind(r).join();
        expect(r.headers.value('Authorization'), 'Bearer fixture-canonical');
        Object result;
        if (r.uri.path.endsWith('/switch')) {
          result = {
            'workspace': {
              'id': home,
              'kind': 'INDIVIDUAL',
              'role': 'OWNER',
              'name': 'Personal',
              'membership_version': 1,
            },
            'session_id': id,
            'access_token': 'fixture-workspace',
            'access_token_expires_at': '2035-02-01T10:00:00Z',
          };
        } else if (r.uri.path.endsWith('/candidates')) {
          result = {
            'items': [
              {...candidate, if (stale) 'consent_ref': company},
            ],
            'waiting_at_marketplace': 0,
          };
        } else {
          expect(r.uri.path, '/api/v1/property-operations/property-claims');
          expect(r.headers.value('Idempotency-Key'), intent);
          expect(jsonDecode(body), {
            'candidate_ref': id,
            'expected_version': 2,
            'consent_ref': consent,
            'workspace_id': home,
          });
          writes++;
          result = record;
        }
        res.write(jsonEncode({'data': result}));
        await res.close();
      });
      final row = (await api.claimRows(
        session,
        owner,
        ClaimView.shared,
      )).rows.single;
      Future<Object> send(Workspace w) =>
          api.claimStep(session, w, row, ClaimAction.start, '', [], intent);
      expect((await send(owner) as ClaimRow).workspace, home);
      stale = true;
      await expectLater(send(owner), throwsA(Problem.conflict));
      await expectLater(send(staff), throwsA(Problem.denied));
      expect(writes, 1);
    },
  );
}
