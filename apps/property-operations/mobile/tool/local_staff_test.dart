/// Optional signed process rehearsal with a real SMTP invitation.
library;

import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:crypto/crypto.dart';
import 'package:flutter/foundation.dart' show debugPrint;
import 'package:flutter_test/flutter_test.dart';

import 'fixture_support.dart';

// Test authenticator using only the ephemeral enrollment key issued to this
// disposable account. Keep it in memory and out of the parent process.
String _authenticatorCode(AuthenticatorSetup setup) {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  final bytes = <int>[];
  int value = 0, bits = 0;
  for (final char in setup.secret.split('')) {
    final index = alphabet.indexOf(char);
    if (index < 0) throw StateError('Unexpected test authenticator key format');
    value = (value << 5) | index;
    bits += 5;
    if (bits >= 8) {
      bits -= 8;
      bytes.add(value >> bits);
      value &= (1 << bits) - 1;
    }
  }
  final step = ByteData(8)
    ..setUint64(0, DateTime.now().millisecondsSinceEpoch ~/ 30000);
  final digest = Hmac(sha1, bytes).convert(step.buffer.asUint8List()).bytes;
  final offset = digest.last & 15;
  final slice =
      Uint8List.fromList(digest).buffer.asByteData().getUint32(offset) &
      0x7fffffff;
  return (slice % 1000000).toString().padLeft(6, '0');
}

// Representative and staff source requests share a single loopback
// address. The Gateway admits ten sensitive attempts per minute, replenishing
// one every six seconds. Only the specific 429 response permits one retry.
Future<T> _budget<T>(String step, Future<T> Function() call) async {
  try {
    return await call();
  } on Problem catch (problem) {
    if (problem != Problem.limited) rethrow;
    debugPrint('PO_STAFF_LIMIT $step');
    await Future<void>.delayed(const Duration(seconds: 7));
    return call();
  }
}

// Confirm the exact original denial without accepting a router 404 or exposing
// credentials in test output. The signed principal cannot bootstrap the company.
Future<void> _cannotEstablish(Uri origin, Session session) async {
  final client = HttpClient()..findProxy = (_) => 'DIRECT';
  try {
    const path = '/api/v1/property-operations/workspaces/import-origin';
    final request = await client.postUrl(origin.resolve(path));
    request.followRedirects = false;
    request.headers.set(
      HttpHeaders.authorizationHeader,
      'Bearer ${session.accessToken}',
    );
    request.headers.contentType = ContentType.json;
    request.write(jsonEncode({'origin': 'BUSINESS'}));
    final response = await request.close();
    debugPrint('PO_STAFF_IMPORT ${response.statusCode}');
    final body = await response.transform(utf8.decoder).join();
    final code = (jsonDecode(body) as Map<String, dynamic>)['error']?['code'];
    if (const {
      'PERMISSION_DENIED',
      'UNAVAILABLE',
      'AUTH_REQUIRED',
      'RATE_LIMITED',
      'INVALID_REQUEST',
      'INTERNAL_ERROR',
      'ROUTE_NOT_FOUND',
    }.contains(code)) {
      debugPrint('PO_STAFF_CODE $code');
    }
    expect(response.statusCode, HttpStatus.forbidden);
    expect(code == 'PERMISSION_DENIED', isTrue);
  } finally {
    client.close(force: true);
  }
}

void main() {
  test(
    'issued staff invitation requires MFA and an existing representative workspace',
    () async {
      final origin = Uri.tryParse(fixture('URL'));
      final email = fixture('EMAIL');
      final organisation = fixture('ORGANISATION');
      if (origin == null ||
          origin.scheme != 'http' ||
          origin.host != '127.0.0.1' ||
          !origin.hasPort ||
          origin.userInfo.isNotEmpty ||
          origin.path.isNotEmpty ||
          origin.hasQuery ||
          origin.hasFragment ||
          !email.endsWith('@fixture.invalid') ||
          !uuidV7.hasMatch(organisation)) {
        throw StateError(
          'Only the disposable Business staff fixture is allowed.',
        );
      }
      final api = Gateway(origin.origin);
      addTearDown(api.close);
      final password = fixture('PASSWORD');
      final invitation = StaffInvite.provisional(
        fixture('INVITATION'),
        'Local maintenance reader',
        password,
      );
      debugPrint('PO_STAFF_PHASE accept');
      await api.acceptStaffInvite(invitation);
      debugPrint('PO_STAFF_PHASE replay');
      await expectLater(
        api.acceptStaffInvite(invitation),
        throwsA(Problem.invitation),
      );
      debugPrint('PO_STAFF_PHASE verify');
      await transition('verification');
      debugPrint('PO_STAFF_PHASE login');
      final first =
          await api.signIn(Origin.business, email, password) as OriginProof;
      debugPrint('PO_STAFF_PHASE enroll');
      final enrollment = await api.startAuthenticator(first, password);
      debugPrint('PO_STAFF_PHASE confirm');
      final recovery = await _budget(
        'confirm',
        () => api.confirmAuthenticator(first, _authenticatorCode(enrollment)),
      );
      debugPrint('PO_STAFF_PHASE mfa');
      final login =
          await _budget(
                'login',
                () => api.signIn(Origin.business, email, password),
              )
              as Challenge;
      debugPrint('PO_STAFF_PHASE recovery');
      final verified = await _budget(
        'recovery',
        () => api.verify(login, 'RECOVERY_CODE', recovery.first),
      );
      debugPrint('PO_STAFF_PHASE select');
      final memberships = await api.organisations(verified);
      expect(memberships.single.id == organisation, isTrue);
      final bound = await _budget(
        'select',
        () => api.selectOrganisation(verified, organisation),
      );
      debugPrint('PO_STAFF_PHASE exchange');
      final session = await _budget(
        'exchange',
        () => api.exchange(bound, createAccount: true),
      );
      expect(await api.workspaces(session), isEmpty);
      debugPrint('PO_STAFF_PHASE first');
      await _cannotEstablish(origin, session);
      await expectLater(
        api.importWorkspace(session, Origin.business),
        throwsA(Problem.denied),
      );
      expect(await api.workspaces(session), isEmpty);
      debugPrint('PO_STAFF_PHASE representative');
      await transition('representative');
      debugPrint('PO_STAFF_PHASE join');
      final expected = await File.fromUri(
        Directory(fixture('CHECKPOINTS')).uri.resolve('workspace'),
      ).readAsString();
      final imported = await api.importWorkspace(session, Origin.business);
      expect(imported.id == expected, isTrue);
      expect(imported.role, 'STAFF');
      final workspace = (await api.workspaces(session)).single;
      expect(workspace.id == imported.id, isTrue);
      expect(workspace.role, 'STAFF');
      expect(workspace.membershipVersion, imported.membershipVersion);
      debugPrint('PO_STAFF_PHASE scope');
      final selected = await api.switchTo(session, workspace.id);
      expect(selected.workspace.role, 'STAFF');
      expect(await api.properties(selected.session), isEmpty);
      debugPrint('PO_STAFF_PHASE suspend');
      await transition('suspend');
      debugPrint('PO_STAFF_PHASE denied');
      final denied = throwsA(
        anyOf(Problem.denied, Problem.revoked, Problem.expired),
      );
      await expectLater(api.properties(selected.session), denied);
      await expectLater(api.switchTo(session, workspace.id), denied);
    },
    timeout: const Timeout(Duration(seconds: 120)),
  );
}
