/// Run explicitly against an isolated, seeded gateway fixture. This target
/// intentionally fails closed if called without disposable fixture values.
library;

import 'dart:convert';
import 'dart:io';
import 'package:flutter/foundation.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

String fixture(String key) {
  final value = Platform.environment['PO_MOBILE_FIXTURE_$key'];
  if (value == null || value.isEmpty) {
    throw StateError('Missing disposable fixture input $key');
  }
  return value;
}

Future<void> transition(String name) async {
  final barrier = Directory(fixture('CHECKPOINTS'));
  if (!barrier.isAbsolute ||
      !barrier.path.endsWith('${Platform.pathSeparator}mobile-checkpoints') ||
      !await barrier.exists()) {
    throw StateError('Expected the disposable mobile checkpoints folder.');
  }
  final marker = File.fromUri(barrier.uri.resolve(name));
  await marker.create(exclusive: true);
  final done = File.fromUri(barrier.uri.resolve('$name.done'));
  final timer = Stopwatch()..start();
  while (!await done.exists()) {
    if (timer.elapsed > const Duration(seconds: 10)) {
      throw StateError('Timed out waiting for a membership transition.');
    }
    await Future<void>.delayed(const Duration(milliseconds: 100));
  }
}

Future<void> verifyBinding(
  Uri origin,
  Session session,
  String property, {
  required bool active,
}) async {
  final inventory = fixture('INVENTORY');
  expect(uuidV7.hasMatch(inventory) && inventory != property, isTrue);
  final client = HttpClient()..findProxy = (_) => 'DIRECT';
  try {
    final path = '/api/v1/property-operations/business/properties/$property';
    final request = await client.getUrl(origin.resolve(path));
    request.followRedirects = false;
    request.headers.set(
      HttpHeaders.authorizationHeader,
      'Bearer ${session.accessToken}',
    );
    final response = await request.close();
    debugPrint('PO_FIXTURE_PHASE response-${response.statusCode}');
    final body = await response.transform(utf8.decoder).join();
    if (active && response.statusCode != HttpStatus.ok) {
      final code = (jsonDecode(body) as Map<String, dynamic>)['error']?['code'];
      if (const {
        'NOT_FOUND',
        'AUTH_REQUIRED',
        'SESSION_REVOKED',
        'PERMISSION_DENIED',
        'INVALID_REQUEST',
        'INTERNAL_ERROR',
        'UNAVAILABLE',
        'UNAUTHENTICATED',
      }.contains(code)) {
        debugPrint('PO_FIXTURE_PHASE $code');
      }
    }
    final header = response.headers.value('X-Canonical-Property-ID');
    if (!active) {
      expect(response.statusCode, anyOf(401, 403, 404));
      expect(header, isNull);
      expect(
        body.contains(inventory) || body.contains('Fixture building'),
        isFalse,
      );
      return;
    }
    expect(response.statusCode, HttpStatus.ok);
    debugPrint('PO_FIXTURE_PHASE header');
    expect(header == property, isTrue);
    debugPrint('PO_FIXTURE_PHASE cache');
    // Both the Gateway and the canonical feature handler add Cache-Control.
    // HTTP allows repeated fields and comma-separated lists for directives.
    final cache =
        (response.headers[HttpHeaders.cacheControlHeader] ?? const <String>[])
            .expand((field) => field.toLowerCase().split(','))
            .map((directive) => directive.trim())
            .toSet();
    expect(cache, contains('no-store'));
    expect(cache, isNot(contains('public')));
    debugPrint('PO_FIXTURE_PHASE inventory');
    final envelope = jsonDecode(body) as Map<String, dynamic>;
    expect(envelope['data']['id'] == inventory, isTrue);
  } finally {
    client.close(force: true);
  }
}

void main() {
  test(
    'disposable signed Gateway login, selection, rotation and revocation',
    () async {
      final origin = Uri.tryParse(fixture('URL'));
      if (origin == null ||
          origin.scheme != 'http' ||
          origin.host != '127.0.0.1' ||
          !origin.hasPort ||
          origin.userInfo.isNotEmpty ||
          origin.path.isNotEmpty ||
          origin.hasQuery ||
          origin.hasFragment) {
        throw StateError(
          'This test requires the disposable loopback HTTP gateway.',
        );
      }
      final email = fixture('EMAIL');
      if (!email.endsWith('.invalid') && !email.endsWith('.test')) {
        throw StateError('Use a reserved fixture domain.');
      }
      final source = Origin.values.singleWhere(
        (value) => value.code == fixture('ORIGIN'),
      );
      final workspace = fixture('WORKSPACE'), property = fixture('PROPERTY');
      if (!uuidV7.hasMatch(workspace) || !uuidV7.hasMatch(property)) {
        throw StateError('Use canonical fixture IDs.');
      }
      final api = Gateway(origin.origin);
      addTearDown(api.close);
      debugPrint('PO_FIXTURE_PHASE login');
      final login = await api.signIn(source, email, fixture('PASSWORD'));
      debugPrint('PO_FIXTURE_PHASE mfa');
      expect(login, isA<Challenge>());
      var proof = switch (login) {
        OriginProof() => login,
        Challenge() => await api.verify(
          login,
          fixture('METHOD'),
          fixture('CODE'),
        ),
      };
      if (source == Origin.business) {
        debugPrint('PO_FIXTURE_PHASE organisation');
        final business = fixture('ORGANISATION');
        expect(
          (await api.organisations(proof)).any((o) => o.id == business),
          isTrue,
        );
        proof = await api.selectOrganisation(proof, business);
      }
      debugPrint('PO_FIXTURE_PHASE exchange');
      final session = await api.exchange(proof);
      var ended = false;
      var current = session;
      addTearDown(() async {
        if (!ended) await api.logout(current);
      });
      debugPrint('PO_FIXTURE_PHASE workspaces');
      expect((await api.account(session)).origins.contains(source), isTrue);
      final listed = await api.workspaces(session);
      final expected = listed.singleWhere((w) => w.id == workspace);
      debugPrint('PO_FIXTURE_PHASE switch');
      final active = await api.switchTo(session, workspace);
      current = active.session;
      debugPrint('PO_FIXTURE_PHASE list');
      expect(active.workspace.kind, expected.kind);
      expect(
        (await api.properties(current)).any((p) => p.id == property),
        isTrue,
      );
      debugPrint('PO_FIXTURE_PHASE rotate');
      current = await api.refresh(current);
      expect(current.workspaceId == workspace, isTrue);
      debugPrint('PO_FIXTURE_PHASE property');
      expect((await api.property(current, property)).id == property, isTrue);
      if (source == Origin.business) {
        debugPrint('PO_FIXTURE_PHASE binding');
        await verifyBinding(origin, current, property, active: true);
        debugPrint('PO_FIXTURE_PHASE details');
        final node = await api.details(current, expected.kind, property);
        expect(node.id == property, isTrue);
        expect(node.title, 'Fixture building');
        expect(node.timezone, 'Europe/Rome');
        expect(node.status, 'DRAFT');
        expect(node.verification, 'UNVERIFIED');
        debugPrint('PO_FIXTURE_PHASE suspend');
        await transition('suspend');
        await verifyBinding(origin, current, property, active: false);
        debugPrint('PO_FIXTURE_PHASE suspension');
        await expectLater(
          api.details(current, expected.kind, property),
          throwsA(anyOf(Problem.revoked, Problem.expired, Problem.denied)),
        );
        debugPrint('PO_FIXTURE_PHASE restore');
        await transition('restore');
        expect(
          (await api.details(current, expected.kind, property)).id == property,
          isTrue,
        );
      }
      debugPrint('PO_FIXTURE_PHASE logout');
      await api.logout(current);
      debugPrint('PO_FIXTURE_PHASE revocation');
      ended = true;
      await expectLater(
        api.workspaces(current),
        throwsA(anyOf(Problem.revoked, Problem.expired, Problem.denied)),
      );
    },
  );
}
