import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const mediaId = '0193bc5e-f780-7000-8000-000000000003';
  const caseId = '0193bc5e-f780-7000-8000-000000000004';
  final account = Session(
    accountId: '0193bc5e-f780-7000-8000-000000000001',
    id: '0193bc5e-f780-7000-8000-000000000002',
    accessToken: 'fixture-account',
    refreshToken: 'fixture-refresh',
    expiresAt: DateTime.now().add(const Duration(minutes: 10)),
  );
  final bytes = Uint8List.fromList(utf8.encode('%PDF-1.7 synthetic'));
  test(
    'Account verification history checks origin, cursor, case and filter',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(api.close);
      addTearDown(() => server.close(force: true));
      var grants = 0;
      const timestamp = '2026-03-16T08:30:00Z';
      final entry = {
        'verification_id': caseId,
        'status': 'VERIFIED',
        'verification_type': 'IDENTITY',
        'created_at': timestamp,
        'updated_at': timestamp,
        'decision_basis': 'DOCUMENT_REVIEW',
      };
      server.listen((req) async {
        final auth = req.headers.value(HttpHeaders.authorizationHeader);
        final raw = await utf8.decoder.bind(req).join();
        Map<String, dynamic> result;
        if (req.uri.path.endsWith('auth/origin-access')) {
          expect(auth, 'Bearer fixture-account');
          expect(jsonDecode(raw), {'origin': 'OWNER'});
          grants++;
          result = {
            'data': {'access_token': 'fixture-owner'},
          };
        } else {
          expect(req.method, 'GET');
          expect(auth, 'Bearer fixture-owner');
          const base = '/api/v1/verification/cases';
          if (req.uri.path == base) {
            expect(req.uri.queryParameters['limit'], '20');
            final next = req.uri.queryParameters['cursor'];
            result = {
              'data': [entry],
              'page': {
                'has_more': next != 'last',
                'next_cursor': next == 'last' ? null : 'last',
              },
            };
          } else {
            expect(req.uri.path, anyOf('$base/$caseId', '$base/$mediaId'));
            result = {'data': entry};
          }
        }
        req.response.headers.contentType = ContentType.json;
        req.response.write(jsonEncode(result));
        await req.response.close();
      });
      final first = await api.accountChecks(account, type: 'IDENTITY');
      expect(first.cursor, 'last');
      expect(first.items.single.id, caseId);
      expect(
        (await api.accountChecks(account, cursor: first.cursor)).cursor,
        isNull,
      );
      final check = await api.accountCheck(account, caseId);
      expect(check.basis, 'DOCUMENT_REVIEW');
      expect(check.dates['updated_at']!.toUtc(), DateTime.parse(timestamp));
      await expectLater(
        api.accountCheck(account, mediaId),
        throwsA(Problem.contract),
      );
      await expectLater(
        api.accountChecks(account, type: 'BUSINESS'),
        throwsA(Problem.contract),
      );
      await expectLater(
        api.accountChecks(account, type: 'OTHER'),
        throwsA(Problem.invalid),
      );
      await expectLater(
        api.accountCheck(account, '../cases'),
        throwsA(Problem.invalid),
      );
      expect(grants, 5);
      expect(
        () => AccountCheck({...entry, 'created_at': 'invalid'}),
        throwsA(Problem.contract),
      );
      expect(
        () => AccountCheck({...entry, 'decision_basis': 'GUARANTEED'}),
        throwsA(Problem.contract),
      );
    },
  );
  test('file signature, size, extension and filename must all match', () {
    for (final name in [
      'photo.png',
      '../test.pdf',
      'private.txt',
      'image.jpeg',
    ]) {
      expect(() => ProofFile(name, bytes), throwsA(Problem.invalid));
    }
    expect(
      () => ProofFile('blank.pdf', Uint8List(0)),
      throwsA(Problem.invalid),
    );
    expect(
      () => ProofFile('huge.pdf', Uint8List(ProofFile.maxBytes + 1)),
      throwsA(Problem.invalid),
    );
  });
  test(
    'private transfer isolates bearer, waits for scan and preserves submission identity',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final origin = 'http://127.0.0.1:${server.port}';
      final api = Gateway(origin);
      addTearDown(api.close);
      addTearDown(() => server.close(force: true));
      final file = ProofFile('proof.pdf', bytes);
      var target = '$origin/signed';
      var uploads = 0;
      var submits = 0;
      server.listen((r) async {
        final path = r.uri.path;
        final auth = r.headers.value(HttpHeaders.authorizationHeader);
        final key = r.headers.value('idempotency-key');
        final raw = await r.fold<List<int>>([], (a, b) => a..addAll(b));
        if (path == '/signed') {
          uploads++;
          expect(r.method, 'PUT');
          expect(auth, isNull);
          expect(key, isNull);
          expect(raw, bytes);
          expect(r.headers.value('x-test'), 'signed');
          await r.response.close();
          return;
        }
        final grant = path.endsWith('auth/origin-access');
        expect(auth, grant ? 'Bearer fixture-account' : 'Bearer fixture-owner');
        final body = raw.isEmpty ? null : jsonDecode(utf8.decode(raw));
        final review = {
          'verification_id': caseId,
          'status': 'SUBMITTED',
          'verification_type': 'IDENTITY',
        };
        Object result;
        if (grant) {
          expect(body, {'origin': 'OWNER'});
          result = {'access_token': 'fixture-owner'};
        } else if (path.endsWith('/uploads')) {
          expect(body['checksum_sha256'], file.digest);
          expect(body['access_classification'], 'DOMAIN_RESTRICTED');
          result = {
            'media': {'media_id': mediaId},
            'upload': {
              'method': 'PUT',
              'url': target,
              'headers': {'x-test': 'signed'},
            },
          };
        } else if (path.contains('/media/')) {
          final confirm = path.endsWith('/complete');
          if (confirm) expect(key, 'confirm-intent');
          result = {
            'media_id': mediaId,
            'status': confirm ? 'PROCESSING' : 'READY',
            'scan_status': confirm ? 'PENDING' : 'CLEAN',
          };
        } else if (r.method == 'GET') {
          expect(r.uri.queryParameters['limit'], '20');
          result = [review];
        } else {
          if (path.endsWith('/verification')) {
            submits++;
            expect(key, 'review-intent');
            expect(body['evidence'], [
              {'media_id': mediaId, 'evidence_type': 'ID_DOCUMENT_FRONT'},
            ]);
          } else {
            expect(path, endsWith('/$caseId/sync'));
          }
          result = review;
        }
        r.response.headers.contentType = ContentType.json;
        r.response.write(
          jsonEncode({
            'data': result,
            if (result is List)
              'page': {'has_more': false, 'next_cursor': null},
          }),
        );
        await r.response.close();
      });
      Future<String> upload() => api.uploadProof(
        account,
        'ID_DOCUMENT_FRONT',
        file,
        api.newIntent(),
        CancelToken(),
        (_, _) {},
      );
      expect(await upload(), mediaId);
      final pending = await api.checkMedia(
        account,
        mediaId,
        completion: 'confirm-intent',
      );
      await expectLater(
        api.submitIdentity(account, {
          'ID_DOCUMENT_FRONT': pending,
        }, 'review-intent'),
        throwsA(Problem.invalid),
      );
      expect(submits, 0);
      final ready = await api.checkMedia(account, mediaId);
      expect(
        (await api.submitIdentity(account, {
          'ID_DOCUMENT_FRONT': ready,
        }, 'review-intent')).id,
        caseId,
      );
      expect((await api.reviewHistory(account)).items.single.id, caseId);
      expect(
        (await api.syncReview(account, caseId, 'sync-intent')).status,
        'SUBMITTED',
      );
      target = 'http://untrusted.invalid/upload';
      await expectLater(upload(), throwsA(Problem.contract));
      expect(uploads, 1);
      expect(submits, 1);
    },
  );
}
