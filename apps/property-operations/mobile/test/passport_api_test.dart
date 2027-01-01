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
final scope = PassportScope(access, place);
final session = Session(
  accountId: record,
  id: record,
  accessToken: 'test-scoped',
  refreshToken: 'test-refresh',
  expiresAt: DateTime.utc(2035),
  workspaceId: id,
  membershipVersion: 1,
);
InboxRow view() => {
  'audience': 'OWNER',
  'source': 'individual-owner',
  'property_id': source,
  'sections': {
    'known': true,
    'ownership_verified': true,
    'completed_maintenance': 3,
  },
  'notice': 'Limited to submitted evidence.',
  'components': <InboxRow>[],
};

void main() {
  test(
    'Personal register binds every row and rejects missing scope and foreign records',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() async {
        client.close();
        await server.close(force: true);
      });
      var invalid = '';
      server.listen((req) async {
        expect(req.method, 'GET');
        expect(req.headers.value('Authorization'), 'Bearer test-scoped');
        final path = '/api/v1/property-operations/personal/properties/$mapped';
        final root = req.uri.path == path;
        final output = req.response;
        output.headers.contentType = ContentType.json;
        if (root || invalid != 'header') {
          output.headers.add('X-Canonical-Property-ID', mapped);
        }
        if (root) {
          output.write(
            jsonEncode({
              'data': {'id': source},
            }),
          );
        } else {
          final section = RegisterSection.values.firstWhere(
            (v) => v.path == req.uri.pathSegments.last,
          );
          expect(req.uri.path, '$path/${section.path}');
          final ref = invalid == 'property' ? record : source;
          final row = {
            'id': record,
            'property_id': ref,
            section.nameKey: 'Record',
            section.statusKey: 'ACTIVE',
            'amount_minor': 10500,
            'period_end': '2027-01-02',
            'currency': 'NGN',
            'value': 2.5,
            'utility_account_id': record,
          };
          if (section == RegisterSection.ownership) {
            output.write(
              jsonEncode({
                'data': {
                  'property_id': ref,
                  'primary': row,
                  'previous_records': [],
                },
              }),
            );
          } else {
            if (section == RegisterSection.history) {
              expect(req.uri.queryParameters['limit'], '20');
            }
            if (section == RegisterSection.bills ||
                section == RegisterSection.readings) {
              expect(req.uri.queryParameters['utility_account_id'], record);
            }
            output.write(
              jsonEncode({
                'data': [row],
                'page': {'has_more': false},
              }),
            );
          }
        }
        await output.close();
      });
      for (final section in RegisterSection.values) {
        Future<RegisteredPage> read() => client.registerRows(
          session,
          scope,
          section,
          account:
              section == RegisterSection.bills ||
                  section == RegisterSection.readings
              ? record
              : null,
        );
        invalid = '';
        expect((await read()).items.single['id'], record);
        for (final reason in ['header', 'property']) {
          invalid = reason;
          await expectLater(read(), throwsA(Problem.contract));
        }
      }
      await expectLater(
        client.registerRows(
          session,
          scope,
          RegisterSection.units,
          account: source,
        ),
        throwsA(Problem.invalid),
      );
    },
  );

  test(
    'Construction paper checks current passport and keeps workspace credentials out of object storage',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final url = 'http://127.0.0.1:${server.port}';
      final client = Gateway(url);
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      var attached = true;
      int opened = 0;
      server.listen((req) async {
        if (req.uri.path == '/private') {
          expect(req.headers.value('Authorization'), isNull);
          req.response.add(utf8.encode('%PDF-1.7 fixture'));
        } else {
          expect(req.headers.value('Authorization'), 'Bearer test-scoped');
          req.response.headers.contentType = ContentType.json;
          if (req.uri.path.endsWith('/passport')) {
            req.response.headers.add('X-Canonical-Property-ID', mapped);
            final data = view();
            data['sections']['construction'] = [
              {
                'id': id,
                'papers': [
                  if (attached) {'id': record},
                ],
              },
            ];
            req.response.write(jsonEncode({'data': data}));
          } else {
            expect(
              req.uri.path,
              '/api/v1/property-operations/workspaces/$id/construction-files/$record',
            );
            opened++;
            req.response.write(
              jsonEncode({
                'data': {
                  'method': 'GET',
                  'expires_at': '2035-01-01T10:00:00Z',
                  'url': '$url/private',
                },
              }),
            );
          }
        }
        await req.response.close();
      });
      final bytes = await client.passportPaper(
        session,
        scope,
        id,
        record,
        CancelToken(),
      );
      expect(utf8.decode(bytes), '%PDF-1.7 fixture');
      attached = false;
      await expectLater(
        client.passportPaper(session, scope, id, record, CancelToken()),
        throwsA(Problem.denied),
      );
      expect(opened, 1);
    },
  );
  test(
    'Report consent stays separate from accepting the property record and checks the exact revision',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final item = <String, dynamic>{
        'id': id,
        'source': 'individual-owner',
        'property_ref': source,
        'mandate_id': mapped,
        'report_id': record,
        'manifest_digest': 'a' * 64,
        'title': 'Title report',
        'kind': 'TITLE_REPORT',
        'state': 'PROPOSED',
        'version': 2,
        'visibility': 'OWNER',
        'standing': 'CURRENT',
      };
      var wrong = false;
      final writes = <bool>[];
      server.listen((req) async {
        expect(req.headers.value('Authorization'), 'Bearer test-scoped');
        req.response.headers.contentType = ContentType.json;
        const base =
            '/api/v1/property-operations/personal/professional-services/passport-consents';
        if (req.method == 'GET') {
          expect(req.uri.path, base);
          expect(req.uri.queryParameters, {'limit': '20'});
          req.response.write(
            jsonEncode({
              'data': {
                'items': [item],
                'next_cursor': null,
              },
            }),
          );
        } else {
          expect(req.uri.path, '$base/$id');
          expect(req.headers.value('Idempotency-Key'), 'test-intent');
          final data = jsonDecode(await utf8.decoder.bind(req).join());
          final allow = data['allow'] as bool;
          writes.add(allow);
          expect(data, {'version': 2, 'allow': allow});
          req.response.write(
            jsonEncode({
              'data': {
                ...item,
                'property_ref': wrong ? id : source,
                'version': 3,
                'state': allow ? 'PROPOSED' : 'WITHDRAWN',
                'consented_at': '2025-01-01T10:00:00Z',
              },
            }),
          );
        }
        await req.response.close();
      });
      final page = await client.reportConsents(session, access, null);
      expect(page.write, isTrue);
      final accepted = await client.decideConsent(
        session,
        access,
        page.items.single,
        true,
        'test-intent',
      );
      expect(accepted['state'], 'PROPOSED');
      await expectLater(
        client.decideConsent(session, access, accepted, true, 'test-intent'),
        throwsA(Problem.conflict),
      );
      expect(
        (await client.decideConsent(
          session,
          access,
          {...item, 'state': 'ACCEPTED'},
          false,
          'test-intent',
        ))['state'],
        'WITHDRAWN',
      );
      wrong = true;
      await expectLater(
        client.decideConsent(session, access, item, true, 'test-intent'),
        throwsA(Problem.contract),
      );
      expect(writes, [true, false, true]);
    },
  );

  test(
    'Only a matching passport under the current workspace can be displayed or shared',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      var canonical = mapped, sourceId = source;
      final log = <String>[];
      server.listen((req) async {
        expect(req.headers.value('Authorization'), 'Bearer test-scoped');
        final path = req.uri.path;
        const base =
            '/api/v1/property-operations/personal/properties/$mapped/passport';
        expect(path, startsWith(base));
        log.add(path);
        req.response.headers.contentType = ContentType.json;
        req.response.headers.add('X-Canonical-Property-ID', canonical);
        InboxRow result = {...view(), 'property_id': sourceId};
        if (req.method == 'POST') {
          expect(req.headers.value('Idempotency-Key'), 'test-intent');
          final body =
              jsonDecode(await utf8.decoder.bind(req).join()) as InboxRow;
          if (path.endsWith('/grants')) {
            expect(body['grantee_id'], record);
            result = {
              ...body,
              'id': record,
              'property_id': source,
              'source': 'individual-owner',
              'ended_at': null,
            };
            req.response.statusCode = 201;
          } else {
            expect(path, '$base/cases/$record/answer');
            expect(body['version'], 2);
            result = {
              'id': record,
              'version': 2,
              'state': 'ANSWERED',
              'notice': 'Question',
              'can_answer': false,
              'can_appeal': false,
            };
          }
        }
        req.response.write(jsonEncode({'data': result}));
        await req.response.close();
      });
      Future<InboxRow> read() =>
          client.passportRead(session, scope, PassportTab.records);
      expect((await read())['property_id'], source);
      canonical = record;
      await expectLater(read(), throwsA(Problem.contract));
      canonical = mapped;
      sourceId = record;
      await expectLater(read(), throwsA(Problem.contract));
      sourceId = source;
      final share = {
        'grantee_id': record,
        'grantee_domain': 'marketplace',
        'purpose': 'Buyer checks',
        'expires_at': DateTime.now()
            .toUtc()
            .add(const Duration(days: 2))
            .toIso8601String(),
      };
      Future<InboxRow> send(InboxRow values) => client.passportCommand(
        session,
        scope,
        PassportTab.grants,
        'share',
        null,
        values,
        'test-intent',
      );
      expect((await send(share))['id'], record);
      final hold = {
        'id': record,
        'version': 2,
        'state': 'HELD',
        'notice': 'Question',
        'can_answer': true,
        'can_appeal': false,
      };
      await expectLater(
        client.passportCommand(
          session,
          scope,
          PassportTab.cases,
          'answer',
          hold,
          {'answer': 'Here is the deed', 'evidence': <String>[]},
          'test-intent',
        ),
        throwsA(Problem.contract),
      );
      final count = log.length;
      await expectLater(
        send({...share, 'expires_at': '2099-12-01T10:00:00Z'}),
        throwsA(Problem.invalid),
      );
      await expectLater(
        send({...share, 'grantee_domain': 'admin'}),
        throwsA(Problem.invalid),
      );
      await expectLater(
        client.passportCommand(
          session,
          scope,
          PassportTab.reviews,
          'review',
          null,
          {
            'intended_use': 'RENT',
            'evidence': [record, record],
          },
          'test-intent',
        ),
        throwsA(Problem.invalid),
      );
      final offer = {
        'id': record,
        'state': 'PROPOSED',
        'version': 2,
        'source': 'individual-owner',
        'property_ref': source,
        'report_id': id,
        'visibility': 'OWNER',
        'manifest_digest': 'a' * 64,
        'standing': 'CURRENT',
      };
      await expectLater(
        client.passportCommand(
          session,
          scope,
          PassportTab.offers,
          'ACCEPT',
          offer,
          {'visibility': 'PUBLIC', 'reason': 'Testing narrow scope'},
          'test-intent',
        ),
        throwsA(Problem.invalid),
      );
      expect(log.length, count);
    },
  );
  test(
    'Company content scope does not imply access to the private passport or writes',
    () {
      const company = Workspace(
        id: id,
        title: 'Business',
        kind: WorkspaceKind.business,
        status: 'ACTIVE',
        role: 'STAFF',
        verification: 'VERIFIED',
        membershipVersion: 1,
      );
      final member = MemberAuthority(id, record, {
        'account_id': record,
        'role_name': 'Reviewer',
        'status': 'ACTIVE',
        'grants': [
          {
            'scope_id': source,
            'scope_kind': 'PROPERTY',
            'inherit': false,
            'deny': false,
            'capability': 'content:read',
            'effective_at': '2025-01-01T10:00:00Z',
            'require_mfa': false,
          },
        ],
      });
      final restricted = PassportScope(InboxAccess(company, member), place);
      expect(restricted.can(PassportTab.reviews), isTrue);
      expect(restricted.can(PassportTab.cases), isTrue);
      expect(restricted.can(PassportTab.cases, write: true), isFalse);
      expect(
        () => restricted.base(session, PassportTab.records),
        throwsA(Problem.denied),
      );
      expect(
        () => restricted.base(session, PassportTab.grants, write: true),
        throwsA(Problem.denied),
      );
      expect(
        restricted.base(session, PassportTab.cases),
        endsWith('/business/properties/$mapped/passport'),
      );
    },
  );
}
