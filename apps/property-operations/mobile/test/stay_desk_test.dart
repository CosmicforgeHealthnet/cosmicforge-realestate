import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';
import 'support/fake_api.dart';

void main() {
  test(
    'Guest replies require the live company grant, current reservation and a recorded change',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() async {
        client.close();
        await server.close(force: true);
      });
      final session = FakeApi().session(business);
      InboxAccess access(bool write) => InboxAccess(
        workspace(business),
        MemberAuthority(business, personal, {
          'account_id': account,
          'role_name': 'Guest services',
          'status': 'ACTIVE',
          'grants': [
            for (final cap in ['pms:read', if (write) 'pms:write'])
              {
                'capability': cap,
                'scope_id': office,
                'scope_kind': 'PROPERTY',
                'deny': false,
                'inherit': false,
                'require_mfa': false,
                'effective_at': '2025-01-01T00:00:00Z',
              },
          ],
        }),
      );
      final place = InboxProperty(office, 'Victoria Lodge', home);
      var wrong = false, stale = false;
      int posted = 0;
      server.listen((req) async {
        expect(
          req.headers.value('Authorization'),
          'Bearer ${session.accessToken}',
        );
        final ask = {
          'id': account,
          'property_id': office,
          'reservation_id': sessionId,
          'kind': 'CHANGE_DATES',
          'state': 'OPEN',
          'statement': 'One extra day',
          'version': stale ? 2 : 1,
          'created_at': '2027-01-01T10:15:00Z',
        };
        final res = req.response;
        res.headers.contentType = ContentType.json;
        res.headers.add('X-Canonical-Property-ID', wrong ? office : home);
        if (req.method == 'GET') {
          expect(req.uri.queryParameters['property_id'], home);
          res.write(
            jsonEncode({
              'data': {
                'limit': 20,
                'offset': 0,
                'items': [ask],
              },
            }),
          );
        } else {
          posted++;
          expect(
            req.uri.path,
            '/api/v1/property-operations/business/stay-desk/requests/$account/answer',
          );
          expect(req.headers.value('Idempotency-Key'), isNotEmpty);
          final input = jsonDecode(await utf8.decoder.bind(req).join()) as Map;
          expect(input['version'], 1);
          expect(input.containsKey('property_id'), false);
          if (input['state'] == 'DONE') {
            res.statusCode = 409;
            res.write(
              jsonEncode({
                'error': {'code': 'OUTCOME_NOT_RECORDED'},
              }),
            );
          } else {
            res.write(
              jsonEncode({
                'data': {...ask, ...input, 'version': 2},
              }),
            );
          }
        }
        await res.close();
      });
      Future<List<StayDeskTicket>> read() => client.deskRequests(
        session,
        access(false),
        place,
        all: false,
        offset: 0,
      );
      final ticket = (await read()).single;
      Future<StayDeskTicket> send(bool write, String state) =>
          client.answerGuest(
            session,
            access(write),
            place,
            ticket,
            all: false,
            offset: 0,
            state: state,
            answer: 'Thank you',
            outcome: '',
            intent: client.newIntent(),
          );
      await expectLater(send(false, 'ACKNOWLEDGED'), throwsA(Problem.denied));
      wrong = true;
      await expectLater(read(), throwsA(Problem.contract));
      wrong = false;
      stale = true;
      await expectLater(send(true, 'ACKNOWLEDGED'), throwsA(Problem.conflict));
      stale = false;
      expect(posted, 0);
      await expectLater(send(true, 'DONE'), throwsA(Problem.outcomeMissing));
      final ack = await send(true, 'ACKNOWLEDGED');
      expect(ack.choices, ['DONE', 'DECLINED']);
      expect(posted, 2);
    },
  );
}
