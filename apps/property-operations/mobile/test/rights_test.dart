import 'dart:convert';
import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/owner_grants.dart';
import 'sale_test.dart' show account, personal, property, record, id, checkId;

void main() {
  test('Only explicit representative capabilities are offered', () {
    expect(delegable, contains('property.view'));
    for (final value in [
      'ownership.transfer',
      'ownership.manage',
      'payout.manage',
      'sale.manage',
      'manager.assign',
      'property.archive',
    ]) {
      expect(delegable, isNot(contains(value)));
    }
  });
  test(
    'Role changes bind each property, invitation, capability and consent to a fresh account read',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      const owner = '/api/v1/owner',
          site = '$owner/properties/$property',
          mine = '$owner/consents',
          invites = '$owner/co-owner-invitations';
      const base = {
        'party_id': id,
        'property_id': property,
        'property_title': 'Test property',
        'party_role': 'CO_OWNER',
        'capabilities': <String>[],
        'share_bps': 2500,
      };
      const proposed = {
        'action_type': 'OWNERSHIP_TRANSFER',
        'target_type': 'property',
        'target_id': property,
      };
      final consent = <String, dynamic>{
        ...proposed,
        'id': record,
        'property_id': property,
        'party_id': id,
        'decision': 'PENDING',
        'expires_at': '2035-09-10T09:30:00Z',
      };
      const data = {
        'email': 'delegate@example.test',
        'display_name': 'Test delegate',
        'party_role': 'AUTHORIZED_REPRESENTATIVE',
        'capabilities': ['property.view'],
        'valid_until': '2035-09-10T09:30:00Z',
      };
      final party = <String, dynamic>{
        ...data,
        'invite_email': data['email'],
        'id': checkId,
        'linked': false,
        'status': 'INVITED',
      };
      final primary = <String, dynamic>{
        'id': id,
        'display_name': 'Test owner',
        'party_role': 'OWNER',
        'status': 'ACTIVE',
        'linked': true,
        'capabilities': <String>[],
      };
      final writes = <String>[];
      server.listen((r) async {
        final path = r.uri.path, token = r.headers.value('Authorization');
        final body = await utf8.decoder.bind(r).join();
        Object? answer;
        if (path.endsWith('/switch')) {
          expect(token, 'Bearer test-account');
          answer = {
            'session_id': record,
            'access_token': 'scope',
            'access_token_expires_at': DateTime.now()
                .toUtc()
                .add(const Duration(minutes: 10))
                .toIso8601String(),
            'workspace': {
              'id': id,
              'kind': 'INDIVIDUAL',
              'name': 'Personal',
              'role': 'OWNER',
              'membership_version': 1,
            },
          };
        } else if (path.endsWith('/origin-access')) {
          expect(token, 'Bearer test-account');
          answer = {'origin': 'OWNER', 'access_token': 'fixture'};
        } else {
          expect(token, 'Bearer fixture');
          if (r.method == 'GET') {
            if (path == '$site/ownership') {
              answer = {
                'property_id': property,
                'primary': {'status': 'VERIFIED'},
                'parties': [primary, party],
              };
            } else if (path == invites) {
              answer = [base];
            } else if (path == mine || path == '$site/consents') {
              answer = [consent];
            }
          } else {
            writes.add(path);
            expect(r.headers.value('idempotency-key'), isNotNull);
            if (path == '$site/co-owners') {
              expect(jsonDecode(body), data);
              answer = party;
            }
            if (path == '$site/co-owners/$checkId') {
              expect(r.method, 'DELETE');
              answer = {...party, 'status': 'REVOKED'};
            }
            if (path == '$invites/$id/accept' ||
                path == '$invites/$id/decline') {
              final yes = path.endsWith('/accept');
              answer = {
                ...base,
                'id': id,
                'display_name': 'Invitee',
                'status': yes ? 'ACTIVE' : 'REVOKED',
                'linked': yes,
              };
            }
            if (path == '$site/consents') {
              expect(jsonDecode(body), proposed);
              answer = {
                ...proposed,
                'satisfied': false,
                'threshold': 'ALL',
                'consents': [consent],
              };
            }
            if (path == '$mine/$record/decision') {
              answer = {...consent, 'decision': jsonDecode(body)['decision']};
            }
          }
        }
        expect(answer, isNotNull);
        r.response.headers.contentType = ContentType.json;
        r.response.write(
          jsonEncode({
            'data': answer,
            'page': {'has_more': false},
          }),
        );
        await r.response.close();
      });
      Future<String> send(RightsTask a, InboxRow payload, {InboxRow? row}) =>
          client.updateRights(
            account,
            personal,
            property,
            a,
            payload,
            client.newIntent(),
            row: row,
            status: 'VERIFIED',
          );
      await expectLater(
        send(RightsTask.add, {
          ...data,
          'capabilities': ['ownership.transfer'],
        }),
        throwsA(Problem.invalid),
      );
      await expectLater(
        send(RightsTask.remove, {}, row: primary),
        throwsA(Problem.denied),
      );
      await expectLater(
        send(RightsTask.ask, {...proposed, 'target_id': id}),
        throwsA(Problem.invalid),
      );
      await expectLater(
        send(
          RightsTask.approve,
          {'decision': 'APPROVED'},
          row: {...consent, 'target_id': checkId},
        ),
        throwsA(Problem.conflict),
      );
      expect(writes, isEmpty);
      expect(await send(RightsTask.add, data), contains('INVITED'));
      expect(
        await send(RightsTask.remove, {}, row: party),
        contains('REVOKED'),
      );
      final invitation = (await client.roleInvitations(
        account,
        personal,
      )).single;
      expect(
        await send(RightsTask.accept, {}, row: invitation),
        contains('ACTIVE'),
      );
      expect(
        await send(RightsTask.decline, {}, row: invitation),
        contains('REVOKED'),
      );
      expect(
        await send(RightsTask.ask, proposed),
        contains('Awaiting consent'),
      );
      expect(
        (await client.consentsFor(
          account,
          personal,
          property: property,
        )).single['decision'],
        'PENDING',
      );
      expect(
        await send(RightsTask.reject, {'decision': 'REJECTED'}, row: consent),
        contains('REJECTED'),
      );
      consent['decision'] = 'REJECTED';
      await expectLater(
        send(RightsTask.approve, {'decision': 'APPROVED'}, row: consent),
        throwsA(Problem.conflict),
      );
      expect(writes.length, 6);
    },
  );
}
