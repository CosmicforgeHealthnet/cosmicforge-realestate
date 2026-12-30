import 'dart:convert';
import 'dart:io';
import 'support/historical/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/fake_api.dart';

const prefix = '/api/v1/property-operations';
const email = 'client@example.invalid';
const secret = 'sample-input';
const originTokens = {
  'access_token': 'origin-access',
  'refresh_token': 'must-never-be-forwarded',
};
const member = {
  'id': personal,
  'name': 'My portfolio',
  'kind': 'INDIVIDUAL',
  'role': 'OWNER',
  'membership_version': 1,
};
const record = {'id': home, 'version': 1, 'state': 'VERIFIED'};

typedef Json = Map<String, dynamic>;
String get expiry =>
    DateTime.now().toUtc().add(const Duration(minutes: 10)).toIso8601String();
Json tokens([String rotation = 'refresh']) => {
  'account_id': account,
  'session_id': sessionId,
  'token_type': 'Bearer',
  'access_token': 'account-access',
  'refresh_token': rotation,
  'access_token_expires_at': expiry,
  'refresh_token_expires_at': expiry,
};
Json switched([int version = 1]) => {
  'workspace': {...member, 'membership_version': version},
  'session_id': sessionId,
  'access_token': 'scope-access',
  'access_token_expires_at': expiry,
};

void main() {
  late HttpServer server;
  late HistoricalGateway api;
  final replies = <({int status, Json data})>[];
  String? binding;
  final calls =
      <({String path, Json body, String? auth, String? key, bool forged})>[];
  void reply(Json body, [int status = 200]) =>
      replies.add((status: status, data: body));
  setUp(() async {
    replies.clear();
    binding = null;
    calls.clear();
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    api = HistoricalGateway('http://127.0.0.1:${server.port}');
    server.listen((request) async {
      final payload = await utf8.decoder.bind(request).join();
      calls.add((
        path: '${request.method} ${request.uri}',
        body: payload.isEmpty
            ? <String, dynamic>{}
            : jsonDecode(payload) as Json,
        auth: request.headers.value('Authorization'),
        key: request.headers.value('Idempotency-Key'),
        forged: [
          'X-Workspace-ID',
          'X-User-ID',
          'X-Service-Authorization',
          'X-Organization-ID',
        ].any((h) => request.headers[h] != null),
      ));
      final next = replies.isEmpty
          ? (status: 500, data: <String, dynamic>{})
          : replies.removeAt(0);
      final out = request.response;
      out.statusCode = next.status;
      if (binding case final id?) {
        out.headers.set('X-Canonical-Property-ID', id);
        binding = null;
      }
      if (next.status == 307) {
        out.headers.set(HttpHeaders.locationHeader, '/redirect');
      }
      out.headers.contentType = ContentType.json;
      if (next.status != 204) {
        out.write(
          jsonEncode({next.status < 300 ? 'data' : 'error': next.data}),
        );
      }
      await out.close();
    });
  });
  tearDown(() async {
    api.close();
    await server.close(force: true);
    expect(replies, isEmpty);
    expect(calls.any((x) => x.forged), isFalse);
  });
  test(
    'Owner sign-in, MFA, exchange, cursor page, switch and property reads send only scoped bearers',
    () async {
      reply({
        'status': 'MFA_REQUIRED',
        'mfa': {
          'methods': ['EMAIL', 'TOTP'],
          'mfa_token': 'challenge',
        },
      });
      final pending =
          await api.signIn(Origin.owner, email, secret) as Challenge;
      expect(calls.single.path, 'POST /api/v1/owner/auth/login');
      expect(calls.single.body, {'email': email, 'password': secret});
      reply({'challenge_id': office}, 202);
      await api.sendCode(pending, 'EMAIL');
      expect(calls.last.path, 'POST /api/v1/owner/auth/mfa/send');
      reply({
        'status': 'AUTHENTICATED',
        'account': {'status': 'ACTIVE'},
        'tokens': originTokens,
      });
      reply(tokens());
      final accountSession = await api.exchange(
        await api.verify(pending, 'EMAIL', '100020'),
      );
      expect(calls[2].body, {
        'method': 'EMAIL',
        'mfa_token': 'challenge',
        'code': '100020',
      });
      expect(calls.last.path, 'POST $prefix/auth/exchange');
      expect(calls.last.body, {
        'origin': 'OWNER',
        'access_token': 'origin-access',
      });
      expect(calls.every((r) => r.auth == null), isTrue);
      reply({
        'items': [member],
        'next_cursor': personal,
      });
      reply({
        'items': [
          {...member, 'id': business, 'kind': 'BUSINESS', 'role': 'STAFF'},
        ],
      });
      final list = await api.workspaces(accountSession);
      expect(list.last.role, 'STAFF');
      expect(calls.last.path, 'GET $prefix/workspaces?after=$personal');
      reply(switched());
      final scope = await api.switchTo(accountSession, personal);
      expect(calls.last.path, 'POST $prefix/workspaces/$personal/switch');
      expect(calls.last.auth, 'Bearer account-access');
      reply({
        'items': [record],
      });
      expect((await api.properties(scope.session)).single.id, home);
      expect(calls.last.path, 'GET $prefix/workspaces/$personal/properties');
      expect(calls.last.auth, 'Bearer scope-access');
      reply(record);
      expect((await api.property(scope.session, home)).status, 'VERIFIED');
      expect(calls.last.path, 'GET $prefix/properties/$home');
      expect(calls.last.auth, 'Bearer scope-access');
      reply({}, 204);
      await api.logout(scope.session);
      expect(calls.last.path, 'POST $prefix/auth/logout');
      expect(calls.last.auth, 'Bearer scope-access');
    },
  );
  test(
    'legacy Business recovery exchange cannot reuse Owner response shape',
    () async {
      reply({'mfa_required': true, 'mfa_kind': 'TOTP', 'mfa_token': 'mfa'});
      final challenge =
          await api.signIn(Origin.business, email, secret) as Challenge;
      expect(calls.last.path, 'POST /api/v1/business/auth/login');
      reply(originTokens);
      reply(tokens());
      await api.exchange(
        await api.verify(challenge, 'RECOVERY_CODE', 'fictional'),
      );
      expect(calls[1].path, 'POST /api/v1/business/auth/mfa/verify');
      expect(calls[1].body, {
        'mfa_token': 'mfa',
        'code': 'fictional',
        'recovery': true,
      });
      expect(calls.last.body, {
        'origin': 'BUSINESS',
        'access_token': 'origin-access',
      });
    },
  );
  test(
    'Owner enrollment waits for contact confirmation before exchange',
    () async {
      reply({
        'status': 'AUTHENTICATED',
        'account': {'status': 'PENDING_VERIFICATION'},
        'tokens': originTokens,
        'email_verification': {'challenge_id': office},
      }, 201);
      final pending = await api.register(
        const Registration(Origin.owner, 'Test', email, secret, ''),
      );
      expect(calls.single.path, 'POST /api/v1/owner/auth/register');
      expect(calls.single.body, {
        'email': email,
        'display_name': 'Test',
        'password': secret,
      });
      reply({'status': 'ACTIVE'});
      reply(tokens());
      await api.exchange(
        await api.verify(pending.challenge!, 'EMAIL', '100020'),
      );
      expect(calls[1].path, 'POST /api/v1/owner/me/email/verification/confirm');
      expect(calls[1].auth, 'Bearer origin-access');
      expect(calls[1].body, {'challenge_id': office, 'code': '100020'});
      expect(calls.last.path, 'POST $prefix/auth/exchange');
    },
  );
  test(
    'Business registration creates draft only and supplies an idempotency key',
    () async {
      reply({
        'account_id': account,
        'organisation_id': business,
        'organisation_state': 'DRAFT',
      }, 201);
      final draft = await api.register(
        const Registration(Origin.business, 'Test', email, secret, 'Portfolio'),
      );
      expect(calls.single.path, 'POST /api/v1/business/auth/register');
      expect(calls.single.key, isNotEmpty);
      expect(calls.single.body['organisation_name'], 'Portfolio');
      expect(draft.status, 'DRAFT');
      expect(api.available, {
        Enrollment.register,
        Enrollment.personal,
        Enrollment.organisation,
      });
    },
  );
  test('rotation switches anew and refuses a changed membership', () async {
    final old = FakeApi().session(personal);
    reply(tokens('renewed'));
    reply(switched());
    final fresh = await api.refresh(old);
    expect(calls.first.path, 'POST $prefix/auth/refresh');
    expect(calls.first.auth, isNull);
    expect(calls.first.body, {'refresh_token': old.refreshToken});
    expect(calls.last.path, 'POST $prefix/workspaces/$personal/switch');
    expect(fresh.accessToken, 'scope-access');
    expect(fresh.refreshToken, 'renewed');
    reply(tokens('next'));
    reply(switched(2));
    await expectLater(api.refresh(fresh), throwsA(Problem.revoked));
  });
  test(
    'reject malformed grants, cursor, session, mismatched property, or unscoped request',
    () async {
      final old = FakeApi().session();
      expect(() => api.properties(old), throwsA(Problem.denied));
      expect(calls, isEmpty);
      reply({
        'items': [
          {...member, 'role': 'SUPERUSER'},
        ],
      });
      await expectLater(api.workspaces(old), throwsA(Problem.contract));
      reply({
        'items': [member],
        'next_cursor': business,
      });
      await expectLater(api.workspaces(old), throwsA(Problem.contract));
      reply({...switched(), 'session_id': home});
      await expectLater(api.switchTo(old, personal), throwsA(Problem.contract));
      reply(record);
      await expectLater(
        api.property(FakeApi().session(personal), office),
        throwsA(Problem.contract),
      );
    },
  );
  test(
    'no fallback on denied credentials, redirect, revocation or unlinked account',
    () async {
      reply({'message': secret}, 401);
      await expectLater(
        api.signIn(Origin.business, email, secret),
        throwsA(Problem.credentials),
      );
      expect(calls, hasLength(1));
      reply({}, 307);
      await expectLater(
        api.signIn(Origin.owner, email, secret),
        throwsA(Problem.unavailable),
      );
      expect(calls, hasLength(2));
      reply({'code': 'SESSION_REVOKED'}, 401);
      await expectLater(
        api.workspaces(FakeApi().session()),
        throwsA(Problem.revoked),
      );
      reply({'mfa_required': false, 'tokens': originTokens});
      reply({}, 409);
      await expectLater(
        api.exchange(
          await api.signIn(Origin.business, email, secret) as OriginProof,
        ),
        throwsA(Problem.linking),
      );
      expect(calls, hasLength(5));
    },
  );
  test(
    'no credentials sent to missing, insecure, embedded-user or path gateway',
    () async {
      for (final value in [
        '',
        'http://example.invalid',
        'https://user@example.invalid',
        'https://example.invalid/api',
        'https://example.invalid?value=1',
      ]) {
        final disabled = HistoricalGateway(value);
        await expectLater(
          disabled.signIn(Origin.owner, email, secret),
          throwsA(Problem.configuration),
        );
        disabled.close();
      }
      expect(calls, isEmpty);
    },
  );

  test(
    'bootstrap is explicit and opt-in secondary proof never exchanges itself',
    () async {
      reply({'mfa_required': false, 'tokens': originTokens});
      final proof =
          await api.signIn(Origin.business, email, secret) as OriginProof;
      expect(calls, hasLength(1));
      reply(tokens());
      final primary = await api.exchange(proof, createAccount: true);
      expect(calls.last.body, {
        'origin': 'BUSINESS',
        'access_token': 'origin-access',
        'create_account': true,
      });
      final other = OriginProof(Origin.owner, 'other-access');
      await expectLater(
        api.link(primary, other, consent: false),
        throwsA(Problem.invalid),
      );
      expect(calls, hasLength(2));
      reply({}, 204);
      await api.link(primary, other, consent: true);
      expect(calls.last.auth, 'Bearer account-access');
      expect(calls.last.path, 'POST $prefix/auth/link');
      expect(calls.last.body, {
        'origin': 'OWNER',
        'access_token': 'other-access',
        'consent': true,
      });
      reply({}, 200);
      await expectLater(
        api.link(primary, other, consent: true),
        throwsA(Problem.contract),
      );
      expect(other.toString(), isNot(contains('other-access')));
    },
  );
  test(
    'pending Owner sign-in requests email verification with valid JSON before exchange',
    () async {
      reply({
        'status': 'AUTHENTICATED',
        'account': {'status': 'PENDING_VERIFICATION'},
        'tokens': originTokens,
      });
      reply({'challenge_id': home}, 202);
      final challenge =
          await api.signIn(Origin.owner, email, secret) as Challenge;
      expect(challenge.contactId, home);
      expect(calls.last.auth, 'Bearer origin-access');
      expect(calls.last.path, 'POST /api/v1/owner/me/email/verification');
    },
  );

  test(
    'property detail selects the exact feature route, normalizes known fields and rejects misbinding',
    () async {
      final fixture = FakeApi();
      const common = {'id': home, 'version': 4, 'timezone': 'Africa/Lagos'};
      const own = {
        ...common,
        'title': 'House',
        'property_type': 'HOUSE',
        'status': 'ACTIVE',
        'category': 'RESIDENTIAL',
        'ownership': {'name': 'redact'},
      };
      const node = {
        ...common,
        'name': 'Block',
        'kind': 'PROPERTY',
        'state': 'ACTIVE',
        'verification': {'status': 'UNVERIFIED'},
        'created_by': 'redact',
      };
      reply(own);
      final a = await api.details(
        fixture.session(personal),
        WorkspaceKind.individual,
        home,
      );
      expect(a.title, 'House');
      expect(a.category, 'RESIDENTIAL');
      expect(a.verification, isNull);
      expect(calls.last.path, 'GET $prefix/personal/properties/$home');
      expect(calls.last.auth, 'Bearer token-0-$personal');
      reply(node);
      final b = await api.details(
        fixture.session(business),
        WorkspaceKind.business,
        home,
      );
      expect(b.title, 'Block');
      expect(b.category, isNull);
      expect(b.verification, 'UNVERIFIED');
      expect(calls.last.path, 'GET $prefix/business/properties/$home');
      expect(calls.last.auth, 'Bearer token-0-$business');
      reply({...node, 'id': office});
      await expectLater(
        api.details(fixture.session(business), WorkspaceKind.business, home),
        throwsA(Problem.contract),
      );
      binding = home;
      reply({...node, 'id': office});
      final mapped = await api.details(
        fixture.session(business),
        WorkspaceKind.business,
        home,
      );
      expect(mapped.id, home);
      expect(mapped.sourceId, office);
      binding = office;
      reply(node);
      await expectLater(
        api.details(fixture.session(business), WorkspaceKind.business, home),
        throwsA(Problem.contract),
      );
      reply({...node, 'kind': 'ROOM'});
      await expectLater(
        api.details(fixture.session(business), WorkspaceKind.business, home),
        throwsA(Problem.contract),
      );
      reply({}, 403);
      await expectLater(
        api.details(fixture.session(personal), WorkspaceKind.individual, home),
        throwsA(Problem.denied),
      );
    },
  );

  test(
    'Business inventory requires the canonical header and matching source root',
    () async {
      final session = FakeApi().session(business);
      const details = PropertyDetails(
        id: home,
        sourceId: office,
        title: 'Block',
        status: 'ACTIVE',
        timezone: 'Africa/Lagos',
        version: 1,
        kind: WorkspaceKind.business,
      );
      const room = {
        'id': personal,
        'name': 'Room 12',
        'kind': 'ROOM',
        'state': 'ACTIVE',
        'version': 3,
        'parent_id': office,
        'room_type_id': account,
        'attributes': {'private': 'must not be retained'},
      };
      const page = {
        'root_id': office,
        'items': [room],
        'offset': 50,
        'limit': 50,
        'active_counts_on_page': {'ROOM': 1},
      };
      Future<InventoryPage> read() =>
          api.inventory(session, details, offset: 50);
      binding = home;
      reply(page);
      final result = await read();
      expect(
        calls.single.path,
        'GET $prefix/business/inventory-nodes/$home/hierarchy?offset=50',
      );
      expect(calls.single.auth, 'Bearer token-0-$business');
      expect(calls.single.body, isEmpty);
      expect(result.propertyId, home);
      expect(result.offset, 50);
      expect(result.nodes.single.name, 'Room 12');
      expect(result.nodes.single.parentId, office);
      expect(result.nodes.single.roomTypeId, account);
      expect(result.hasNext, isFalse);
      expect(result.hasPrevious, isTrue);
      expect(() => result.nodes.clear(), throwsUnsupportedError);

      // Detail's same-ID compatibility fallback must not apply to a graph.
      reply({...page, 'id': home});
      await expectLater(read(), throwsA(Problem.contract));
      binding = office;
      reply(page);
      await expectLater(read(), throwsA(Problem.contract));
      for (final patch in <Json>[
        {'root_id': home},
        {'root_id': 3},
        {'offset': 0},
        {'offset': 50.0},
        {'limit': 25},
        {
          'items': [room, room],
        },
        {'items': null},
        for (final invalid in <Json>[
          {'id': 'bad'},
          {'parent_id': personal},
          {'room_type_id': false},
          {'version': 0},
          {'state': 'redacted'},
          {'name': {}},
          {'kind': 'STAFF'},
        ])
          {
            'items': [
              {...room, ...invalid},
            ],
          },
      ]) {
        binding = home;
        reply({...page, ...patch});
        await expectLater(read(), throwsA(Problem.contract));
      }
      final count = calls.length;
      for (final offset in [-50, 1, 100050]) {
        await expectLater(
          api.inventory(session, details, offset: offset),
          throwsA(Problem.invalid),
        );
      }
      await expectLater(
        api.inventory(FakeApi().session(), details, offset: 0),
        throwsA(Problem.denied),
      );
      expect(calls, hasLength(count));
    },
  );

  test(
    'Business memberships honor effective dates before selection and verified import',
    () async {
      const effective = '2020-01-01T00:00:00Z';
      final proof = OriginProof(Origin.business, 'account-access');
      reply({
        'items': [
          {
            'organisation_id': office,
            'name': 'Selected company',
            'status': 'ACTIVE',
            'effective_at': effective,
          },
          {
            'organisation_id': home,
            'name': 'Expired',
            'status': 'ACTIVE',
            'effective_at': effective,
            'expires_at': effective,
          },
          {
            'organisation_id': account,
            'name': 'Invited',
            'status': 'INVITED',
            'effective_at': effective,
          },
        ],
      });
      expect((await api.organisations(proof)).single.id, office);
      expect(calls.last.path, 'GET /api/v1/business/memberships?offset=0');
      expect(calls.last.auth, 'Bearer account-access');
      reply({'access_token': 'org-scoped'});
      final chosen = await api.selectOrganisation(proof, office);
      expect(chosen.organisationId, office);
      expect(calls.last.path, 'POST /api/v1/business/auth/organisation');
      expect(calls.last.body, {'organisation_id': office});
      reply(tokens());
      final session = await api.exchange(chosen);
      expect(calls.last.body, {
        'origin': 'BUSINESS',
        'access_token': 'org-scoped',
      });
      reply({...member, 'id': business, 'kind': 'BUSINESS'});
      expect(
        (await api.importWorkspace(session, Origin.business)).id,
        business,
      );
      expect(calls.last.path, 'POST $prefix/workspaces/import-origin');
      expect(calls.last.body, {'origin': 'BUSINESS'});
      expect(calls.last.auth, 'Bearer account-access');
    },
  );

  test(
    'source property import sends only the selected source and explicit UUID',
    () async {
      final fixture = FakeApi();
      reply(record);
      final imported = await api.importProperty(
        fixture.session(personal),
        Origin.owner,
        office,
      );
      expect(imported.id, home);
      expect(
        calls.single.path,
        'POST $prefix/workspaces/$personal/properties/import-origin',
      );
      expect(calls.single.auth, 'Bearer token-0-$personal');
      expect(calls.single.body, {
        'origin': 'OWNER',
        'source_property_id': office,
      });
      await expectLater(
        api.importProperty(fixture.session(), Origin.owner, home),
        throwsA(Problem.denied),
      );
      expect(calls, hasLength(1));
    },
  );

  test(
    'account origin labels can only come from the current authenticated account',
    () async {
      final session = FakeApi().session(personal);
      const identity = {
        'id': account,
        'state': 'ACTIVE',
        'version': 2,
        'origins': ['BUSINESS', 'OWNER'],
      };
      reply(identity);
      final status = await api.account(session);
      expect(status.origins, {Origin.business, Origin.owner});
      expect(calls.single.path, 'GET $prefix/account');
      expect(calls.single.auth, 'Bearer token-0-$personal');
      reply({...identity, 'id': office});
      await expectLater(api.account(session), throwsA(Problem.contract));
      reply({...identity, 'state': 'SUSPENDED'});
      await expectLater(api.account(session), throwsA(Problem.revoked));
    },
  );
  const invite = 'cfbi_0123456789012345678901234567890123456789012';
  const accepted = {
    'staff_id': sessionId,
    'organisation_id': office,
    'account_id': account,
    'status': 'ACTIVE',
    'login_required': true,
  };
  test(
    'Business staff activation and existing account acceptance use separate credentials',
    () async {
      reply(accepted);
      await api.acceptStaffInvite(
        const StaffInvite.provisional(invite, 'Alex', secret),
      );
      expect(
        calls.single.path,
        'POST /api/v1/business/staff/invitations/accept',
      );
      expect(calls.single.auth, isNull);
      expect(calls.single.body, {
        'invitation_token': invite,
        'password': secret,
        'display_name': 'Alex',
      });
      reply(accepted);
      final existing = OriginProof(Origin.business, 'original');
      await api.acceptStaffInvite(
        const StaffInvite.existing(invite),
        existing: existing,
      );
      expect(calls.last.path, calls.first.path);
      expect(calls.last.auth, 'Bearer original');
      expect(calls.last.body, {'invitation_token': invite});
      await expectLater(
        api.acceptStaffInvite(
          const StaffInvite.existing(invite),
          existing: OriginProof(Origin.owner, 'bad'),
        ),
        throwsA(Problem.denied),
      );
      await expectLater(
        api.acceptStaffInvite(
          const StaffInvite.provisional(invite, 'Alex', secret),
          existing: existing,
        ),
        throwsA(Problem.invalid),
      );
      await expectLater(
        api.acceptStaffInvite(
          const StaffInvite.existing(
            'https://invalid/#invitation_token=$invite',
          ),
          existing: existing,
        ),
        throwsA(Problem.invalid),
      );
      expect(calls, hasLength(2));
    },
  );
  test(
    'staff acceptance never assumes access on revoked, expired or malformed receipts',
    () async {
      const attempt = StaffInvite.provisional(invite, 'Alex', secret);
      for (final invalid in [
        {...accepted, 'staff_id': 'staff'},
        {...accepted, 'login_required': false},
        {...accepted, 'status': 'INVITED'},
      ]) {
        reply(invalid);
        await expectLater(
          api.acceptStaffInvite(attempt),
          throwsA(Problem.contract),
        );
      }
      reply(accepted, 202);
      await expectLater(
        api.acceptStaffInvite(attempt),
        throwsA(Problem.contract),
      );
      reply({'code': 'INVITATION_UNAVAILABLE'}, 409);
      await expectLater(
        api.acceptStaffInvite(attempt),
        throwsA(Problem.invitation),
      );
      reply({'code': 'AUTHENTICATION_REQUIRED'}, 401);
      await expectLater(
        api.acceptStaffInvite(attempt),
        throwsA(Problem.invitation),
      );
    },
  );
  test(
    'authenticator setup uses only an unscoped password-authenticated Business session',
    () async {
      final source = OriginProof(Origin.business, 'auth', setupOffered: true);
      final method = {
        'kind': 'TOTP',
        'method_id': office,
        'secret': 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567',
        'expires_at': expiry,
      };
      reply(method, 201);
      final pending = await api.startAuthenticator(source, secret);
      expect(pending.toString(), isNot(contains(pending.secret)));
      expect(calls.first.auth, 'Bearer auth');
      expect(calls.first.path, 'POST /api/v1/business/auth/mfa/enrol');
      expect(calls.first.body, {'kind': 'TOTP', 'password': secret});
      final codes = List.generate(
        8,
        (i) => 'abcde-abcd${String.fromCharCode(97 + i)}',
      );
      reply({'recovery_codes': codes});
      expect(await api.confirmAuthenticator(source, '000123'), codes);
      expect(calls.last.path, 'POST /api/v1/business/auth/mfa/confirm');
      expect(calls.last.auth, 'Bearer auth');
      expect(calls.last.body, {'code': '000123'});
      reply({
        'recovery_codes': [...codes.take(7), codes.first],
      });
      await expectLater(
        api.confirmAuthenticator(source, '123456'),
        throwsA(Problem.contract),
      );
      reply({...method, 'kind': 'EMAIL'}, 201);
      await expectLater(
        api.startAuthenticator(source, secret),
        throwsA(Problem.contract),
      );
      await expectLater(
        api.startAuthenticator(OriginProof(Origin.owner, 'auth'), secret),
        throwsA(Problem.denied),
      );
      await expectLater(
        api.startAuthenticator(
          OriginProof(Origin.business, 'scoped', organisationId: office),
          secret,
        ),
        throwsA(Problem.denied),
      );
      expect(calls, hasLength(4));
    },
  );
}
