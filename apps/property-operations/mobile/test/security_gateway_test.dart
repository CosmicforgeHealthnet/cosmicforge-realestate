import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test(
    'Only other active sign-ins can be ended and trust requires fresh details',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(api.close);
      addTearDown(() => server.close(force: true));
      const own = '0193bc5e-f780-7000-8000-000000000001',
          other = '0193bc5e-f780-7000-8000-000000000002',
          mine = '0193bc5e-f780-7000-8000-000000000003',
          device = '0193bc5e-f780-7000-8000-000000000004';
      final session = Session(
        accountId: own,
        id: own,
        accessToken: 'account',
        refreshToken: 'refresh',
        expiresAt: DateTime.now().add(const Duration(minutes: 10)),
      );
      const base = '/api/v1/owner/me';
      const date = '2026-03-16T08:30:00Z';
      var writes = 0, stale = false, trusted = false;
      server.listen((req) async {
        final path = req.uri.path;
        final auth = req.headers.value(HttpHeaders.authorizationHeader);
        final raw = await utf8.decoder.bind(req).join();
        req.response.headers.contentType = ContentType.json;
        final current = {
          'session_id': own,
          'device_id': mine,
          'current': true,
          'auth_method': 'OTP',
          'last_refreshed_at': date,
          'expires_at': date,
        };
        final record = {
          'device_id': device,
          'platform': 'ANDROID',
          'trusted': trusted,
          'last_seen_at': stale ? '2026-03-16T10:00:00Z' : date,
          'first_seen_at': date,
        };
        final page = req.uri.queryParameters.containsKey('cursor');
        Object? result;
        if (path.endsWith('auth/origin-access')) {
          expect(auth, 'Bearer account');
          expect(jsonDecode(raw), {'origin': 'OWNER'});
          result = {'access_token': 'owner'};
        } else {
          expect(auth, 'Bearer owner');
          if (req.method == 'GET') {
            result = switch (path) {
              '$base/sessions' => [
                current,
                {
                  ...current,
                  'current': false,
                  'session_id': other,
                  'device_id': device,
                },
              ],
              '$base/devices' => [
                {...record, 'device_id': mine},
                record,
              ],
              '$base/mfa' => {
                'totp_enabled': true,
                'recovery_codes_remaining': 3,
                'fallback_methods': ['EMAIL'],
              },
              '$base/security-events' => [
                {'event_type': 'LOGIN', 'event_id': mine, 'occurred_at': date},
              ],
              _ => throw StateError('Unexpected resource'),
            };
          } else if (req.method == 'POST') {
            expect(path, '$base/devices/$device/trust');
            trusted = true;
            writes++;
            result = {...record, 'trusted': true};
          } else {
            expect(req.method, 'DELETE');
            expect(
              path,
              anyOf('$base/sessions/$other', '$base/devices/$device'),
            );
            writes++;
            req.response.statusCode = 204;
          }
        }
        if (result != null) {
          req.response.write(
            jsonEncode({
              'data': result,
              if (path == '$base/security-events')
                'page': {
                  'has_more': !page,
                  'next_cursor': page ? null : 'older',
                },
            }),
          );
        }
        await req.response.close();
      });
      final active = await api.securityPage(session, SecuritySection.sessions);
      await expectLater(
        api.securityDecision(session, active.rows.first, SecurityDecision.end),
        throwsA(Problem.conflict),
      );
      final known = await api.securityPage(session, SecuritySection.devices);
      expect(known.rows.first.current, true);
      await expectLater(
        api.securityDecision(
          session,
          known.rows.first,
          SecurityDecision.remove,
        ),
        throwsA(Problem.conflict),
      );
      stale = true;
      await expectLater(
        api.securityDecision(session, known.rows.last, SecurityDecision.trust),
        throwsA(Problem.conflict),
      );
      expect(writes, 0);
      stale = false;
      expect(
        await api.securityDecision(
          session,
          active.rows.last,
          SecurityDecision.end,
        ),
        isTrue,
      );
      expect(
        await api.securityDecision(
          session,
          known.rows.last,
          SecurityDecision.trust,
        ),
        isTrue,
      );
      await expectLater(
        api.securityDecision(session, known.rows.last, SecurityDecision.remove),
        throwsA(Problem.conflict),
      );
      final reloaded = await api.securityPage(session, SecuritySection.devices);
      expect(
        await api.securityDecision(
          session,
          reloaded.rows.last,
          SecurityDecision.remove,
        ),
        isTrue,
      );
      expect(writes, 3);
      final events = await api.securityPage(session, SecuritySection.events);
      expect(events.cursor, 'older');
      expect(
        (await api.securityPage(
          session,
          SecuritySection.events,
          cursor: events.cursor,
        )).cursor,
        isNull,
      );
      final auth = await api.securityPage(session, SecuritySection.methods);
      expect(auth.enabled, true);
      expect(auth.codes, 3);
      expect(auth.options, ['EMAIL']);
    },
  );
}
