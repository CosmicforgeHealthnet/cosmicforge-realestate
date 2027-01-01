import 'dart:convert';
import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'sale_test.dart' show account, record, id, property, personal, checkId;

void main() {
  test(
    'Manager fee approval, checkout, dispute and reporting stay distinct',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      const a = '/api/v1/owner',
          fees = '$a/manager-fees/$id',
          reports = '$a/properties/$property/manager-reports',
          review = '$a/manager-assignments/$record';
      const now = '2026-07-01T10:00:00Z', date = '2026-07-01';
      final fee = <String, dynamic>{
        'id': id,
        'agreement_id': record,
        'agreement_version_id': checkId,
        'charge_type': 'ADDITIONAL_SERVICE',
        'state': 'AWAITING_APPROVAL',
        'amount_minor': 300000,
        'version': 1,
        'currency': 'NGN',
        'period_start': date,
        'period_end': date,
        'due_on': date,
      };
      final invoice = <String, dynamic>{
        'obligation': fee,
        'component_ref': 'test-fee',
        'payable': false,
        'beneficiary': {
          'account_id': record,
          'wallet_id': checkId,
          'role': 'MANAGER',
        },
      };
      final report = <String, dynamic>{
        'id': id,
        'property_id': property,
        'window_start': now,
        'window_end': now,
        'freshness': 'CURRENT',
        'summary': 'Review',
        'kind': 'MONTHLY',
        'content_digest': 'test-content',
        'state': 'SUBMITTED',
        'version': 1,
        'submitted_at': now,
      };
      final payment = {
        'id': id,
        'intent_id': checkId,
        'state': 'CHECKOUT_PENDING',
        'created_at': now,
        'checkout_url': 'https://checkout.example.test/isolated',
        'amount_minor': 300000,
        'currency': 'NGN',
        'agreement_id': record,
        'obligation_id': id,
      };
      var writes = 0, unsafe = false;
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
            answer = switch (path) {
              '$a/manager-agreements/$record/fees' => {
                'items': [fee],
              },
              fees => invoice,
              reports => {
                'items': [report],
              },
              '$reports/$id' => report,
              '$reports/$id/document' => {
                'state': 'READY',
                'media_id': record,
                'report_id': id,
                'download': {
                  'method': 'GET',
                  'media_id': record,
                  'expires_at': '2035-09-10T09:30:00Z',
                  'url': unsafe
                      ? 'http://private.example.test'
                      : 'https://media.example.test/report',
                },
              },
              _ => null,
            };
          } else {
            writes++;
            expect(r.headers.value('Idempotency-Key'), isNotEmpty);
            final data = jsonDecode(body);
            if (path == '$fees/service-decision') {
              expect(data['decision'], 'APPROVE');
              fee.addAll({'version': 2, 'state': 'DUE'});
              invoice['payable'] = true;
              answer = fee;
            } else if (path == '$fees/checkout') {
              expect(data, {'payer_email': 'owner@example.test'});
              invoice['payments'] = [payment];
              answer = payment;
            } else if (path == '$fees/dispute') {
              expect(data['reason'], 'Check invoice');
              answer = {...fee, 'state': 'DISPUTED'};
            } else if (path == '$review/rating') {
              expect(data['score'], 4);
              answer = {'id': id, 'state': 'PUBLISHED', 'score': 4};
            } else if (path == '$review/complaints') {
              expect(data['category'], 'CONDUCT');
              answer = {'id': id, 'state': 'OPEN', 'category': 'CONDUCT'};
            } else if (path == '$reports/$id/comments') {
              expect(data['kind'], 'ACKNOWLEDGEMENT');
              answer = {
                ...report,
                'state': 'ACKNOWLEDGED',
                'comments': [
                  {
                    'author_party': 'OWNER',
                    'kind': data['kind'],
                    'body': data['body'],
                    'created_at': now,
                  },
                ],
              };
            }
          }
        }
        expect(answer, isNotNull);
        r.response.headers.contentType = ContentType.json;
        r.response.write(jsonEncode({'data': answer}));
        await r.response.close();
      });
      Future<InboxRow> read() =>
          client.managerInvoice(account, personal, record, id);
      Future<InboxRow> decide(
        InboxRow r,
        ManagerFeeChoice op, [
        String text = '',
      ]) => client.managerFeeDecision(
        account,
        personal,
        r,
        op,
        client.newIntent(),
        text,
      );
      expect((await client.managerFees(account, personal, record)).single, fee);
      final shown = await read();
      expect(canPayManagerFee(shown), isFalse);
      await expectLater(
        decide(shown, ManagerFeeChoice.checkout, 'owner@example.test'),
        throwsA(Problem.conflict),
      );
      expect((await decide(shown, ManagerFeeChoice.approve))['state'], 'DUE');
      expect(writes, 1);
      final billed = await read();
      expect(canPayManagerFee(billed), isTrue);
      await expectLater(
        decide(
          {
            ...billed,
            'beneficiary': {'account_id': id, 'wallet_id': checkId},
          },
          ManagerFeeChoice.checkout,
          'owner@example.test',
        ),
        throwsA(Problem.conflict),
      );
      expect(
        (await decide(
          billed,
          ManagerFeeChoice.checkout,
          'owner@example.test',
        ))['state'],
        'CHECKOUT_PENDING',
      );
      await expectLater(
        decide(billed, ManagerFeeChoice.checkout, 'owner@example.test'),
        throwsA(Problem.conflict),
      );
      expect(writes, 2);
      expect(
        (await decide(
          await read(),
          ManagerFeeChoice.dispute,
          'Check invoice',
        ))['state'],
        'DISPUTED',
      );
      expect(
        (await client.managerReports(account, personal, property)).single,
        report,
      );
      final selected = await client.reportForOwner(
        account,
        personal,
        property,
        id,
      );
      final file = await client.managerReportAction(
        account,
        personal,
        selected,
      );
      expect(file['media_id'], record);
      unsafe = true;
      await expectLater(
        client.managerReportAction(account, personal, selected),
        throwsA(Problem.contract),
      );
      expect(
        (await client.managerReportAction(
          account,
          personal,
          selected,
          key: client.newIntent(),
          kind: 'ACKNOWLEDGEMENT',
          body: 'Received',
        ))['state'],
        'ACKNOWLEDGED',
      );
      expect(
        (await client.managerFeedback(
          account,
          personal,
          record,
          client.newIntent(),
          score: 4,
          body: 'Good service',
        ))['state'],
        'PUBLISHED',
      );
      expect(
        (await client.managerFeedback(
          account,
          personal,
          record,
          client.newIntent(),
          category: 'CONDUCT',
          body: 'Review the record',
        ))['state'],
        'OPEN',
      );
      expect(writes, 6);
    },
  );
}
