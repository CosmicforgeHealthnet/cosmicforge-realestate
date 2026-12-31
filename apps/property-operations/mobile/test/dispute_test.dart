import 'dart:convert';
import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'sale_test.dart' show account, record, id, property, personal;

void main() {
  test(
    'Disputes lock evidence to the current case and prevent updates to closed cases',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      const root = '/api/v1/owner/disputes', now = '2026-07-01T10:00:00Z';
      final entry = <String, dynamic>{
        'id': id,
        'target_id': property,
        'target_type': 'property',
        'category': 'SAFETY',
        'status': 'OPEN',
        'summary': 'Loose rail',
        'urgent': true,
        'created_at': now,
        'evidence': [],
        'version': 1,
      };
      var writes = 0;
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
          if (r.method == 'POST') {
            writes++;
            expect(r.headers.value("Idempotency-Key"), isNotEmpty);
          }
          if (path == root) {
            if (r.method == 'GET') {
              expect(r.uri.queryParameters['status'], 'OPEN');
              answer = [entry];
            } else {
              expect(jsonDecode(body)['target_id'], property);
              answer = entry;
            }
          }
          if (path == '$root/$id' || path == '$root/$record') {
            answer = entry;
          }
          if (path == '$root/$id/updates') {
            final input = jsonDecode(body);
            if (input['action'] == 'WITHDRAW') {
              expect(input, {'action': 'WITHDRAW'});
              entry['status'] = 'WITHDRAWN';
            } else {
              expect(input['evidence_media_ids'], [record]);
              entry['status'] = 'UNDER_REVIEW';
              entry['evidence'] = [
                {
                  'media_id': record,
                  'submitted_by': 'OWNER',
                  'created_at': now,
                },
              ];
            }
            entry['version']++;
            answer = entry;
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
      final row = await client.openDispute(
        account,
        personal,
        client.newIntent(),
        type: 'property',
        target: property,
        category: 'SAFETY',
        summary: 'Loose rail',
      );
      expect(
        (await client.disputes(account, personal, status: 'OPEN')).single.id,
        row.id,
      );
      await expectLater(
        client.dispute(account, personal, record),
        throwsA(Problem.contract),
      );
      Future<OwnerDispute> update(
        OwnerDispute before, {
        bool withdraw = false,
        List<String> files = const [],
      }) => client.updateDispute(
        account,
        personal,
        before,
        client.newIntent(),
        withdraw: withdraw,
        files: files,
      );
      await expectLater(update(row), throwsA(Problem.invalid));
      await expectLater(
        update(row, files: [record, record]),
        throwsA(Problem.invalid),
      );
      await expectLater(
        update(row, withdraw: true, files: [record]),
        throwsA(Problem.invalid),
      );
      entry.addAll({'version': 2, 'status': 'AWAITING_INFORMATION'});
      await expectLater(update(row, withdraw: true), throwsA(Problem.conflict));
      expect(writes, 1);
      final live = await client.dispute(account, personal, id);
      final amended = await update(live, files: [record]);
      expect(amended.status, 'UNDER_REVIEW');
      expect(amended.evidence.single['media_id'], record);
      final closed = await update(amended, withdraw: true);
      await expectLater(
        update(closed, files: [record]),
        throwsA(Problem.conflict),
      );
      expect(writes, 3);
    },
  );
}
