import 'dart:convert';
import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';

const id = '0193bc5e-f780-7000-8000-000000000001',
    other = '0193bc5e-f780-7000-8000-000000000002';
final account = Session(
  accountId: other,
  id: other,
  accessToken: 'test-account',
  refreshToken: 'test-refresh',
  expiresAt: DateTime.utc(2035),
);
const contact = {
  'contact_type': 'EMERGENCY',
  'email': 'contact@example.test',
  'name': 'Neighbour',
};
const record = {
  ...contact,
  'created_at': '2026-03-03T08:30:00Z',
  'id': id,
  'verified': false,
};
const input = {
  'public_profile': false,
  'languages': ['en-NG', 'ig'],
  'accessibility_needs': ['CAPTIONS'],
  'timezone': 'Africa/Lagos',
  'preferred_channel': 'EMAIL',
  'marketing_opt_in': false,
};
const profile = {
  ...input,
  'account_id': id,
  'version': 0,
  'display_name': 'Owner',
  'updated_at': '2026-03-03T08:30:00Z',
};
Future<Gateway> fixture(Future<Object> Function(HttpRequest r) handler) async {
  final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
  final client = Gateway('http://127.0.0.1:${server.port}');
  addTearDown(client.close);
  addTearDown(() => server.close(force: true));
  server.listen((r) async {
    r.response.headers.contentType = ContentType.json;
    final Object data;
    if (r.uri.path.endsWith('/origin-access')) {
      data = {'origin': 'OWNER', 'access_token': 'fixture'};
    } else {
      expect(r.headers.value('authorization'), 'Bearer fixture');
      if (r.method != 'GET') expect(r.headers.value('idempotency-key'), id);
      data = await handler(r);
    }
    r.response.write(jsonEncode({'data': data}));
    await r.response.close();
  });
  return client;
}

void main() {
  test(
    'Read only personal checks reject contradictory permission results',
    () async {
      var allowed = false;
      final client = await fixture((r) async {
        expect(r.method, 'GET');
        expect(r.uri.path, '/api/v1/owner/account/status');
        return {
          'account_id': id,
          'status': 'ACTIVE',
          'activation_rule': 'EMAIL',
          'policy_version': 'v1',
          'identity_verification_status': 'PENDING',
          'gates': [
            {
              'action': 'SALE',
              'allowed': allowed,
              'missing': ['IDENTITY_VERIFIED'],
            },
          ],
        };
      });
      expect(
        (await client.ownerEligibility(account)).gates.single['allowed'],
        false,
      );
      allowed = true;
      await expectLater(
        client.ownerEligibility(account),
        throwsA(Problem.contract),
      );
    },
  );

  test(
    'Initial profile uses revision zero. An older draft cannot overwrite a saved change',
    () async {
      var version = 0;
      final client = await fixture((r) async {
        expect(r.uri.path, '/api/v1/owner/profile');
        if (r.method == 'PATCH') {
          expect(r.headers.value('if-match'), '"0"');
          expect(jsonDecode(await utf8.decoder.bind(r).join()), input);
          version++;
        }
        return {...profile, 'version': version};
      });
      final first = await client.personalProfile(account);
      final current = await client.personalProfile(
        account,
        before: first,
        input: input,
        key: id,
      );
      expect(current.version, 1);
      expect(current.raw['public_profile'], false);
      await expectLater(
        client.personalProfile(account, before: first, input: input, key: id),
        throwsA(Problem.conflict),
      );
      await expectLater(
        client.personalProfile(
          account,
          before: PersonalProfile({
            ...profile,
            'account_id': other,
            'version': 1,
          }),
          input: input,
          key: id,
        ),
        throwsA(Problem.conflict),
      );
      expect(version, 1);
    },
  );
  test(
    'Private contact requires compatible details and removal confirmation for the selected record',
    () async {
      var deletes = 0;
      final client = await fixture((r) async {
        if (r.method == 'DELETE') {
          expect(r.uri.path, '/api/v1/owner/profile/contacts/$id');
          deletes++;
          return {'id': deletes == 1 ? other : id, 'removed': true};
        }
        expect(r.uri.path, '/api/v1/owner/profile/contacts');
        if (r.method == 'GET') return [record];
        expect(jsonDecode(await utf8.decoder.bind(r).join()), contact);
        return record;
      });
      await expectLater(
        client.addPrivateContact(account, {
          ...contact,
          'contact_type': 'PHONE',
        }, id),
        throwsA(Problem.invalid),
      );
      final created = await client.addPrivateContact(account, contact, id);
      expect(created.raw['verified'], false);
      final saved = (await client.privateContacts(account)).single;
      expect(saved.title, 'Neighbour');
      await expectLater(
        client.removePrivateContact(account, saved, id),
        throwsA(Problem.contract),
      );
      expect(await client.removePrivateContact(account, saved, id), isTrue);
    },
  );
  test(
    'Unknown accessibility values cannot be erased by editing a partially understood profile',
    () {
      expect(
        () => PersonalProfile({
          ...profile,
          'accessibility_needs': ['UNKNOWN'],
        }),
        throwsA(Problem.contract),
      );
    },
  );
}
