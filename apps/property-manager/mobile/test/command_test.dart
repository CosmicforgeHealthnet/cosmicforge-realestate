import 'dart:convert';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/gateway.dart';
import 'package:property_manager/generated.dart';

void main() {
  const x = P167ResultItemsItem({
    'mandate_id': 'abc',
    'mandate_source': 'OWNER',
    'property_id': 'apt',
  });
  const id = '01900000-0000-7000-a000-000000000001';
  const act = 'MAINTENANCE_CREATE';
  const receipt = {
    'id': id,
    'actor_account_id': 'staff',
    'command_key': 'original',
    'action': act,
    'mandate_source': 'OWNER',
    'mandate_id': 'abc',
    'property_id': 'apt',
    'state': 'UNKNOWN_PENDING_READBACK',
  };
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));
  Future<CommandJournal> journal(MockClient client) async {
    final g = Gateway(transport: client);
    await g.remember({
      'access_token': 'fixture',
      'access_token_expires_at': DateTime.now()
          .toUtc()
          .add(const Duration(hours: 1))
          .toIso8601String(),
      'refresh_token': 'fixture2',
    });
    return CommandJournal(g, 'staff', x);
  }

  http.Response send(Json data) =>
      http.Response(jsonEncode({'data': data}), 200);
  test(
    'lost command response recovers the original key across restarts without a second write',
    () async {
      var writes = 0;
      final client = MockClient((request) async {
        if (request.method == 'POST') {
          writes++;
          expect(request.headers['Idempotency-Key'], 'original');
          return http.Response('', 503);
        }
        if (request.url.path.endsWith(id)) {
          return send({...receipt, 'state': 'COMMITTED'});
        }
        expect(request.url.queryParameters['command_key'], 'original');
        return send({
          'items': [receipt],
        });
      });
      final first = await journal(client);
      await expectLater(
        first.perform(act, {'title': 'leak'}, 'original'),
        throwsA(isA<GatewayError>()),
      );
      final again = await journal(client);
      final r = await again.perform(act, {'title': 'leak'}, 'different');
      expect(r.state, 'COMMITTED');
      expect(writes, 1);
      expect(await again.g.storage.read(key: again.slot(act)), isNull);
    },
  );
  test(
    'unconfirmed and foreign receipts never clear the pending key',
    () async {
      final j = await journal(MockClient((request) async => send(receipt)));
      final r = await j.perform(act, {}, 'original');
      expect(commandFinal(r.state), false);
      for (final change in [
        {'actor_account_id': 'other'},
        {'mandate_source': 'BUSINESS'},
        {'property_id': 'outside'},
        {'command_key': 'changed'},
      ]) {
        await expectLater(
          j.verified(
            {...receipt, ...change, 'state': 'COMMITTED'},
            act,
            'original',
          ),
          throwsA(isA<GatewayError>()),
        );
      }
      expect(await j.g.storage.read(key: j.slot(act)), 'original');
      expect(CommandJournal(j.g, 'other', x).slot(act), isNot(j.slot(act)));
    },
  );
}
