/// Run explicitly against an isolated, seeded gateway fixture. This target
/// intentionally fails closed if called without disposable fixture values.
library;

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
      if (Platform.environment['PO_MOBILE_FIXTURE_ORIGIN_DETAILS'] == '1') {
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
