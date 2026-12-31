import 'dart:async';
import 'dart:convert';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:property_manager/gateway.dart';

class DelayedWrite extends FlutterSecureStorage {
  final writing = Completer<void>();
  final resume = Completer<void>();
  bool delay = false;
  @override
  Future<void> write({
    required String key,
    required String? value,
    AppleOptions? iOptions,
    AndroidOptions? aOptions,
    LinuxOptions? lOptions,
    WebOptions? webOptions,
    AppleOptions? mOptions,
    WindowsOptions? wOptions,
  }) async {
    if (delay) {
      writing.complete();
      await resume.future;
    }
    await super.write(key: key, value: value);
  }
}

Map<String, dynamic> session(String id, {bool stale = false}) => {
  'access_token': id,
  'refresh_token': 'refresh-$id',
  'access_token_expires_at': DateTime.now()
      .toUtc()
      .add(Duration(minutes: stale ? -1 : 10))
      .toIso8601String(),
};
http.Response success(Map<String, dynamic> data) =>
    http.Response(jsonEncode({'data': data}), 200);
http.Response denied() => http.Response('{"error":{"code":"EXPIRED"}}', 401);
final unauthorized = throwsA(
  isA<GatewayError>().having((e) => e.status, 'status', 401),
);

void main() {
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));
  test(
    'installation labels survive logout without linking different gateways',
    () async {
      final seen = <String>[];
      final client = MockClient((request) async {
        if (request.url.path.endsWith('/otp/verify')) {
          expect(
            request.headers['X-Device-ID'],
            matches(RegExp(r'^[A-Za-z0-9_-]{32}$')),
          );
          seen.add(request.headers['X-Device-ID']!);
          return success(session('credential'));
        }
        expect(request.headers.containsKey('X-Device-ID'), isFalse);
        return success({});
      });
      for (final host in ['a.test', 'a.test', 'b.test']) {
        final g = Gateway(url: 'https://$host', transport: client);
        await g.remember(
          await g.send(
            'P035',
            body: {'challenge_id': 'test', 'code': '000000'},
          ),
        );
        await g.send('P142');
        await g.clear();
      }
      expect(seen.first, seen[1]);
      expect(seen.first, isNot(seen.last));
    },
  );
  test(
    'sign-out during rotation removes an in-flight secure write before returning',
    () async {
      final storage = DelayedWrite();
      var reads = 0;
      final g = Gateway(
        storage: storage,
        transport: MockClient((request) async {
          if (request.url.path.endsWith('/refresh')) {
            return success(session('rotated'));
          }
          reads++;
          return success({});
        }),
      );
      await g.remember(session('first', stale: true));
      storage.delay = true;
      final result = expectLater(g.send('P142'), unauthorized);
      await storage.writing.future;
      final clear = g.clear();
      expect(g.expired.value, isTrue);
      storage.resume.complete();
      await clear;
      await result;
      expect(reads, 0);
      expect(g.expired.value, isTrue);
      expect(await Gateway(storage: storage).restore(), isFalse);
    },
  );
  for (final rejected in [true, false]) {
    test(
      'old refresh cannot change a different signed-in account (denied = $rejected)',
      () async {
        final entered = Completer<void>(), release = Completer<void>();
        final seen = <String?>[];
        final g = Gateway(
          transport: MockClient((request) async {
            if (request.url.path.endsWith('/refresh')) {
              entered.complete();
              await release.future;
              return rejected ? denied() : success(session('old-rotated'));
            }
            seen.add(request.headers['Authorization']);
            return success({});
          }),
        );
        await g.remember(session('first', stale: true));
        final result = expectLater(g.send('P142'), unauthorized);
        await entered.future;
        await g.clear();
        await g.remember(session('second'));
        release.complete();
        await result;
        expect(g.expired.value, isFalse);
        expect(await g.restore(), isTrue);
        await g.send('P142');
        expect(seen, ['Bearer second']);
      },
    );
  }
  test(
    'parallel reads share one rotation and late writes are never replayed',
    () async {
      final wrote = Completer<void>(), finish = Completer<void>();
      int writes = 0, rotations = 0, reads = 0;
      final g = Gateway(
        transport: MockClient((request) async {
          if (request.method == 'PUT') {
            writes++;
            wrote.complete();
            await finish.future;
            return denied();
          }
          if (request.url.path.endsWith('/refresh')) {
            rotations++;
            await Future<void>.delayed(const Duration(milliseconds: 10));
            return success(session('rotated'));
          }
          if (request.headers['Authorization'] == 'Bearer first') {
            return denied();
          }
          expect(request.headers['Authorization'], 'Bearer rotated');
          reads++;
          return success({});
        }),
      );
      await g.remember(session('first'));
      final mutation = expectLater(
        g.send('P270', key: 'original', body: {}),
        unauthorized,
      );
      await wrote.future;
      await Future.wait([g.send('P142'), g.send('P142')]);
      finish.complete();
      await mutation;
      expect(g.expired.value, isFalse);
      await g.send('P142');
      expect([reads, rotations, writes], [3, 1, 1]);
    },
  );
  test(
    'current refresh refusal expires the session and prevents restoration',
    () async {
      final g = Gateway(transport: MockClient((_) async => denied()));
      await g.remember(session('first', stale: true));
      await expectLater(g.send('P142'), unauthorized);
      expect(g.expired.value, isTrue);
      expect(await g.restore(), isFalse);
    },
  );
}
