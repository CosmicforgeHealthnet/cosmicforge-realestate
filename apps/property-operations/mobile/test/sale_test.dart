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
    "Ownership transfers validate recipient, case version, property and evidence before changes",
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      const ownerRoot = '/api/v1/owner';
      const incoming = '$ownerRoot/ownership-transfers',
          propertyPath = '$ownerRoot/properties/$property',
          path = '$propertyPath/ownership-transfer';
      const input = {
        'case_type': 'SUCCESSION',
        'to_email': 'recipient@example.test',
      };
      const base = <String, dynamic>{
        'id': checkId,
        'version': 1,
        'property_id': property,
        'recipient_accepted': false,
        'status': 'OPEN',
        'created_at': '2026-03-01T10:00:00Z',
        'updated_at': '2026-03-01T10:00:00Z',
        ...input,
      };
      const evidence = {
        'documents': [
          {'document_type': 'DEED_OF_ASSIGNMENT', 'media_id': record},
        ],
      };
      var exists = false, foreign = false;
      final writes = <String>[];
      final state = <String, dynamic>{...base};
      server.listen((r) async {
        final url = r.uri.path, token = r.headers.value('Authorization');
        final data = await utf8.decoder.bind(r).join();
        Object answer = state;
        r.response.headers.contentType = ContentType.json;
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
        } else if (url.endsWith('/origin-access')) {
          expect(token, 'Bearer test-account');
          answer = {'origin': 'OWNER', 'access_token': 'fixture'};
        } else {
          expect(token, 'Bearer fixture');
          if (r.method == 'GET') {
            if (url == '$incoming/incoming') {
              answer = [base];
            } else if (url == propertyPath) {
              answer = {
                'id': property,
                'title': 'Plot D',
                'status': 'ACTIVE',
                'property_type': 'PLOT',
                'category': 'LAND',
                'version': 4,
              };
            } else {
              expect(url, path);
              if (!exists) {
                r.response.statusCode = 404;
                r.response.write(
                  jsonEncode({
                    'error': {'code': 'OWNERSHIP_TRANSFER_NOT_FOUND'},
                  }),
                );
                await r.response.close();
                return;
              }
              if (foreign) {
                answer = {...state, 'property_id': id};
              }
            }
          } else {
            expect(r.headers.value('idempotency-key'), isNotNull);
            writes.add(url);
            if (url == path) {
              expect(jsonDecode(data), input);
              exists = true;
            } else if (url == '$path/cancel') {
              state.addAll({'version': 2, 'status': 'CANCELLED'});
            } else if (url == '$incoming/$checkId/accept') {
              answer = {
                ...base,
                'version': 2,
                'recipient_accepted': true,
                'status': 'EVIDENCE_PENDING',
              };
            } else if (url == '$path/submit') {
              expect(jsonDecode(data), evidence);
              state.addAll({'version': 3, 'status': 'UNDER_REVIEW'});
            } else {
              fail('Unexpected write');
            }
          }
        }
        r.response.write(
          jsonEncode({
            'data': answer,
            'page': {'has_more': false},
          }),
        );
        await r.response.close();
      });
      Future<TitleCase> change(
        TitleAction a,
        InboxRow data, {
        TitleCase? before,
      }) => client.changeTitle(
        account,
        personal,
        a,
        data,
        client.newIntent(),
        before: before,
        site: a == TitleAction.accept ? null : site,
      );
      expect(
        (await client.currentTitle(account, personal, property)).item,
        isNull,
      );
      final opened = await change(TitleAction.open, input);
      expect(opened.status, 'OPEN');
      await expectLater(
        change(TitleAction.submit, evidence, before: opened),
        throwsA(Problem.conflict),
      );
      foreign = true;
      await expectLater(
        change(TitleAction.cancel, {}, before: opened),
        throwsA(Problem.contract),
      );
      foreign = false;
      await expectLater(
        change(
          TitleAction.cancel,
          {},
          before: TitleCase({...base, 'version': 5}),
        ),
        throwsA(Problem.conflict),
      );
      expect(
        (await change(TitleAction.cancel, {}, before: opened)).status,
        'CANCELLED',
      );
      final received = (await client.incomingTitles(account, personal)).single;
      await expectLater(
        change(
          TitleAction.accept,
          {},
          before: TitleCase({...base, 'property_id': record}),
        ),
        throwsA(Problem.conflict),
      );
      final accepted = await change(TitleAction.accept, {}, before: received);
      expect(accepted.canSubmit, true);
      state.addAll(accepted.raw);
      await expectLater(
        change(TitleAction.submit, {
          'documents': [...evidence['documents']!, ...evidence['documents']!],
        }, before: accepted),
        throwsA(Problem.invalid),
      );
      final review = await change(
        TitleAction.submit,
        evidence,
        before: accepted,
      );
      expect(review.canCancel, false);
      await expectLater(
        change(TitleAction.cancel, {}, before: review),
        throwsA(Problem.denied),
      );
      expect(writes, [
        path,
        '$path/cancel',
        '$incoming/$checkId/accept',
        '$path/submit',
      ]);
    },
  );
  test(
    'Seller checks current terms, buyer confirmation and a separate whole-property transfer',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      final offer = <String, dynamic>{
        'id': checkId,
        'buyer_ref_id': id,
        'buyer_display_name': 'Buyer',
        'made_by': 'BUYER',
        'amount_minor': 9000000000,
        'currency': 'NGN',
        'financing': 'CASH',
        'conditions': ['Survey'],
        'expires_at': '2035-09-10T09:30:00Z',
        'status': 'SUBMITTED',
      };
      final balance = <String, dynamic>{
        'code': 'BALANCE_PAYMENT',
        'kind': 'PAYMENT',
        'id': id,
        'required_for_completion': true,
        'title': 'Purchase price paid',
        'amount_minor': 9000000000,
        'paid_minor': 0,
        'status': 'PENDING',
        'settlement': 'OFF_PLATFORM',
        'version': 1,
        'evidence_media_ids': <String>[],
      };
      final state = <String, dynamic>{
        ...sale,
        'status': 'OFFERING',
        'offers': [offer],
      };
      final writes = <String>[];
      const accept = {'decision': 'ACCEPT', 'settlement': 'OFF_PLATFORM'};
      const proof = {
        'action': 'EVIDENCE',
        'code': 'BALANCE_PAYMENT',
        'evidence_media_ids': [record],
        'attestation': 'OWNER',
      };
      const email = 'buyer@example.test';
      server.listen((r) async {
        final path = r.uri.path, token = r.headers.value('Authorization');
        final data = await utf8.decoder.bind(r).join();
        Object answer = state;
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
        } else if (path == '$root/$record') {
          expect(token, 'Bearer scope');
        } else {
          expect(token, 'Bearer fixture');
          expect(r.headers.value('idempotency-key'), isNotNull);
          writes.add(path);
          final body = jsonDecode(data);
          if (path == '$owner/$record/offers/$checkId/decision') {
            expect(body, accept);
            offer['status'] = 'ACCEPTED';
            state.addAll({
              'accepted_offer_id': checkId,
              'status': 'OFFER_ACCEPTED',
              'agreed_price_minor': offer['amount_minor'],
              'milestones': [balance],
              'version': 2,
            });
          } else if (path == '$owner/$record/milestones') {
            expect(body, proof);
            balance.addAll({
              'status': 'AWAITING_CONFIRMATION',
              'evidence_media_ids': [record],
              'version': 2,
            });
          } else if (path == '$owner/$record/advance') {
            state['status'] = body['to'];
            state['version']++;
          } else {
            expect(path, '$owner/$record/ownership-transfer');
            expect(body, {'to_email': email});
            answer = {
              'sale_id': record,
              'property_id': property,
              'id': id,
              'status': 'PENDING',
              'recipient_accepted': false,
              'to_email': email,
              'case_type': 'SALE',
              'version': 1,
            };
          }
        }
        r.response.headers.contentType = ContentType.json;
        r.response.write(jsonEncode({'data': answer}));
        await r.response.close();
      });
      var row = await client.readSale(account, personal, PersonalSale(state));
      Future<PersonalSale> send(
        CloseCommand action,
        InboxRow data, {
        InboxRow? target,
      }) => client.changeClosing(
        account,
        personal,
        row,
        action,
        data,
        client.newIntent(),
        target: target,
      );
      await expectLater(
        send(
          CloseCommand.accept,
          accept,
          target: {...offer, 'amount_minor': 123},
        ),
        throwsA(Problem.conflict),
      );
      await expectLater(
        send(CloseCommand.accept, {
          ...accept,
          'reservation_minor': 9000000000,
        }, target: offer),
        throwsA(Problem.invalid),
      );
      offer['expires_at'] = '2001-01-01T10:00:00Z';
      await expectLater(
        send(CloseCommand.accept, accept, target: row.offers.single),
        throwsA(Problem.conflict),
      );
      expect(writes, isEmpty);
      offer['expires_at'] = '2035-09-10T09:30:00Z';
      row = await send(CloseCommand.accept, accept, target: row.offers.single);
      await expectLater(
        send(CloseCommand.waive, {
          'action': 'WAIVE',
          'code': 'BALANCE_PAYMENT',
          'reason_code': 'OVERRIDE',
        }, target: balance),
        throwsA(Problem.denied),
      );
      balance['settlement'] = 'PLATFORM';
      await expectLater(
        send(CloseCommand.evidence, proof, target: balance),
        throwsA(Problem.denied),
      );
      balance['settlement'] = 'OFF_PLATFORM';
      row = await send(
        CloseCommand.evidence,
        proof,
        target: row.milestones.single,
      );
      expect(row.milestones.single['status'], 'AWAITING_CONFIRMATION');
      await expectLater(
        send(CloseCommand.advance, {'to': 'COMPLETED'}),
        throwsA(Problem.conflict),
      );
      for (final step in [
        'DUE_DILIGENCE',
        'CONTRACTING',
        'CONDITIONS_PENDING',
        'CLOSING',
      ]) {
        row = await send(CloseCommand.advance, {'to': step});
      }
      expect(row.blockedBy, isNotNull);
      await expectLater(
        send(CloseCommand.advance, {'to': 'COMPLETED'}),
        throwsA(Problem.conflict),
      );
      expect(writes.length, 6);
      balance['status'] = 'SATISFIED';
      row = await client.readSale(account, personal, row);
      row = await send(CloseCommand.advance, {'to': 'COMPLETED'});
      await expectLater(
        client.saleTransfer(
          account,
          personal,
          PersonalSale({...row.raw, 'unit_id': checkId}),
          email,
          '',
          client.newIntent(),
        ),
        throwsA(Problem.invalid),
      );
      final transfer = await client.saleTransfer(
        account,
        personal,
        row,
        email,
        '',
        client.newIntent(),
      );
      expect(transfer.status, 'PENDING');
      expect(writes.length, 8);
    },
  );
  test(
    'Unresolved title issues and required consents block their specific transitions',
    () {
      expect(
        PersonalSale({
          ...sale,
          'status': 'DUE_DILIGENCE',
          'due_diligence': [check],
        }).blockedBy,
        isNotNull,
      );
      final item = {
        'id': id,
        'version': 1,
        'kind': 'CONSENT',
        'code': 'CONSENT',
        'title': 'Consent',
        'required_for_completion': true,
        'status': 'PENDING',
        'paid_minor': 0,
        'evidence_media_ids': [],
      };
      expect(
        PersonalSale({
          ...sale,
          'status': 'CONDITIONS_PENDING',
          'milestones': [item],
        }).blockedBy,
        isNotNull,
      );
      expect(
        PersonalSale({
          ...sale,
          'status': 'CONDITIONS_PENDING',
          'milestones': [
            {...item, 'status': 'SATISFIED'},
          ],
        }).blockedBy,
        isNull,
      );
    },
  );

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
