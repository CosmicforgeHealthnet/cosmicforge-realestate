/// POJ-04 linked-origin rehearsal. Requires the disposable local runner.
library;

import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter/foundation.dart' show debugPrint;
import 'package:flutter_test/flutter_test.dart';

import 'fixture_support.dart';

// Source and canonical logins share loopback. Retry only a specific HTTP 429,
// once, after the next permitted authentication request.
Future<T> _paced<T>(Future<T> Function() call) async {
  try {
    return await call();
  } on Problem catch (problem) {
    if (problem != Problem.limited) rethrow;
    await Future<void>.delayed(const Duration(seconds: 7));
    return call();
  }
}

Future<void> _syncIdentity(Uri url, OriginProof proof, String id) async {
  final client = HttpClient()..findProxy = (_) => 'DIRECT';
  try {
    final request = await client.postUrl(
      url.resolve('/api/v1/owner/verification/$id/sync'),
    );
    request.followRedirects = false;
    request.headers.set(
      HttpHeaders.authorizationHeader,
      'Bearer ${proof.accessToken}',
    );
    request.headers.set('Idempotency-Key', 'linked-owner-identity-sync');
    request.headers.contentType = ContentType.json;
    request.write('{}');
    final response = await request.close();
    debugPrint('PO_SYNC ${response.statusCode}');
    final raw = await response.transform(utf8.decoder).join();
    expect(response.statusCode, HttpStatus.ok);
    final data = (jsonDecode(raw) as Map<String, dynamic>)['data'];
    if (const {
      'SUBMITTED',
      'VERIFIED',
      'REJECTED',
      'PROCESSING',
    }.contains(data['status'])) {
      debugPrint("PO_SYNC_CASE ${data['status']}");
    }
    expect(data['verification_id'] == id, isTrue);
    expect(data['verification_type'], 'IDENTITY');
    expect(data['status'], 'VERIFIED');
  } finally {
    client.close(force: true);
  }
}

Future<OriginProof> _login(Gateway api, Origin origin, String prefix) async {
  final challenge =
      await _paced(
            () => api.signIn(
              origin,
              fixture('${prefix}EMAIL'),
              fixture('${prefix}PASSWORD'),
            ),
          )
          as Challenge;
  return _paced(
    () => api.verify(challenge, 'RECOVERY_CODE', fixture('${prefix}CODE')),
  );
}

void main() {
  test(
    'verified Owner and Business link one account without implied grants',
    () async {
      final url = Uri.tryParse(fixture('URL'));
      final company = fixture('ORGANISATION');
      final identity = fixture('IDENTITY_CASE');
      if (url == null ||
          url.scheme != 'http' ||
          url.host != '127.0.0.1' ||
          !url.hasPort ||
          url.userInfo.isNotEmpty ||
          url.path.isNotEmpty ||
          url.hasQuery ||
          url.hasFragment ||
          !uuidV7.hasMatch(company) ||
          !uuidV7.hasMatch(identity) ||
          !fixture('EMAIL').endsWith('@fixture.invalid') ||
          !fixture('BUSINESS_EMAIL').endsWith('@fixture.invalid')) {
        throw StateError(
          'Only disposable Owner and Business fixture accounts are allowed.',
        );
      }
      final api = Gateway(url.origin);
      addTearDown(api.close);
      debugPrint('PO_LINKED login');
      final owner = await _login(api, Origin.owner, '');
      final session = await _paced(
        () => api.exchange(owner, createAccount: true),
      );
      expect((await api.account(session)).origins, {Origin.owner});
      expect(await api.workspaces(session), isEmpty);
      debugPrint('PO_LINKED identity');
      await expectLater(
        api.importWorkspace(session, Origin.owner),
        throwsA(Problem.denied),
      );
      await transition('identity');
      debugPrint('PO_LINKED sync');
      await _syncIdentity(url, owner, identity);
      expect(await api.workspaces(session), isEmpty);
      debugPrint('PO_LINKED personal');
      final personal = await api.importWorkspace(session, Origin.owner);
      expect(personal.role, 'OWNER');
      expect(personal.kind, WorkspaceKind.individual);
      final first = await api.switchTo(session, personal.id);
      expect(await api.properties(first.session), isEmpty);
      await expectLater(
        api.importWorkspace(session, Origin.business),
        throwsA(Problem.denied),
      );

      debugPrint('PO_LINKED business');
      final business = await _login(api, Origin.business, 'BUSINESS_');
      expect((await api.organisations(business)).single.id == company, isTrue);
      final bound = await _paced(
        () => api.selectOrganisation(business, company),
      );
      debugPrint('PO_LINKED consent');
      await expectLater(
        _paced(() => api.link(session, bound, consent: false)),
        throwsA(Problem.invalid),
      );
      expect((await api.account(session)).origins, {Origin.owner});
      await _paced(() => api.link(session, bound, consent: true));
      expect((await api.account(session)).origins, {
        Origin.owner,
        Origin.business,
      });
      expect((await api.workspaces(session)).single.id == personal.id, isTrue);
      debugPrint('PO_LINKED replay');
      await expectLater(
        _paced(() => api.link(session, bound, consent: true)),
        throwsA(Problem.denied),
      );

      debugPrint('PO_LINKED adopt');
      final corporate = await api.importWorkspace(session, Origin.business);
      expect(corporate.kind, WorkspaceKind.business);
      expect(corporate.role, 'REPRESENTATIVE');
      expect(personal.id != corporate.id, isTrue);
      expect(
        (await api.importWorkspace(session, Origin.owner)).id == personal.id,
        isTrue,
      );
      expect(
        (await api.importWorkspace(session, Origin.business)).id ==
            corporate.id,
        isTrue,
      );
      await transition('authority');
      debugPrint('PO_LINKED switch');
      final both = await api.workspaces(session);
      expect(both.length, 2);
      expect(both.any((w) => w.id == personal.id && w.role == 'OWNER'), isTrue);
      expect(
        both.any((w) => w.id == corporate.id && w.role == 'REPRESENTATIVE'),
        isTrue,
      );
      final selected = await api.switchTo(session, corporate.id);
      expect(selected.workspace.role, 'REPRESENTATIVE');
      expect(await api.properties(selected.session), isEmpty);
      debugPrint('PO_LINKED refresh');
      final refreshed = await _paced(() => api.refresh(session));
      expect(refreshed.accountId == session.accountId, isTrue);
      expect((await api.workspaces(refreshed)).length, 2);
      final back = await api.switchTo(refreshed, personal.id);
      expect(back.workspace.role, 'OWNER');
      expect(await api.properties(back.session), isEmpty);
      debugPrint('PO_LINKED logout');
      await _paced(() => api.logout(refreshed));
      final revoked = throwsA(
        anyOf(Problem.denied, Problem.revoked, Problem.expired),
      );
      await expectLater(api.properties(selected.session), revoked);
      await expectLater(api.properties(back.session), revoked);
      debugPrint('PO_LINKED done');
    },
    timeout: const Timeout(Duration(seconds: 140)),
  );
}
