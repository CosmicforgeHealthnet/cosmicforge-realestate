import 'dart:convert';
import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';

const id = '0193bc5e-f780-7000-8000-000000000001',
    property = '0193bc5e-f780-7000-8000-000000000002',
    record = '0193bc5e-f780-7000-8000-000000000003',
    checkId = '0193bc5e-f780-7000-8000-000000000004';
const personal = Workspace(
  id: id,
  title: 'Personal',
  kind: WorkspaceKind.individual,
  role: 'OWNER',
  status: 'ACTIVE',
  verification: 'VERIFIED',
  membershipVersion: 1,
);
final account = Session(
  accountId: record,
  id: record,
  accessToken: 'test-account',
  refreshToken: 'test-refresh',
  expiresAt: DateTime.utc(2035),
);
const start = {
  'property_id': property,
  'currency': 'NGN',
  'asking_price_minor': 9000000000,
};
const sale = {
  ...start,
  'id': record,
  'status': 'INQUIRY',
  'sale_kind': 'LAND',
  'created_at': '2026-03-01T10:00:00Z',
  'version': 1,
};
const site = OwnerRecord(
  property,
  'Plot D',
  'ACTIVE',
  'PLOT',
  'LAND',
  version: 4,
);
const create = {
  'title': 'Review title history',
  'category': 'TITLE_SEARCH',
  'blocking': true,
};
const check = {
  ...create,
  'id': checkId,
  'version': 1,
  'evidence_media_ids': <String>[],
  'status': 'OPEN',
};
const updated = {
  'blocking': true,
  'status': 'RESOLVED',
  'resolution_note': 'Reviewed title history',
};
const root = '/api/v1/property-operations/personal/transactions/sales',
    owner = '/api/v1/owner/transactions/sales';
void main() {
  test(
    'Rooms constrain file and grant actions to the reviewed sale and prevent unrestricted access',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final reviewed = PersonalSale(sale);
      const path = '$root/$record/data-room';
      const file = {
        'title': 'Certificate',
        'category': 'TITLE',
        'media_id': record,
      };
      const grant = {
        'grantee_domain': 'marketplace',
        'grantee_label': 'Purchaser',
        'grantee_ref_id': id,
        'purpose': 'title.review',
        'expires_in_days': 4,
        'categories': ['TITLE'],
      };
      final docs = <InboxRow>[], recipients = <InboxRow>[];
      var opened = false, wrongSale = false;
      final writes = <String>[];
      server.listen((r) async {
        final data = await utf8.decoder.bind(r).join();
        final url = r.uri.path;
        final token = r.headers.value('Authorization');
        r.response.headers.contentType = ContentType.json;
        Object answer;
        if (url.endsWith('/switch')) {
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
        } else if (url == '$root/$record') {
          expect(token, 'Bearer scope');
          answer = sale;
        } else {
          expect(token, 'Bearer scope');
          if (r.method != 'GET') {
            expect(r.headers.value('idempotency-key'), isNotNull);
            writes.add(url);
            if (url == path) {
              opened = true;
            }
            if (url == '$path/documents') {
              expect(jsonDecode(data), file);
              docs.add({...file, 'id': property});
            }
            if (url == '$path/grants') {
              expect(jsonDecode(data), grant);
              recipients.add({
                ...grant,
                'id': checkId,
                'access_count': 0,
                'expires_at': '2035-09-10T09:30:00Z',
              });
            }
            if (url == '$path/grants/$checkId/revoke') {
              recipients.single['revoked_at'] = '2026-03-04T10:00:00Z';
            }
            if (url == '$path/documents/$property') {
              expect(r.method, 'DELETE');
              docs.clear();
            }
          }
          if (!opened) {
            r.response.statusCode = 404;
            r.response.write(
              jsonEncode({
                'error': {'code': 'DATA_ROOM_NOT_FOUND'},
              }),
            );
            await r.response.close();
            return;
          }
          answer = {
            'id': id,
            'sale_id': wrongSale ? property : record,
            'status': 'OPEN',
            'documents': docs,
            'grants': recipients,
          };
        }
        r.response.write(jsonEncode({'data': answer}));
        await r.response.close();
      });
      final initial = await client.readRoom(account, personal, reviewed);
      expect(initial.room, isNull);
      SaleRoom? room;
      Future<SaleRoom> command(
        RoomCommand action,
        InboxRow data, [
        String? reference,
      ]) => client.changeRoom(
        account,
        personal,
        reviewed,
        room,
        action,
        data,
        client.newIntent(),
        reference: reference,
      );
      room = await command(RoomCommand.open, {});
      room = await command(RoomCommand.document, file);
      expect(room.documents.single['title'], 'Certificate');
      for (final invalid in [
        {...grant, 'categories': []},
        {...grant, 'expires_in_days': 31},
        {...grant, 'grantee_domain': 'unknown'},
      ]) {
        await expectLater(
          command(RoomCommand.grant, invalid),
          throwsA(Problem.invalid),
        );
      }
      room = await command(RoomCommand.grant, grant);
      expect(room.grants.single['categories'], ['TITLE']);
      wrongSale = true;
      await expectLater(
        command(RoomCommand.revoke, {}, checkId),
        throwsA(Problem.contract),
      );
      wrongSale = false;
      room = await command(RoomCommand.revoke, {}, checkId);
      expect(room.grants.single['revoked_at'], isNotNull);
      room = await command(RoomCommand.remove, {}, property);
      expect(room.documents, isEmpty);
      expect(writes, [
        path,
        '$path/documents',
        '$path/grants',
        '$path/grants/$checkId/revoke',
        '$path/documents/$property',
      ]);
    },
  );
  test(
    'Sales preserve scope, ownership and check revisions through cancellation',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final checks = <InboxRow>[], writes = <String>[];
      var membership = 1, foreign = false;
      server.listen((r) async {
        final path = r.uri.path;
        final token = r.headers.value('Authorization');
        final data = await utf8.decoder.bind(r).join();
        Object? answer;
        Object? page;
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
              'membership_version': membership,
            },
          };
        } else if (path.endsWith('/origin-access')) {
          expect(token, 'Bearer test-account');
          answer = {'origin': 'OWNER', 'access_token': 'fixture'};
        } else {
          expect(
            token,
            path.startsWith(root) ? 'Bearer scope' : 'Bearer fixture',
          );
          if (r.method != 'GET') {
            writes.add(path);
            expect(r.headers.value('idempotency-key'), checkId);
          }
          if (path.endsWith('/properties/$property')) {
            answer = {
              'id': property,
              'title': 'Plot D',
              'status': 'ACTIVE',
              'property_type': 'PLOT',
              'category': 'LAND',
              'version': 4,
            };
          } else if (path == owner) {
            expect(jsonDecode(data), start);
            answer = sale;
          } else if (path == root) {
            expect(r.uri.queryParameters['limit'], '20');
            answer = [sale];
            page = {'has_more': false};
          } else if (path == '$root/$record') {
            answer = {
              ...sale,
              'due_diligence': checks,
              if (foreign) 'property_id': id,
            };
          } else if (path.endsWith('/due-diligence')) {
            expect(jsonDecode(data), create);
            checks.add(check);
            answer = check;
          } else if (path.endsWith('/$checkId')) {
            expect(r.method, 'PATCH');
            expect(r.headers.value('if-match'), '"1"');
            expect(jsonDecode(data), updated);
            checks[0] = {...check, ...updated, 'version': 2};
            answer = checks[0];
          } else if (path == '$owner/$record/end') {
            expect(jsonDecode(data), {
              'action': 'CANCEL',
              'reason_code': 'OWNER_WITHDREW',
            });
            answer = {...sale, 'version': 2, 'status': 'CANCELLED'};
          }
        }
        r.response.headers.contentType = ContentType.json;
        r.response.write(jsonEncode({'data': answer, 'page': ?page}));
        await r.response.close();
      });
      final opened = await client.openSale(
        account,
        personal,
        site,
        start,
        checkId,
      );
      final list = await client.salePage(account, personal, status: 'INQUIRY');
      expect(list.items.single.id, opened.id);
      final row = await client.readSale(account, personal, opened);
      final added = await client.saveSaleCheck(
        account,
        personal,
        row,
        null,
        create,
        checkId,
      );
      expect(added.blocks, true);
      final saved = await client.saveSaleCheck(
        account,
        personal,
        row,
        added,
        updated,
        checkId,
      );
      expect(saved.blocks, false);
      await expectLater(
        client.saveSaleCheck(account, personal, row, added, updated, checkId),
        throwsA(Problem.conflict),
      );
      foreign = true;
      await expectLater(
        client.endSale(
          account,
          personal,
          row,
          'CANCEL',
          'OWNER_WITHDREW',
          checkId,
        ),
        throwsA(Problem.contract),
      );
      foreign = false;
      membership++;
      await expectLater(
        client.endSale(
          account,
          personal,
          row,
          'CANCEL',
          'OWNER_WITHDREW',
          checkId,
        ),
        throwsA(Problem.denied),
      );
      membership--;
      final closed = await client.endSale(
        account,
        personal,
        row,
        'CANCEL',
        'OWNER_WITHDREW',
        checkId,
      );
      expect(closed.live, false);
      expect(writes, [
        owner,
        '$root/$record/due-diligence',
        '$root/$record/due-diligence/$checkId',
        '$owner/$record/end',
      ]);
    },
  );
  test('Unknown stages and invalid monetary values fail closed', () {
    expect(
      () => PersonalSale({...sale, 'status': 'OTHER'}),
      throwsA(Problem.contract),
    );
    expect(
      () => PersonalSale({...sale, 'asking_price_minor': -1}),
      throwsA(Problem.contract),
    );
  });
}
