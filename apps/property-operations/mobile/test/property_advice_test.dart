import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';
import 'support/fake_api.dart';

void main() {
  test(
    'Property advice rechecks credentials, grant, conflict, revision and finding target',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() async {
        client.close();
        await server.close(force: true);
      });
      final s = FakeApi().session(personal), w = workspace(personal);
      var stale = false, wrong = false, expired = false, report = false;
      int posted = 0;
      Map<String, dynamic> offering() => {
        'id': office,
        'service': 'VALUATION',
        'title': 'Market valuation',
        'provider_name': 'Test',
        'verified_firm': true,
        'accepting': true,
        'jurisdictions': ['NG'],
        'consultation_modes': ['WRITTEN'],
        'practitioners': [
          {
            'account_id': account,
            'name': 'Test valuer',
            'profession': 'VALUER',
            'issuing_body': 'Test Board',
            'region': 'NG',
            'valid_until': expired
                ? '2020-01-01T00:00:00Z'
                : '2050-01-01T00:00:00Z',
          },
        ],
      };
      final card = Offering(offering());
      const path =
          '/api/v1/property-operations/personal/professional-appointments';
      server.listen((req) async {
        expect(req.headers.value('Authorization'), 'Bearer ${s.accessToken}');
        final res = req.response;
        res.headers.contentType = ContentType.json;
        void reply(Object v, {int code = 200, bool list = false}) {
          res.statusCode = code;
          res.write(
            jsonEncode({
              'data': v,
              if (list) 'page': {'has_more': false, 'next_cursor': null},
            }),
          );
        }

        final quote = {
          'id': sessionId,
          'property_id': wrong ? account : business,
          'professional_ref': account,
          'professional_label': 'Test valuer',
          'scope': 'Check market value',
          'purpose': 'VALUATION',
          'status': report ? 'REPORT_SUBMITTED' : 'QUOTING',
          'currency': 'NGN',
          'paid_minor': 0,
          'quote_amount_minor': 400000,
          'licence_ref': 'Confirmed',
          'report_signed': report,
          'version': stale ? 3 : 2,
          'conflict_declared': true,
          'findings': [
            if (report)
              {
                'id': office,
                'category': 'TITLE',
                'severity': 'HIGH',
                'summary': 'Review title',
              },
          ],
        };
        if (req.method == 'GET') {
          if (req.uri.path.endsWith('/offerings/$office')) {
            reply(offering());
          } else if (req.uri.path == path) {
            reply([quote], list: true);
          } else {
            expect(req.uri.path, '$path/$sessionId');
            reply(quote);
          }
        } else {
          posted++;
          expect(req.headers.value('idempotency-key'), isNotEmpty);
          final data = jsonDecode(await utf8.decoder.bind(req).join());
          if (req.uri.path == path) {
            expect(data['professional_ref'], account);
            expect(data['property_id'], home);
            res.headers.add('X-Canonical-Property-ID', home);
            reply({...quote, 'status': 'REQUESTED'}, code: 201);
          } else if (req.method == 'PATCH') {
            expect(req.headers.value('If-Match'), '"2"');
            expect(data['acknowledge_conflict'], true);
            reply({
              ...quote,
              'version': 3,
              'fee_collection': 'OFF_PLATFORM',
              'status': 'APPOINTED',
            });
          } else {
            expect(req.uri.path, '$path/$sessionId/findings/$office/use');
            reply({
              ...quote,
              'findings': [
                {
                  'id': office,
                  'category': 'TITLE',
                  'severity': 'HIGH',
                  'summary': 'Review title',
                  'used_in_id': data['target_id'],
                  'used_in_type': data['target_type'],
                },
              ],
            });
          }
        }
        await res.close();
      });
      await expectLater(
        client.adviceList(s, workspace(business), null),
        throwsA(Problem.denied),
      );
      final a = (await client.adviceList(s, w, null)).single;
      Future<AdviceRecord> request() => client.requestAdvice(
        s,
        w,
        card,
        card.people.single,
        property: home,
        purpose: 'VALUATION',
        scope: 'Check market value',
        currency: 'NGN',
        intent: client.newRequestReference(),
      );
      expired = true;
      await expectLater(request(), throwsA(Problem.conflict));
      expired = false;
      expect((await request()).state, 'REQUESTED');
      wrong = true;
      await expectLater(client.adviceRead(s, w, a), throwsA(Problem.contract));
      wrong = false;
      Future<AdviceRecord> appoint(bool ack) =>
          client.changeAdvice(s, w, a, client.newRequestReference(), {
            'action': 'APPOINT',
            'fee_collection': 'OFF_PLATFORM',
            'acknowledge_conflict': ack,
          });
      await expectLater(appoint(false), throwsA(Problem.invalid));
      stale = true;
      await expectLater(appoint(true), throwsA(Problem.conflict));
      stale = false;
      expect(posted, 1);
      expect((await appoint(true)).state, 'APPOINTED');
      report = true;
      final result = await client.adviceRead(s, w, a);
      final linked = await client.changeAdvice(
        s,
        w,
        result,
        client.newRequestReference(),
        {'target_type': 'maintenance_request', 'target_id': home},
        finding: office,
      );
      expect(linked.findings.single['used_in_id'], home);
      expect(posted, 3);
    },
  );
}
