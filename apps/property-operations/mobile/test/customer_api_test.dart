import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

const id = '0193bc5e-f780-7000-8000-000000000001',
    source = '0193bc5e-f780-7000-8000-000000000002',
    other = '0193bc5e-f780-7000-8000-000000000003',
    thread = '0193bc5e-f780-7000-8000-000000000004';
const personal = Workspace(
  id: id,
  title: 'My home',
  kind: WorkspaceKind.individual,
  status: 'ACTIVE',
  role: 'OWNER',
  verification: 'VERIFIED',
  membershipVersion: 1,
);
const company = Workspace(
  id: other,
  title: 'Company',
  kind: WorkspaceKind.business,
  status: 'ACTIVE',
  role: 'STAFF',
  verification: 'VERIFIED',
  membershipVersion: 1,
);
final owner = InboxAccess(personal, null);
final session = Session(
  accountId: other,
  id: thread,
  accessToken: 'test-scoped',
  refreshToken: 'test-refresh',
  expiresAt: DateTime.utc(2035),
  workspaceId: id,
  membershipVersion: 1,
);
const stamp = '2025-01-01T10:00:00Z';
InboxRow place() => {
  'origin': 'OWNER',
  'source_property_id': source,
  'property_id': other,
  'name': 'Acacia Court',
};
InboxRow info() => {
  'id': thread,
  'kind': 'viewing',
  'record_id': id,
  'property_id': source,
  'customer_name': 'Kemi',
  'title': 'Viewing',
  'open': true,
  'unread': 1,
  'version': 1,
  'i_shared_contact': false,
  'they_shared_contact': true,
  'their_contact': 'hidden',
  'created_at': stamp,
};
InboxRow page() => {
  'conversation': info(),
  'messages': [
    {
      'id': id,
      'mine': false,
      'side': 'CUSTOMER',
      'files': 0,
      'warnings': ['PAYMENT_OUTSIDE'],
      'body': 'Please confirm the floor plan.',
      'created_at': stamp,
    },
  ],
  'calls': <InboxRow>[],
};

void main() {
  test(
    'Tenant works decisions recheck scope, revision, reason and outcome',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final expiry = DateTime.now()
          .toUtc()
          .add(const Duration(days: 30))
          .toIso8601String()
          .substring(0, 10);
      final request = <String, dynamic>{
        'id': thread,
        'property_id': source,
        'tenancy_id': other,
        'source_domain': 'individual-owner',
        'title': 'Acacia Court',
        'works': 'Fit shelves',
        'files': 0,
        'state': 'REQUESTED',
        'conditions': '',
        'version': 1,
        'created_at': stamp,
      };
      int sent = 0;
      server.listen((req) async {
        expect(req.headers.value('Authorization'), 'Bearer test-scoped');
        const path =
            '/api/v1/property-operations/workspaces/$id/works-permissions';
        if (req.method == 'POST') {
          expect(req.uri.path, '$path/$thread/answer');
          sent++;
          final input = jsonDecode(await utf8.decoder.bind(req).join());
          expect(input['version'], request['version']);
          expect(input['decision'], sent == 1 ? 'GRANT' : 'REVOKE');
          expect(input['until'], sent == 1 ? expiry : '');
          request.addAll({
            'version': sent + 1,
            'state': sent == 1 ? 'GRANTED' : 'REVOKED',
            'until': '${expiry}T00:00:00Z',
            'answered_at': stamp,
          });
        } else {
          expect(req.uri.path, path);
        }
        req.response.headers.contentType = ContentType.json;
        req.response.write(
          jsonEncode({
            'data': req.method == 'POST'
                ? request
                : {
                    'items': [request],
                  },
          }),
        );
        await req.response.close();
      });
      final first = (await client.tenantWorks(session, personal)).single;
      expect(first.decisions, ['GRANT', 'REFUSE']);
      await expectLater(
        client.tenantWorks(session, company),
        throwsA(Problem.denied),
      );
      expect(() => WorksRequest(request, company), throwsA(Problem.contract));
      await expectLater(
        client.decideWorks(session, personal, first, 'REFUSE', '', '', other),
        throwsA(Problem.invalid),
      );
      final granted = await client.decideWorks(
        session,
        personal,
        first,
        'GRANT',
        'Limited scope',
        expiry,
        other,
      );
      expect(granted.decisions, ['REVOKE']);
      await expectLater(
        client.decideWorks(
          session,
          personal,
          first,
          'REFUSE',
          'Changed my mind',
          '',
          id,
        ),
        throwsA(Problem.invalid),
      );
      final revoked = await client.decideWorks(
        session,
        personal,
        granted,
        'REVOKE',
        'Cancelled by tenant',
        '',
        source,
      );
      expect(revoked.decisions, isEmpty);
      expect(sent, 2);
    },
  );
  test(
    'Message preflight preserves scope, source ID and idempotency key and rejects a different property',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      int sent = 0;
      server.listen((request) async {
        final path = '/api/v1/property-operations/workspaces/$id/conversations';
        expect(request.headers.value('Authorization'), 'Bearer test-scoped');
        if (request.method == 'POST') {
          sent++;
          expect(request.uri.path, '$path/$thread/messages');
          expect(request.headers.value('Idempotency-Key'), other);
          expect(jsonDecode(await utf8.decoder.bind(request).join()), {
            'text': 'Confirmed',
            'files': [],
          });
        } else if (request.uri.path == path) {
          expect(request.uri.queryParameters['property_id'], source);
        } else {
          expect(request.uri.path, '$path/$thread');
          expect(request.uri.queryParameters['limit'], '20');
        }
        request.response.headers.contentType = ContentType.json;
        request.response.write(
          jsonEncode({
            'data': request.uri.path == path
                ? {
                    'items': [info()],
                  }
                : page(),
          }),
        );
        await request.response.close();
      });
      expect(
        (await client.customerRecords(
          session,
          owner,
          source,
          false,
        )).single['id'],
        thread,
      );
      final body = {'text': 'Confirmed', 'files': <String>[]};
      await client.updateConversation(
        session,
        owner,
        source,
        thread,
        'messages',
        body,
        other,
      );
      await expectLater(
        client.updateConversation(
          session,
          owner,
          other,
          thread,
          'messages',
          body,
          other,
        ),
        throwsA(Problem.contract),
      );
      expect(sent, 1);
    },
  );
}
