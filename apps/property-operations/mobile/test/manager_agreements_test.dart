import 'dart:convert';
import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'sale_test.dart' show account, record, id, property, personal, checkId;

void main() {
  test(
    'Management agreement and amendment decisions require the reviewed version',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      const pathBase = '/api/v1/owner/manager-agreements/$record';
      final digest = 'a' * 64, changed = 'b' * 64;
      const date = '2027-01-02T10:00:00Z';
      final terms = <String, dynamic>{
        'schema': 'pm-management-agreement-v1',
        'parties': {
          'source_party_id': record,
          'manager': {'profile_id': id},
        },
        'service': {'name': 'Garden lettings'},
        'scope': {
          'items': [
            {
              'property_id': property,
              'region_code': 'NG-LA',
              'unit_ids': [property],
            },
          ],
        },
        'price': {
          'currency': 'NGN',
          'interval': 'MONTHLY',
          'estimated': false,
          'lines': [],
          'total_minor': 1200000,
          'gross_minor': 1200000,
          'tax_minor': 0,
        },
        'term': {
          'starts_on': '2027-01-02',
          'ends_on': '2028-01-02',
          'months': 12,
        },
        'permissions': {
          'requested_capabilities': ['property.view'],
        },
        'obligations': {'manager': 'Inspect', 'owner': 'Review'},
        'reporting': 'MONTHLY',
        'signature': 'In app',
        'fees': 'Monthly',
        'cancellation': 'By notice',
        'termination': {'notice_days': 7, 'handover': 'Return keys'},
      };
      var agreement = <String, dynamic>{
        'id': record,
        'current_version_id': id,
        'version': 1,
        'version_number': 1,
        'terms': terms,
        'digest': digest,
        'state': 'PENDING_SIGNATURES',
      };
      const portion = {'total_minor': 1200000, 'amount_minor': 300000};
      final change = <String, dynamic>{
        'id': checkId,
        'agreement_id': record,
        'base_version_id': id,
        'number': 1,
        'version': 1,
        'state': 'QUOTED',
        'digest': changed,
        'effective_on': '2027-04-04',
        'expires_at': '2035-09-10T09:30:00Z',
        'terms': terms,
        'proration': {
          'currency': 'NGN',
          'charge_minor': 300000,
          'credit_minor': 300000,
          'adjustment_minor': 0,
          'incoming': portion,
          'outgoing': portion,
        },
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
          if (r.method == 'GET') {
            answer = switch (path) {
              pathBase => agreement,
              '$pathBase/amendments/$checkId' => change,
              _ => null,
            };
          } else {
            writes++;
            expect(r.headers.value('Idempotency-Key'), isNotEmpty);
            final data = jsonDecode(body);
            if (path == '$pathBase/accept') {
              expect(data, {'digest': digest});
              agreement = {
                ...agreement,
                'state': 'SIGNED',
                'version': 2,
                'acceptances': [
                  {'party': 'OWNER', 'accepted_at': date, 'digest': digest},
                ],
              };
              answer = {
                'agreement': agreement,
                'assignment_ids': [id],
              };
            } else if (path == '$pathBase/amend') {
              expect(data['term_months'], 18);
              expect(data['unit_ids'], [property]);
              answer = change;
            } else if (path == '$pathBase/amendments/$checkId/accept') {
              expect(data, {'digest': changed});
              answer = {
                ...change,
                'state': 'PENDING_SOURCE',
                'acceptances': [
                  {'party': 'OWNER', 'accepted_at': date, 'digest': changed},
                ],
              };
            } else if (path == '$pathBase/amendments/$checkId/reject') {
              expect(data, {'reason': 'Decline'});
              answer = {...change, 'state': 'REJECTED'};
            } else if (path == '$pathBase/terminate') {
              expect(data, {'reason': 'End management'});
              answer = {
                'agreement_id': record,
                'pm_termination': 'PENDING',
                'revoked_assignment_ids': [id],
              };
            }
          }
        }
        expect(answer, isNotNull);
        r.response.headers.contentType = ContentType.json;
        r.response.write(jsonEncode({'data': answer}));
        await r.response.close();
      });
      Future<InboxRow> decide(
        InboxRow r,
        AgreementChoice op, {
        String why = '',
      }) => client.decideTerms(
        account,
        personal,
        r,
        op,
        client.newIntent(),
        reason: why,
        units: [property],
        months: 18,
        effective: DateTime(2027, 4, 4),
      );
      final original = await client.managerTerms(account, personal, record);
      await expectLater(
        decide({...original, 'digest': changed}, AgreementChoice.sign),
        throwsA(Problem.conflict),
      );
      expect(writes, 0);
      expect((await decide(original, AgreementChoice.sign))['assignment_ids'], [
        id,
      ]);
      await expectLater(
        decide(original, AgreementChoice.sign),
        throwsA(Problem.conflict),
      );
      agreement = {...agreement, 'state': 'ACTIVE', 'version': 3};
      final current = await client.managerTerms(account, personal, record);
      final proposed = await decide(
        current,
        AgreementChoice.propose,
        why: 'Extend',
      );
      expect(proposed['digest'], changed);
      await expectLater(
        decide({...proposed, 'version': 2}, AgreementChoice.accept),
        throwsA(Problem.conflict),
      );
      expect(writes, 2);
      expect(
        (await decide(
          proposed,
          AgreementChoice.decline,
          why: 'Decline',
        ))['state'],
        'REJECTED',
      );
      // Independent response branches use the same quoted input.
      expect(
        (await decide(proposed, AgreementChoice.accept))['state'],
        'PENDING_SOURCE',
      );
      expect(
        (await decide(
          current,
          AgreementChoice.end,
          why: 'End management',
        ))['revoked_assignment_ids'],
        [id],
      );
      expect(writes, 5);
    },
  );
}
